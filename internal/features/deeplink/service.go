package deeplink

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ohlao/tomodesk/internal/core/appctx"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/core/security"
	"github.com/ohlao/tomodesk/internal/core/settings"
	"github.com/ohlao/tomodesk/internal/core/textutil"
)

// ConnectPayload describes a validated pending <scheme>://connect?... prefill
// request (scheme from edition config; never auto-persisted without user
// confirmation). The deeplink itself never carries an API key: Key is
// resolved from the local credential vault at parse time when possible
// (KeySource="vault"), otherwise NeedsKeyInput is true and the user types
// the key in the confirmation UI (KeySource="none" until then).
type ConnectPayload struct {
	RawURI        string   `json:"rawUri,omitempty"`
	Scheme        string   `json:"scheme"`
	Key           string   `json:"-"`
	KeyMask       string   `json:"keyMask"`
	KeyID         string   `json:"keyId,omitempty"`
	KeySource     string   `json:"keySource"` // "vault" | "none"
	NeedsKeyInput bool     `json:"needsKeyInput"`
	Label         string   `json:"label"`
	Endpoint      string   `json:"endpoint"`
	Host          string   `json:"host"`
	Apps          []string `json:"apps"`
	Model         string   `json:"model,omitempty"`
	Profile       string   `json:"profile,omitempty"`
	Trusted       bool     `json:"trusted"`
	TrustNote     string   `json:"trustNote"`
	ReceivedAt    int64    `json:"receivedAt"`
}

// RuntimeInstance stores active desktop process port and session token for single-instance deeplink forwarding.
type RuntimeInstance struct {
	PID       int    `json:"pid"`
	Addr      string `json:"addr"`
	Token     string `json:"token"`
	StartedAt int64  `json:"startedAt"`
}

// AGThemeInstallPayload describes a validated pending <scheme>://install-agtheme?... request.
type AGThemeInstallPayload struct {
	Action      string `json:"action"`
	RawURI      string `json:"rawUri,omitempty"`
	DownloadURL string `json:"downloadUrl,omitempty"`
	RepoURL     string `json:"repoUrl,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	PluginID    string `json:"pluginId,omitempty"`
	Name        string `json:"name,omitempty"`
	ReceivedAt  int64  `json:"receivedAt"`
}

// Deps supplies narrow feature callbacks needed by deeplink validation and confirmation without upward imports.
type Deps struct {
	// Scheme returns the edition-configured deeplink scheme (e.g. "tomodesk"
	// for the vendor-neutral OSS edition). Nil/empty falls back to "tomodesk".
	Scheme func() string
	// ResolveExistingKey optionally overrides vault key resolution for a
	// connect prefill. Nil uses the host settings/vault (see resolveVaultKey).
	ResolveExistingKey func(endpoint string, trusted bool) (key, keyID string, ok bool)
	// TrustedOfficialSuffixes returns edition official-site host suffixes
	// treated as trusted gateway domains (vendor-neutral: empty for OSS).
	TrustedOfficialSuffixes        func() []string
	AllPlatformIDs                 func() []string
	PlatformDisplayName            func(pid string) (string, bool)
	SetPlatformMode                func(pid, mode string)
	PlatformProto                  func(pid string) string
	FetchGatewayModels             func(ep, apiKey string) []string
	FindMagpieCLI                  func() string
	ApplyMagpiePlatform            func(ep, reg, apiKey, mode string, includeKey bool) error
	ApplyNonAGPlatform             func(pid, ep, apiKey, label, proto string, models []string) error
	SanitizeAGPluginID             func(raw string) string
	IsAllowedAGThemeRemoteURL      func(raw string) bool
	ResolveGitHubThemeRepoArchives func(raw string) ([]string, string, bool, error)
	DecodeBase64ProfileData        func(raw string) ([]byte, error)
	ValidateProfileDocument        func(raw []byte) error
	ValidateWhitelistedProfileURL  func(raw string) (*neturl.URL, error)
	FocusMainWindow                func()
	AllowRunningInstanceForeground func(pid int)
	FocusWindowByPID               func(pid int) bool
	RegisterProtocol               func() error
	IsProtocolRegistered           func() bool
}

// Service manages <scheme>:// deeplink parsing, pending confirmation state, single-instance forwarding, and HTTP endpoints.
type Service struct {
	host *appctx.Host
	deps Deps

	pendingConnectMu      sync.Mutex
	pendingConnect        *ConnectPayload
	pendingProfileImpMu   sync.Mutex
	pendingProfileURI     string
	pendingAGThemeMu      sync.Mutex
	pendingAGThemeInstall *AGThemeInstallPayload
}

func NewService(host *appctx.Host, deps Deps) *Service {
	return &Service{host: host, deps: deps}
}

// Scheme returns the edition-configured deeplink scheme, normalized.
// The vendor-neutral default is "tomodesk"; downstream editions inject
// their own via Deps.Scheme (wired from edition.Config.DeepLinkScheme).
func (s *Service) Scheme() string {
	if s != nil && s.deps.Scheme != nil {
		if v := NormalizeScheme(s.deps.Scheme()); v != "" {
			return v
		}
	}
	if s != nil && s.host != nil && s.host.DeepLinkScheme != nil {
		if v := NormalizeScheme(s.host.DeepLinkScheme()); v != "" {
			return v
		}
	}
	return "tomodesk"
}

// NormalizeScheme validates RFC 3986 scheme syntax; "" means invalid.
func NormalizeScheme(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" || len(v) > 32 {
		return ""
	}
	for i, r := range v {
		ok := (r >= 'a' && r <= 'z') || (i > 0 && ((r >= '0' && r <= '9') || r == '+' || r == '-' || r == '.'))
		if !ok {
			return ""
		}
	}
	return v
}

// BuildURI builds a deeplink for action with the edition scheme.
func (s *Service) BuildURI(action string, q neturl.Values) string {
	u := s.Scheme() + "://" + strings.Trim(action, "/")
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

var secretParamNames = map[string]bool{
	"key": true, "apikey": true, "api_key": true, "api-key": true,
	"token": true, "access_token": true, "auth": true, "authorization": true,
	"secret": true, "password": true, "passwd": true, "credential": true,
	"bearer": true, "session": true, "cookie": true, "private_key": true,
}

// validateQuery enforces the strict deeplink parameter contract: only
// whitelisted params, each at most once, and never any secret-bearing
// param (deeplinks must not carry API keys in plaintext).
func validateQuery(q neturl.Values, allowed map[string]bool) error {
	for name, vals := range q {
		lower := strings.ToLower(name)
		if secretParamNames[lower] {
			return fmt.Errorf("深链禁止携带 %s 参数：API Key 不得明文出现在链接中，请改用本地保险库/已登录凭证，或在确认界面手动填写", name)
		}
		if !allowed[lower] {
			return fmt.Errorf("不支持的深链参数: %s", name)
		}
		if len(vals) > 1 {
			return fmt.Errorf("深链参数重复: %s", name)
		}
	}
	return nil
}

func checkLen(field, v string, max int) error {
	if utf8.RuneCountInString(v) > max {
		return fmt.Errorf("%s 超出长度上限（%d）", field, max)
	}
	if strings.ContainsAny(v, "\r\n\x00") {
		return fmt.Errorf("%s 含非法字符", field)
	}
	return nil
}

// parseDeeplinkURL parses raw and enforces scheme + action allowlist.
func (s *Service) parseDeeplinkURL(raw string, maxLen int, actions map[string]bool) (*neturl.URL, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxLen || strings.ContainsAny(raw, "\r\n\x00 ") {
		return nil, "", fmt.Errorf("无效的深链")
	}
	u, err := neturl.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("无法解析深链: %w", err)
	}
	if !strings.EqualFold(u.Scheme, s.Scheme()) {
		return nil, "", fmt.Errorf("不支持的协议头: %s（本版本仅接受 %s://）", u.Scheme, s.Scheme())
	}
	if u.User != nil || u.Fragment != "" {
		return nil, "", fmt.Errorf("深链禁止携带 userinfo/fragment")
	}
	action := strings.ToLower(strings.Trim(strings.TrimSpace(u.Host)+"/"+strings.Trim(u.Path, "/"), "/"))
	if !actions[action] {
		return nil, "", fmt.Errorf("不支持的深链动作: %s", action)
	}
	return u, action, nil
}

// resolveVaultKey finds an existing key for a connect prefill: prefer a
// vault entry whose BaseURL host matches the endpoint, then (only for
// trusted endpoints) the current key. For untrusted endpoints without a
// matching entry it deliberately returns nothing, so a stored key is
// never silently aimed at a third-party node; the UI then asks the user.
func (s *Service) resolveVaultKey(endpoint string, trusted bool) (string, string, bool) {
	if s.deps.ResolveExistingKey != nil {
		return s.deps.ResolveExistingKey(endpoint, trusted)
	}
	if s.host == nil || s.host.SettingsSnapshot == nil {
		return "", "", false
	}
	snap := s.host.SettingsSnapshot()
	epHost := ""
	if u, err := neturl.Parse(endpoint); err == nil {
		epHost = strings.ToLower(u.Hostname())
	}
	for _, k := range snap.Keys {
		if strings.TrimSpace(k.Key) == "" || strings.TrimSpace(k.BaseURL) == "" {
			continue
		}
		if u, err := neturl.Parse(strings.TrimSpace(k.BaseURL)); err == nil && strings.EqualFold(u.Hostname(), epHost) {
			return k.Key, k.ID, true
		}
	}
	if !trusted {
		return "", "", false
	}
	for _, k := range snap.Keys {
		if k.ID == snap.CurrentID && strings.TrimSpace(k.Key) != "" {
			return k.Key, k.ID, true
		}
	}
	if s.host.CurrentKey != nil {
		if cur := strings.TrimSpace(s.host.CurrentKey()); cur != "" {
			for _, k := range snap.Keys {
				if k.Key == cur {
					return k.Key, k.ID, true
				}
			}
			return cur, "", true
		}
	}
	if len(snap.Keys) > 0 && strings.TrimSpace(snap.Keys[0].Key) != "" {
		return snap.Keys[0].Key, snap.Keys[0].ID, true
	}
	return "", "", false
}

func (s *Service) IsTrustedGatewayEndpoint(raw string) (bool, string) {
	u, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || strings.TrimSpace(u.Host) == "" {
		return false, "非合法 HTTPS 节点地址"
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if s.deps.TrustedOfficialSuffixes != nil {
		for _, sfx := range s.deps.TrustedOfficialSuffixes() {
			sfx = strings.ToLower(strings.TrimSpace(sfx))
			if sfx != "" && (host == sfx || strings.HasSuffix(host, "."+sfx)) {
				return true, "官方可信域名"
			}
		}
	}
	if s.host != nil && s.host.SettingsSnapshot != nil {
		snap := s.host.SettingsSnapshot()
		for _, item := range append(append([]string{}, snap.Endpoints...), snap.RegisterURLs...) {
			if pu, perr := neturl.Parse(strings.TrimSpace(item)); perr == nil && strings.EqualFold(pu.Hostname(), host) {
				return true, "已登记的受信任节点"
			}
		}
	}
	return false, fmt.Sprintf("未知第三方域名（%s），请务必确认来源可靠后再导入", host)
}

// ParseConnectURI validates a <scheme>://connect prefill link. The link
// may only carry non-sensitive parameters (endpoint/apps/model/label/
// profile); any key/token parameter is rejected. The API key is resolved
// from the local vault when possible, else NeedsKeyInput=true.
func (s *Service) ParseConnectURI(raw string) (*ConnectPayload, error) {
	u, _, err := s.parseDeeplinkURL(raw, 4096, map[string]bool{
		"": true, "connect": true, "v1/connect": true, "import": true, "v1/import": true,
	})
	if err != nil {
		return nil, err
	}
	q := u.Query()
	if err := validateQuery(q, map[string]bool{
		"endpoint": true, "base": true, "url": true,
		"apps": true, "app": true,
		"label": true, "name": true, "group": true,
		"model": true, "profile": true,
	}); err != nil {
		return nil, err
	}

	epRaw := strings.TrimSpace(textutil.FirstNonEmpty(q.Get("endpoint"), q.Get("base"), q.Get("url")))
	if epRaw == "" && s.host != nil && s.host.ActiveEndpoint != nil {
		epRaw = strings.TrimSpace(s.host.ActiveEndpoint())
	}
	if err := checkLen("endpoint", epRaw, 512); err != nil {
		return nil, err
	}
	epURL, err := neturl.Parse(epRaw)
	if err != nil || !strings.EqualFold(epURL.Scheme, "https") || strings.TrimSpace(epURL.Host) == "" || epURL.User != nil {
		return nil, fmt.Errorf("节点地址必须为合法 HTTPS URL（深链 endpoint 仅接受 https://）")
	}
	if port := epURL.Port(); port != "" {
		n := 0
		for _, r := range port {
			if r < '0' || r > '9' {
				return nil, fmt.Errorf("节点地址端口非法")
			}
			n = n*10 + int(r-'0')
		}
		if n < 1 || n > 65535 {
			return nil, fmt.Errorf("节点地址端口非法")
		}
	}
	normEP := textutil.NormalizeGatewayURL(epURL.String())
	trusted, trustNote := s.IsTrustedGatewayEndpoint(normEP)

	label := strings.TrimSpace(textutil.FirstNonEmpty(q.Get("label"), q.Get("name"), q.Get("group")))
	if err := checkLen("label", label, 64); err != nil {
		return nil, err
	}
	if label == "" {
		label = "快捷连接预填"
	}

	apps, err := s.parseConnectAppsStrict(strings.TrimSpace(textutil.FirstNonEmpty(q.Get("apps"), q.Get("app"))))
	if err != nil {
		return nil, err
	}
	model := strings.TrimSpace(q.Get("model"))
	if err := checkLen("model", model, 128); err != nil {
		return nil, err
	}
	for _, r := range model {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '-' || r == '/' || r == ':'
		if !ok {
			return nil, fmt.Errorf("model 含非法字符")
		}
	}
	prof := strings.ToLower(strings.TrimSpace(q.Get("profile")))
	if err := checkLen("profile", prof, 32); err != nil {
		return nil, err
	}
	for _, r := range prof {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_'
		if !ok {
			return nil, fmt.Errorf("profile 含非法字符")
		}
	}

	payload := &ConnectPayload{
		RawURI:     raw,
		Scheme:     s.Scheme(),
		Label:      label,
		Endpoint:   normEP,
		Host:       strings.ToLower(epURL.Hostname()),
		Apps:       apps,
		Model:      model,
		Profile:    prof,
		Trusted:    trusted,
		TrustNote:  trustNote,
		ReceivedAt: time.Now().Unix(),
	}
	if key, keyID, ok := s.resolveVaultKey(normEP, trusted); ok && strings.TrimSpace(key) != "" {
		payload.Key = key
		payload.KeyID = keyID
		payload.KeyMask = textutil.MaskKey(key)
		payload.KeySource = "vault"
	} else {
		payload.KeySource = "none"
		payload.NeedsKeyInput = true
	}
	return payload, nil
}

func (s *Service) parseConnectAppsStrict(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 512 {
		return nil, fmt.Errorf("apps 超出长度上限")
	}
	if strings.EqualFold(raw, "all") {
		if s.deps.AllPlatformIDs != nil {
			return s.deps.AllPlatformIDs(), nil
		}
		return nil, fmt.Errorf("apps=all 不可用（无客户端注册表）")
	}
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "" {
			return nil, fmt.Errorf("apps 含空项")
		}
		switch p {
		case "claudecode", "claude-code":
			p = "claude"
		case "geminicli", "gemini-cli":
			p = "gemini"
		case "ag":
			p = "antigravity"
		}
		if s.deps.PlatformDisplayName != nil {
			if _, ok := s.deps.PlatformDisplayName(p); !ok {
				return nil, fmt.Errorf("未知目标客户端: %s（apps 必须在客户端注册表内）", part)
			}
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
		if len(out) > 32 {
			return nil, fmt.Errorf("apps 数量超出上限（32）")
		}
	}
	return out, nil
}

// ParseConnectApps is the lenient legacy wrapper (unknown apps dropped).
// Deeplink parsing uses parseConnectAppsStrict and rejects unknowns.
func (s *Service) ParseConnectApps(raw string) []string {
	apps, err := s.parseConnectAppsStrict(raw)
	if err != nil {
		return nil
	}
	return apps
}

func (s *Service) SetPendingConnect(p *ConnectPayload) {
	s.pendingConnectMu.Lock()
	s.pendingConnect = p
	s.pendingConnectMu.Unlock()
	if p != nil && s.host != nil && s.host.BroadcastRawEvent != nil {
		b, _ := json.Marshal(map[string]any{"deeplink": p})
		s.host.BroadcastRawEvent(string(b))
	}
}

func (s *Service) GetPendingConnect() *ConnectPayload {
	s.pendingConnectMu.Lock()
	defer s.pendingConnectMu.Unlock()
	if s.pendingConnect == nil {
		return nil
	}
	cp := *s.pendingConnect
	cp.Apps = append([]string(nil), s.pendingConnect.Apps...)
	return &cp
}

func (s *Service) ClearPendingConnect() {
	s.pendingConnectMu.Lock()
	s.pendingConnect = nil
	s.pendingConnectMu.Unlock()
}

func (s *Service) IsInstallAGThemeURI(raw string) bool {
	_, _, err := s.parseDeeplinkURL(raw, 8192, map[string]bool{
		"install-agtheme": true, "v1/install-agtheme": true,
	})
	return err == nil
}

func (s *Service) ParseInstallAGThemeURI(raw string) (*AGThemeInstallPayload, error) {
	u, _, err := s.parseDeeplinkURL(raw, 8192, map[string]bool{
		"install-agtheme": true, "v1/install-agtheme": true,
	})
	if err != nil {
		return nil, err
	}
	q := u.Query()
	if err := validateQuery(q, map[string]bool{
		"url": true, "downloadurl": true, "packageurl": true,
		"repourl": true, "repo": true, "sha256": true,
		"pluginid": true, "id": true, "name": true, "title": true,
	}); err != nil {
		return nil, err
	}
	dlURL := strings.TrimSpace(textutil.FirstNonEmpty(q.Get("url"), q.Get("downloadUrl"), q.Get("packageUrl")))
	repoURL := strings.TrimSpace(textutil.FirstNonEmpty(q.Get("repoUrl"), q.Get("repo")))
	sha := strings.ToLower(strings.TrimSpace(q.Get("sha256")))
	pluginID := textutil.FirstNonEmpty(q.Get("pluginId"), q.Get("id"))
	if s.deps.SanitizeAGPluginID != nil {
		pluginID = s.deps.SanitizeAGPluginID(pluginID)
	}
	name := strings.TrimSpace(textutil.FirstNonEmpty(q.Get("name"), q.Get("title")))
	if err := checkLen("name", name, 80); err != nil {
		return nil, err
	}
	for _, v := range []string{dlURL, repoURL} {
		if err := checkLen("url", v, 2048); err != nil {
			return nil, err
		}
	}

	if sha != "" && !security.IsValidSHA256Hex(sha) {
		return nil, fmt.Errorf("sha256 参数必须为 64 位十六进制摘要")
	}
	if dlURL == "" && repoURL == "" {
		return nil, fmt.Errorf("%s://install-agtheme 缺少 url 或 repoUrl 参数", s.Scheme())
	}

	allowed := func(target string) bool {
		if s.deps.IsAllowedAGThemeRemoteURL != nil {
			return s.deps.IsAllowedAGThemeRemoteURL(target)
		}
		_, err := security.ValidatePublicHTTPSURL(target)
		return err == nil
	}

	if repoURL != "" && s.deps.ResolveGitHubThemeRepoArchives != nil {
		ghURLs, ghRepo, isGH, ghErr := s.deps.ResolveGitHubThemeRepoArchives(repoURL)
		if ghErr != nil {
			return nil, ghErr
		}
		if isGH {
			for _, gu := range ghURLs {
				if !allowed(gu) {
					return nil, fmt.Errorf("仓库下载地址不在安全白名单内: %s", gu)
				}
			}
			if pluginID == "" {
				pluginID = ghRepo
			}
		} else if !allowed(repoURL) {
			return nil, fmt.Errorf("主题地址不在安全白名单内: %s", repoURL)
		}
	} else if repoURL != "" && !allowed(repoURL) {
		return nil, fmt.Errorf("主题地址不在安全白名单内: %s", repoURL)
	}

	if dlURL != "" {
		if s.deps.ResolveGitHubThemeRepoArchives != nil {
			ghURLs, ghRepo, isGH, ghErr := s.deps.ResolveGitHubThemeRepoArchives(dlURL)
			if ghErr != nil {
				return nil, ghErr
			}
			if isGH {
				for _, gu := range ghURLs {
					if !allowed(gu) {
						return nil, fmt.Errorf("仓库下载地址不在安全白名单内: %s", gu)
					}
				}
				if repoURL == "" {
					repoURL = dlURL
					dlURL = ""
				}
				if pluginID == "" {
					pluginID = ghRepo
				}
			} else if !allowed(dlURL) {
				return nil, fmt.Errorf("主题下载地址不在安全白名单内: %s", dlURL)
			}
		} else if !allowed(dlURL) {
			return nil, fmt.Errorf("主题下载地址不在安全白名单内: %s", dlURL)
		}
	}

	if name == "" {
		name = textutil.FirstNonEmpty(pluginID, "社区主题包")
	}

	return &AGThemeInstallPayload{
		Action:      "install-agtheme",
		RawURI:      raw,
		DownloadURL: dlURL,
		RepoURL:     repoURL,
		SHA256:      sha,
		PluginID:    pluginID,
		Name:        name,
		ReceivedAt:  time.Now().Unix(),
	}, nil
}

func (s *Service) SetPendingAGThemeInstall(p *AGThemeInstallPayload) {
	s.pendingAGThemeMu.Lock()
	s.pendingAGThemeInstall = p
	s.pendingAGThemeMu.Unlock()
	if p != nil && s.host != nil && s.host.BroadcastRawEvent != nil {
		b, _ := json.Marshal(map[string]any{"deeplinkAgTheme": p})
		s.host.BroadcastRawEvent(string(b))
	}
}

func (s *Service) GetPendingAGThemeInstall() *AGThemeInstallPayload {
	s.pendingAGThemeMu.Lock()
	defer s.pendingAGThemeMu.Unlock()
	if s.pendingAGThemeInstall == nil {
		return nil
	}
	cp := *s.pendingAGThemeInstall
	return &cp
}

func (s *Service) ClearPendingAGThemeInstall() {
	s.pendingAGThemeMu.Lock()
	s.pendingAGThemeInstall = nil
	s.pendingAGThemeMu.Unlock()
}

func (s *Service) IsImportProfileURI(raw string) bool {
	// data 载荷可达 256KB 级，长度上限放宽；内容校验在 ParseImportProfileURI。
	_, _, err := s.parseDeeplinkURL(raw, 512*1024, map[string]bool{
		"import-profile": true, "v1/import-profile": true,
	})
	return err == nil
}

func (s *Service) ParseImportProfileURI(raw string) (string, error) {
	u, _, err := s.parseDeeplinkURL(raw, 512*1024, map[string]bool{
		"import-profile": true, "v1/import-profile": true,
	})
	if err != nil {
		return "", err
	}
	q := u.Query()
	if err := validateQuery(q, map[string]bool{"url": true, "data": true}); err != nil {
		return "", err
	}
	if strings.TrimSpace(q.Get("data")) != "" && strings.TrimSpace(q.Get("url")) != "" {
		return "", fmt.Errorf("import-profile 的 url 与 data 只能二选一")
	}
	if dataParam := strings.TrimSpace(q.Get("data")); dataParam != "" {
		if s.deps.DecodeBase64ProfileData != nil {
			decoded, derr := s.deps.DecodeBase64ProfileData(dataParam)
			if derr != nil {
				return "", derr
			}
			if s.deps.ValidateProfileDocument != nil {
				if perr := s.deps.ValidateProfileDocument(decoded); perr != nil {
					return "", perr
				}
			}
		}
		return s.BuildURI("import-profile", neturl.Values{"data": {dataParam}}), nil
	}
	if urlParam := strings.TrimSpace(q.Get("url")); urlParam != "" {
		if s.deps.ValidateWhitelistedProfileURL != nil {
			validURL, uerr := s.deps.ValidateWhitelistedProfileURL(urlParam)
			if uerr != nil {
				return "", uerr
			}
			return s.BuildURI("import-profile", neturl.Values{"url": {validURL.String()}}), nil
		}
		validURL, uerr := security.ValidatePublicHTTPSURL(urlParam)
		if uerr != nil {
			return "", uerr
		}
		return s.BuildURI("import-profile", neturl.Values{"url": {validURL.String()}}), nil
	}
	return "", fmt.Errorf("%s://import-profile 缺少 url 或 data 参数", s.Scheme())
}

func (s *Service) SetPendingProfileImportURI(cleanURI string) {
	s.pendingProfileImpMu.Lock()
	s.pendingProfileURI = strings.TrimSpace(cleanURI)
	s.pendingProfileImpMu.Unlock()
	if strings.TrimSpace(cleanURI) != "" && s.host != nil && s.host.BroadcastRawEvent != nil {
		b, _ := json.Marshal(map[string]any{
			"deeplinkProfile": map[string]any{
				"uri":        cleanURI,
				"receivedAt": time.Now().Unix(),
			},
		})
		s.host.BroadcastRawEvent(string(b))
	}
}

func (s *Service) GetPendingProfileImportURI() string {
	s.pendingProfileImpMu.Lock()
	defer s.pendingProfileImpMu.Unlock()
	return s.pendingProfileURI
}

func (s *Service) ClearPendingProfileImportURI() {
	s.pendingProfileImpMu.Lock()
	s.pendingProfileURI = ""
	s.pendingProfileImpMu.Unlock()
}

func (s *Service) RuntimeInstancePath() string {
	return filepath.Join(s.host.AppDataDir(), s.host.AppName(), "runtime.json")
}

func (s *Service) WriteRuntimeInstance(addr string) {
	inst := RuntimeInstance{
		PID:       os.Getpid(),
		Addr:      addr,
		Token:     s.host.SessionToken(),
		StartedAt: time.Now().Unix(),
	}
	b, err := json.Marshal(inst)
	if err != nil {
		return
	}
	_ = fsutil.AtomicWriteFile(s.RuntimeInstancePath(), b, 0o600)
}

func (s *Service) CleanupRuntimeInstance() {
	raw, err := os.ReadFile(s.RuntimeInstancePath())
	if err != nil {
		return
	}
	var inst RuntimeInstance
	if json.Unmarshal(raw, &inst) == nil && inst.PID == os.Getpid() {
		_ = os.Remove(s.RuntimeInstancePath())
	}
}

func (s *Service) ForwardToRunningInstance(rawURI string) bool {
	raw, err := os.ReadFile(s.RuntimeInstancePath())
	if err != nil {
		return false
	}
	var inst RuntimeInstance
	if json.Unmarshal(raw, &inst) != nil || strings.TrimSpace(inst.Addr) == "" || strings.TrimSpace(inst.Token) == "" {
		return false
	}
	if inst.PID == os.Getpid() {
		return false
	}
	if s.deps.AllowRunningInstanceForeground != nil {
		s.deps.AllowRunningInstanceForeground(inst.PID)
	}
	body, _ := json.Marshal(map[string]string{"uri": rawURI})
	req, err := http.NewRequest(http.MethodPost, "http://"+inst.Addr+"/api/deeplink/receive", bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-AG-Token", inst.Token)
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (s *Service) FocusRunningInstance() bool {
	raw, err := os.ReadFile(s.RuntimeInstancePath())
	if err != nil {
		return false
	}
	var inst RuntimeInstance
	if json.Unmarshal(raw, &inst) != nil || strings.TrimSpace(inst.Addr) == "" || strings.TrimSpace(inst.Token) == "" {
		return false
	}
	if inst.PID == os.Getpid() {
		return false
	}
	if s.deps.AllowRunningInstanceForeground != nil {
		s.deps.AllowRunningInstanceForeground(inst.PID)
	}
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	req, err := http.NewRequest(http.MethodPost, "http://"+inst.Addr+"/api/window/focus", nil)
	if err != nil {
		return false
	}
	req.Header.Set("X-AG-Token", inst.Token)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return true
	}
	if resp.StatusCode == http.StatusNotFound && s.deps.FocusWindowByPID != nil {
		_ = s.deps.FocusWindowByPID(inst.PID)
		return true
	}
	return false
}

// ValidateUserEnteredKey checks a key typed by the user in the
// confirmation UI (never accepted from the deeplink itself).
func ValidateUserEnteredKey(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("API Key 为空")
	}
	if strings.ContainsAny(key, " \t\r\n") || len(key) < 8 || len(key) > 512 {
		return fmt.Errorf("API Key 格式异常")
	}
	return nil
}

func (s *Service) ApplyConfirmedConnect(p *ConnectPayload, targetApps []string, setAsPrimary bool, useEndpoint bool) (keyID string, applied []string, errs []string) {
	if p == nil || strings.TrimSpace(p.Key) == "" {
		return "", nil, []string{"无可用 API Key：保险库中未找到匹配凭证，请在确认界面手动填写后再确认"}
	}
	if err := ValidateUserEnteredKey(p.Key); err != nil {
		return "", nil, []string{err.Error()}
	}
	// 先严格校验目标客户端再落盘，避免未知 apps 时已写入凭证池。
	for _, pid := range targetApps {
		pid = strings.ToLower(strings.TrimSpace(pid))
		if pid == "" {
			return "", nil, []string{"目标客户端含空项"}
		}
		if s.deps.PlatformDisplayName != nil {
			if _, ok := s.deps.PlatformDisplayName(pid); !ok {
				return "", nil, []string{fmt.Sprintf("未知目标客户端: %s", pid)}
			}
		}
	}
	existingID := ""
	s.host.UpdateSettings(func(c *settings.Settings) {
		for i := range c.Keys {
			if strings.TrimSpace(c.Keys[i].Key) == p.Key {
				existingID = c.Keys[i].ID
				if strings.TrimSpace(p.Label) != "" && strings.TrimSpace(c.Keys[i].Label) == "" {
					c.Keys[i].Label = p.Label
				}
				break
			}
		}
		if existingID == "" {
			existingID = fmt.Sprintf("k%d", time.Now().UnixNano())
			keyBaseURL := ""
			if epTrim := strings.TrimSpace(p.Endpoint); epTrim != "" {
				keyBaseURL = textutil.NormalizeGatewayURL(epTrim)
			}
			c.Keys = append(c.Keys, settings.KeyEntry{
				ID:      existingID,
				Key:     p.Key,
				Label:   p.Label,
				BaseURL: keyBaseURL,
			})
		}
		if setAsPrimary || c.CurrentID == "" {
			c.CurrentID = existingID
			c.Key = ""
		}
		if useEndpoint && strings.TrimSpace(p.Endpoint) != "" {
			normEP := textutil.NormalizeGatewayURL(p.Endpoint)
			found := false
			for _, ep := range c.Endpoints {
				if textutil.NormalizeGatewayURL(ep) == normEP {
					found = true
					break
				}
			}
			if !found {
				c.Endpoints = append(c.Endpoints, normEP)
			}
			c.PinnedEndpoint = normEP
			c.BestEndpoint = normEP
		}
	})
	s.host.SaveSettings()

	ep := s.host.ActiveEndpoint()
	reg := s.host.ActiveRegister()
	for _, pid := range targetApps {
		pid = strings.ToLower(strings.TrimSpace(pid))
		displayName := pid
		if s.deps.PlatformDisplayName != nil {
			var ok bool
			displayName, ok = s.deps.PlatformDisplayName(pid)
			if !ok {
				continue
			}
		}
		s.host.UpdateSettings(func(c *settings.Settings) {
			if c.PlatformKeys == nil {
				c.PlatformKeys = map[string]string{}
			}
			c.PlatformKeys[pid] = existingID
			if p.Model != "" {
				if c.PlatformModels == nil {
					c.PlatformModels = map[string]string{}
				}
				c.PlatformModels[pid] = p.Model
			}
		})
		if s.deps.SetPlatformMode != nil {
			s.deps.SetPlatformMode(pid, "gateway")
		}

		if pid == "antigravity" {
			dir := s.host.ResolveAGDir()
			if dir == "" {
				errs = append(errs, "Antigravity 未检测到安装目录，已仅保存 KEY 绑定")
				continue
			}
			if _, err := s.host.ApplyShim(dir); err != nil {
				errs = append(errs, "Antigravity 垫片写入失败: "+err.Error())
				continue
			}
			if _, err := s.host.WriteGatewayConfig(dir, ep, p.Key); err != nil {
				errs = append(errs, "Antigravity 通道写入失败: "+err.Error())
				continue
			}
			_ = s.host.ProtectAutoUpdate(dir)
			applied = append(applied, displayName)
			continue
		}

		if pid == "magpie" && s.deps.ApplyMagpiePlatform != nil {
			mode := "uri"
			if s.deps.FindMagpieCLI != nil && s.deps.FindMagpieCLI() != "" {
				mode = "cli"
			}
			if err := s.deps.ApplyMagpiePlatform(ep, reg, p.Key, mode, true); err != nil {
				errs = append(errs, "Magpie 导入失败: "+err.Error())
				continue
			}
			applied = append(applied, displayName)
			continue
		}

		var models []string
		if (pid == "opencode" || pid == "pi") && s.deps.FetchGatewayModels != nil {
			models = s.deps.FetchGatewayModels(ep, p.Key)
		}
		proto := ""
		if s.deps.PlatformProto != nil {
			proto = s.deps.PlatformProto(pid)
		}
		if s.deps.ApplyNonAGPlatform != nil {
			if err := s.deps.ApplyNonAGPlatform(pid, ep, p.Key, p.Label, proto, models); err != nil {
				errs = append(errs, fmt.Sprintf("%s 配置失败: %s", displayName, err.Error()))
				continue
			}
			applied = append(applied, displayName)
		}
	}
	s.host.SaveSettings()
	return existingID, applied, errs
}

func (s *Service) HandlePending(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	reg := false
	if s.deps.IsProtocolRegistered != nil {
		reg = s.deps.IsProtocolRegistered()
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"scheme":             s.Scheme(),
		"pending":            s.GetPendingConnect(),
		"pendingProfile":     s.GetPendingProfileImportURI(),
		"pendingAgTheme":     s.GetPendingAGThemeInstall(),
		"protocolRegistered": reg,
	})
}

func (s *Service) HandleReceive(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URI string `json:"uri"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 600*1024)).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	if s.IsImportProfileURI(body.URI) {
		cleanURI, err := s.ParseImportProfileURI(body.URI)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.SetPendingProfileImportURI(cleanURI)
		if s.deps.FocusMainWindow != nil {
			s.deps.FocusMainWindow()
		}
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pendingProfile": cleanURI})
		return
	}
	if s.IsInstallAGThemeURI(body.URI) {
		agReq, err := s.ParseInstallAGThemeURI(body.URI)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.SetPendingAGThemeInstall(agReq)
		if s.deps.FocusMainWindow != nil {
			s.deps.FocusMainWindow()
		}
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pendingAgTheme": agReq})
		return
	}
	p, err := s.ParseConnectURI(body.URI)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.SetPendingConnect(p)
	if s.deps.FocusMainWindow != nil {
		s.deps.FocusMainWindow()
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pending": p})
}

func (s *Service) HandleConfirm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Apps         []string `json:"apps"`
		SetAsPrimary *bool    `json:"setAsPrimary"`
		UseEndpoint  *bool    `json:"useEndpoint"`
		AllowUntrust bool     `json:"allowUntrusted"`
		// APIKey is only for the user typing a key into the confirmation UI
		// when the vault had no matching credential (NeedsKeyInput). It is
		// never accepted from the deeplink URL itself.
		APIKey string `json:"apiKey"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&body)
	p := s.GetPendingConnect()
	if p == nil {
		http.Error(w, "no pending connect request", http.StatusNotFound)
		return
	}
	if !p.Trusted && !body.AllowUntrust {
		http.Error(w, "非官方白名单域名需要显式勾选确认", http.StatusForbidden)
		return
	}
	if strings.TrimSpace(p.Key) == "" {
		entered := strings.TrimSpace(body.APIKey)
		if entered == "" {
			// 保留 pending，让前端预填后引导用户填写，不自动持久化任何东西。
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": false, "needsKeyInput": true,
				"error": "保险库中未找到匹配凭证，请在确认界面填写 API Key 后再确认",
			})
			return
		}
		if err := ValidateUserEnteredKey(entered); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		p.Key = entered
		p.KeyMask = textutil.MaskKey(entered)
		p.KeySource = "user-input"
		p.NeedsKeyInput = false
	}
	setPrimary := true
	if body.SetAsPrimary != nil {
		setPrimary = *body.SetAsPrimary
	}
	useEP := p.Trusted
	if body.UseEndpoint != nil {
		useEP = *body.UseEndpoint
	}
	apps := body.Apps
	if len(apps) == 0 {
		apps = p.Apps
	}
	keyID, applied, errs := s.ApplyConfirmedConnect(p, apps, setPrimary, useEP)
	s.ClearPendingConnect()
	if s.host != nil && s.host.EmitLog != nil {
		if len(applied) > 0 {
			s.host.EmitLog(fmt.Sprintf("已通过 %s://connect 导入 %s 并同步 %s", s.Scheme(), p.Label, strings.Join(applied, " / ")), "ok")
		} else {
			s.host.EmitLog(fmt.Sprintf("已通过 %s://connect 将 %s 存入加密凭证池", s.Scheme(), p.Label), "ok")
		}
		for _, e := range errs {
			s.host.EmitLog(e, "err")
		}
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      len(errs) == 0,
		"keyId":   keyID,
		"applied": applied,
		"errors":  errs,
	})
}

func (s *Service) HandleDismiss(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind string `json:"kind"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	switch strings.ToLower(strings.TrimSpace(body.Kind)) {
	case "connect":
		s.ClearPendingConnect()
	case "profile":
		s.ClearPendingProfileImportURI()
	case "agtheme", "install-agtheme":
		s.ClearPendingAGThemeInstall()
	default:
		s.ClearPendingConnect()
		s.ClearPendingProfileImportURI()
		s.ClearPendingAGThemeInstall()
	}
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func (s *Service) HandleProtocolRegister(w http.ResponseWriter, r *http.Request) {
	var err error
	if s.deps.RegisterProtocol != nil {
		err = s.deps.RegisterProtocol()
	}
	reg := false
	if s.deps.IsProtocolRegistered != nil {
		reg = s.deps.IsProtocolRegistered()
	}
	w.Header().Set("content-type", "application/json")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error(), "registered": reg})
		return
	}
	if s.host != nil && s.host.EmitLog != nil {
		s.host.EmitLog(fmt.Sprintf("已注册 %s:// 快捷连接协议，现在可一键唤起助手预填", s.Scheme()), "ok")
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "registered": reg})
}
