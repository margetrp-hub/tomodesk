package runtime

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
)

// connectPayload 描述从 ohlao://connect?... 解析出的连接请求（经安全清洗，绝不直接静默落盘）。
type connectPayload struct {
	RawURI     string   `json:"rawUri,omitempty"`
	Key        string   `json:"-"` // 永不向前端原样回显明文 KEY，仅传脱敏 KeyMask
	KeyMask    string   `json:"keyMask"`
	Label      string   `json:"label"`
	Endpoint   string   `json:"endpoint"`
	Host       string   `json:"host"`
	Apps       []string `json:"apps"`
	Model      string   `json:"model,omitempty"`
	Profile    string   `json:"profile,omitempty"`
	Trusted    bool     `json:"trusted"`
	TrustNote  string   `json:"trustNote"`
	ReceivedAt int64    `json:"receivedAt"`
}

// runtimeInstance 用于记录已运行的桌面助手本地 HTTP 端口与会话令牌，支持单实例深链转发。
type runtimeInstance struct {
	PID       int    `json:"pid"`
	Addr      string `json:"addr"`
	Token     string `json:"token"`
	StartedAt int64  `json:"startedAt"`
}

// agThemeInstallPayload 描述从 ohlao://install-agtheme?... 解析出的待确认主题安装请求（绝不静默下载，需前端弹窗确认）。
type agThemeInstallPayload struct {
	Action      string `json:"action"`
	RawURI      string `json:"rawUri,omitempty"`
	DownloadURL string `json:"downloadUrl,omitempty"`
	RepoURL     string `json:"repoUrl,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	PluginID    string `json:"pluginId,omitempty"`
	Name        string `json:"name,omitempty"`
	ReceivedAt  int64  `json:"receivedAt"`
}

var (
	pendingConnectMu     sync.Mutex
	pendingConnect       *connectPayload
	pendingProfileImpMu  sync.Mutex
	pendingProfileURI    string
	pendingAGThemeMu     sync.Mutex
	pendingAGThemeInstall *agThemeInstallPayload
)

// trustedOfficialSuffixes 为 OHLAO 官方与自有镜像域后缀白名单。
var trustedOfficialSuffixes = []string{
	"ohlaoai.com",
}

func isTrustedGatewayEndpoint(raw string) (bool, string) {
	u, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || strings.TrimSpace(u.Host) == "" {
		return false, "非合法 HTTPS 节点地址"
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	for _, sfx := range trustedOfficialSuffixes {
		if host == sfx || strings.HasSuffix(host, "."+sfx) {
			return true, "OHLAO 官方可信域名"
		}
	}
	setMu.Lock()
	eps := append([]string{}, cfg.Endpoints...)
	regs := append([]string{}, cfg.RegisterURLs...)
	setMu.Unlock()
	for _, item := range append(eps, regs...) {
		if pu, perr := neturl.Parse(strings.TrimSpace(item)); perr == nil && strings.EqualFold(pu.Hostname(), host) {
			return true, "已登记的受信任节点"
		}
	}
	return false, fmt.Sprintf("未知第三方域名（%s），请务必确认来源可靠后再导入", host)
}

// parseOhlaoConnectURI 解析并严格校验 ohlao://connect?...（兼容 ohlao://v1/connect、ohlao://import）。
func parseOhlaoConnectURI(raw string) (*connectPayload, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\r\n\x00") {
		return nil, fmt.Errorf("无效的连接链接")
	}
	u, err := neturl.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("无法解析连接链接: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "ohlao") {
		return nil, fmt.Errorf("不支持的协议头: %s", u.Scheme)
	}
	action := strings.ToLower(strings.Trim(strings.TrimSpace(u.Host)+"/"+strings.Trim(u.Path, "/"), "/"))
	switch action {
	case "", "connect", "v1/connect", "import", "v1/import":
	default:
		return nil, fmt.Errorf("不支持的深链动作: %s", action)
	}

	q := u.Query()
	apiKey := strings.TrimSpace(firstNonEmpty(q.Get("key"), q.Get("apiKey"), q.Get("token")))
	if apiKey == "" {
		return nil, fmt.Errorf("连接链接缺少 API Key 参数")
	}
	if strings.ContainsAny(apiKey, " \t\r\n") || len(apiKey) < 8 || len(apiKey) > 512 {
		return nil, fmt.Errorf("API Key 格式异常")
	}

	epRaw := strings.TrimSpace(firstNonEmpty(q.Get("endpoint"), q.Get("base"), q.Get("url")))
	if epRaw == "" {
		epRaw = activeEndpoint()
	}
	if epRaw != "" && !strings.Contains(epRaw, "://") {
		epRaw = "https://" + epRaw
	}
	epURL, err := neturl.Parse(epRaw)
	if err != nil || !strings.EqualFold(epURL.Scheme, "https") || strings.TrimSpace(epURL.Host) == "" {
		return nil, fmt.Errorf("节点地址必须为合法 HTTPS URL")
	}
	normEP := normalizeGatewayURL(epURL.String())
	trusted, trustNote := isTrustedGatewayEndpoint(normEP)

	label := strings.TrimSpace(firstNonEmpty(q.Get("label"), q.Get("name"), q.Get("group")))
	if len(label) > 64 {
		label = label[:64]
	}
	if label == "" {
		label = "一键导入 KEY"
	}

	appsRaw := strings.TrimSpace(firstNonEmpty(q.Get("apps"), q.Get("app")))
	apps := parseConnectApps(appsRaw)

	model := strings.TrimSpace(q.Get("model"))
	if len(model) > 128 {
		model = model[:128]
	}
	prof := strings.ToLower(strings.TrimSpace(q.Get("profile")))

	return &connectPayload{
		RawURI:     redactSecrets(raw),
		Key:        apiKey,
		KeyMask:    maskKey(apiKey),
		Label:      label,
		Endpoint:   normEP,
		Host:       strings.ToLower(epURL.Hostname()),
		Apps:       apps,
		Model:      model,
		Profile:    prof,
		Trusted:    trusted,
		TrustNote:  trustNote,
		ReceivedAt: time.Now().Unix(),
	}, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func parseConnectApps(raw string) []string {
	if raw == "" {
		return nil
	}
	if strings.EqualFold(raw, "all") {
		out := make([]string, 0, len(platformRegistry))
		for _, p := range platformRegistry {
			out = append(out, p.ID)
		}
		return out
	}
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		switch p {
		case "claudecode", "claude-code":
			p = "claude"
		case "geminicli", "gemini-cli":
			p = "gemini"
		case "ag":
			p = "antigravity"
		}
		if _, ok := findPlatformMeta(p); ok && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func setPendingConnect(p *connectPayload) {
	pendingConnectMu.Lock()
	pendingConnect = p
	pendingConnectMu.Unlock()
	if p != nil {
		b, _ := json.Marshal(map[string]any{"deeplink": p})
		broadcastRawEvent(string(b))
	}
}

func getPendingConnect() *connectPayload {
	pendingConnectMu.Lock()
	defer pendingConnectMu.Unlock()
	if pendingConnect == nil {
		return nil
	}
	cp := *pendingConnect
	cp.Apps = append([]string(nil), pendingConnect.Apps...)
	return &cp
}

func clearPendingConnect() {
	pendingConnectMu.Lock()
	pendingConnect = nil
	pendingConnectMu.Unlock()
}

func isInstallAGThemeURI(raw string) bool {
	u, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "ohlao") {
		return false
	}
	action := strings.ToLower(strings.Trim(strings.TrimSpace(u.Host)+"/"+strings.Trim(u.Path, "/"), "/"))
	return action == "install-agtheme" || action == "v1/install-agtheme"
}

// parseOhlaoInstallAGThemeURI 严格校验 ohlao://install-agtheme?url=...（或 ?repoUrl=...），
// 强制白名单域名与 SHA-256 格式校验，仅生成待确认对象交由前端弹窗确认后安装。
func parseOhlaoInstallAGThemeURI(raw string) (*agThemeInstallPayload, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\r\n\x00") {
		return nil, fmt.Errorf("无效的主题安装深链")
	}
	u, err := neturl.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("无法解析主题安装深链: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "ohlao") {
		return nil, fmt.Errorf("不支持的协议头: %s", u.Scheme)
	}
	action := strings.ToLower(strings.Trim(strings.TrimSpace(u.Host)+"/"+strings.Trim(u.Path, "/"), "/"))
	if action != "install-agtheme" && action != "v1/install-agtheme" {
		return nil, fmt.Errorf("不支持的深链动作: %s", action)
	}

	q := u.Query()
	dlURL := strings.TrimSpace(firstNonEmpty(q.Get("url"), q.Get("downloadUrl"), q.Get("packageUrl")))
	repoURL := strings.TrimSpace(firstNonEmpty(q.Get("repoUrl"), q.Get("repo")))
	sha := strings.ToLower(strings.TrimSpace(q.Get("sha256")))
	pluginID := sanitizeAGPluginID(firstNonEmpty(q.Get("pluginId"), q.Get("id")))
	name := strings.TrimSpace(firstNonEmpty(q.Get("name"), q.Get("title")))
	if len(name) > 80 {
		name = name[:80]
	}

	if sha != "" && !isValidSHA256Hex(sha) {
		return nil, fmt.Errorf("sha256 参数必须为 64 位十六进制摘要")
	}
	if dlURL == "" && repoURL == "" {
		return nil, fmt.Errorf("ohlao://install-agtheme 缺少 url 或 repoUrl 参数")
	}

	if repoURL != "" {
		ghURLs, ghRepo, isGH, ghErr := resolveGitHubThemeRepoArchiveURLs(repoURL)
		if ghErr != nil {
			return nil, ghErr
		}
		if isGH {
			for _, gu := range ghURLs {
				if !isAllowedAGThemeRemoteURL(gu) {
					return nil, fmt.Errorf("仓库下载地址不在安全白名单内: %s", gu)
				}
			}
			if pluginID == "" {
				pluginID = ghRepo
			}
		} else if !isAllowedAGThemeRemoteURL(repoURL) {
			return nil, fmt.Errorf("主题地址不在安全白名单内: %s", repoURL)
		}
	}
	if dlURL != "" {
		ghURLs, ghRepo, isGH, ghErr := resolveGitHubThemeRepoArchiveURLs(dlURL)
		if ghErr != nil {
			return nil, ghErr
		}
		if isGH {
			for _, gu := range ghURLs {
				if !isAllowedAGThemeRemoteURL(gu) {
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
		} else if !isAllowedAGThemeRemoteURL(dlURL) {
			return nil, fmt.Errorf("主题下载地址不在安全白名单内: %s", dlURL)
		}
	}

	if name == "" {
		name = firstNonEmpty(pluginID, "社区主题包")
	}

	return &agThemeInstallPayload{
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

func setPendingAGThemeInstall(p *agThemeInstallPayload) {
	pendingAGThemeMu.Lock()
	pendingAGThemeInstall = p
	pendingAGThemeMu.Unlock()
	if p != nil {
		b, _ := json.Marshal(map[string]any{"deeplinkAgTheme": p})
		broadcastRawEvent(string(b))
	}
}

func getPendingAGThemeInstall() *agThemeInstallPayload {
	pendingAGThemeMu.Lock()
	defer pendingAGThemeMu.Unlock()
	if pendingAGThemeInstall == nil {
		return nil
	}
	cp := *pendingAGThemeInstall
	return &cp
}

func clearPendingAGThemeInstall() {
	pendingAGThemeMu.Lock()
	pendingAGThemeInstall = nil
	pendingAGThemeMu.Unlock()
}

func isImportProfileURI(raw string) bool {
	u, err := neturl.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "ohlao") {
		return false
	}
	action := strings.ToLower(strings.Trim(strings.TrimSpace(u.Host)+"/"+strings.Trim(u.Path, "/"), "/"))
	return action == "import-profile" || action == "v1/import-profile"
}

// parseOhlaoImportProfileURI 严格校验 ohlao://import-profile?url=... 或 ?data=...，
// 仅生成安全待预览 URI 供前端弹出 dry-run 差异确认框，绝不静默自动应用外部快照。
func parseOhlaoImportProfileURI(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\r\n\x00") {
		return "", fmt.Errorf("无效的配置快照深链")
	}
	u, err := neturl.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("无法解析配置快照深链: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "ohlao") {
		return "", fmt.Errorf("不支持的协议头: %s", u.Scheme)
	}
	action := strings.ToLower(strings.Trim(strings.TrimSpace(u.Host)+"/"+strings.Trim(u.Path, "/"), "/"))
	if action != "import-profile" && action != "v1/import-profile" {
		return "", fmt.Errorf("不支持的配置快照动作: %s", action)
	}

	q := u.Query()
	if dataParam := strings.TrimSpace(q.Get("data")); dataParam != "" {
		decoded, derr := decodeBase64ProfileData(dataParam)
		if derr != nil {
			return "", derr
		}
		if _, perr := parseOhlaoProfileDocument(decoded); perr != nil {
			return "", perr
		}
		return "ohlao://import-profile?data=" + dataParam, nil
	}
	if urlParam := strings.TrimSpace(q.Get("url")); urlParam != "" {
		validURL, uerr := validateWhitelistedProfileURL(urlParam)
		if uerr != nil {
			return "", uerr
		}
		return "ohlao://import-profile?url=" + neturl.QueryEscape(validURL.String()), nil
	}
	return "", fmt.Errorf("ohlao://import-profile 缺少 url 或 data 参数")
}

func setPendingProfileImportURI(cleanURI string) {
	pendingProfileImpMu.Lock()
	pendingProfileURI = strings.TrimSpace(cleanURI)
	pendingProfileImpMu.Unlock()
	if strings.TrimSpace(cleanURI) != "" {
		b, _ := json.Marshal(map[string]any{
			"deeplinkProfile": map[string]any{
				"uri":        cleanURI,
				"receivedAt": time.Now().Unix(),
			},
		})
		broadcastRawEvent(string(b))
	}
}

func getPendingProfileImportURI() string {
	pendingProfileImpMu.Lock()
	defer pendingProfileImpMu.Unlock()
	return pendingProfileURI
}

func clearPendingProfileImportURI() {
	pendingProfileImpMu.Lock()
	pendingProfileURI = ""
	pendingProfileImpMu.Unlock()
}

func broadcastRawEvent(rawJSON string) {
	logMu.Lock()
	for ch := range subs {
		select {
		case ch <- rawJSON:
		default:
		}
	}
	logMu.Unlock()
}

func runtimeInstancePath() string {
	return filepath.Join(appData(), appName, "runtime.json")
}

func writeRuntimeInstance(addr string) {
	inst := runtimeInstance{
		PID:       os.Getpid(),
		Addr:      addr,
		Token:     sessionToken,
		StartedAt: time.Now().Unix(),
	}
	b, err := json.Marshal(inst)
	if err != nil {
		return
	}
	_ = atomicWriteFile(runtimeInstancePath(), b, 0o600)
}

func cleanupRuntimeInstance() {
	raw, err := os.ReadFile(runtimeInstancePath())
	if err != nil {
		return
	}
	var inst runtimeInstance
	if json.Unmarshal(raw, &inst) == nil && inst.PID == os.Getpid() {
		_ = os.Remove(runtimeInstancePath())
	}
}

// forwardDeeplinkToRunningInstance 尝试将深链投递到已运行的桌面助手实例，避免重复开多窗。
func forwardDeeplinkToRunningInstance(rawURI string) bool {
	raw, err := os.ReadFile(runtimeInstancePath())
	if err != nil {
		return false
	}
	var inst runtimeInstance
	if json.Unmarshal(raw, &inst) != nil || strings.TrimSpace(inst.Addr) == "" || strings.TrimSpace(inst.Token) == "" {
		return false
	}
	if inst.PID == os.Getpid() {
		return false
	}
	allowRunningInstanceForeground(inst.PID)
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

// focusRunningInstance 唤醒已在运行的桌面助手实例并恢复置顶；兼容旧版实例无 /api/window/focus 的场景。
func focusRunningInstance() bool {
	raw, err := os.ReadFile(runtimeInstancePath())
	if err != nil {
		return false
	}
	var inst runtimeInstance
	if json.Unmarshal(raw, &inst) != nil || strings.TrimSpace(inst.Addr) == "" || strings.TrimSpace(inst.Token) == "" {
		return false
	}
	if inst.PID == os.Getpid() {
		return false
	}
	allowRunningInstanceForeground(inst.PID)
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
	// 旧版实例（<= v3.4.0）未注册 /api/window/focus 时返回 404，说明其本地服务确已存活：直接按 PID 恢复置顶。
	if resp.StatusCode == http.StatusNotFound {
		_ = focusWindowByPID(inst.PID)
		return true
	}
	return false
}

// applyConfirmedConnect 在用户明确点击“确认导入”后，将 Key 写入 DPAPI 凭证池并按选择下发各端配置。
func applyConfirmedConnect(p *connectPayload, targetApps []string, setAsPrimary bool, useEndpoint bool) (keyID string, applied []string, errs []string) {
	if p == nil || strings.TrimSpace(p.Key) == "" {
		return "", nil, []string{"无待导入的连接请求"}
	}
	setMu.Lock()
	existingID := ""
	for i := range cfg.Keys {
		if strings.TrimSpace(cfg.Keys[i].Key) == p.Key {
			existingID = cfg.Keys[i].ID
			if strings.TrimSpace(p.Label) != "" && strings.TrimSpace(cfg.Keys[i].Label) == "" {
				cfg.Keys[i].Label = p.Label
			}
			break
		}
	}
	if existingID == "" {
		existingID = fmt.Sprintf("k%d", time.Now().UnixNano())
		cfg.Keys = append(cfg.Keys, keyEntry{
			ID:    existingID,
			Key:   p.Key,
			Label: p.Label,
		})
	}
	if setAsPrimary || cfg.CurrentID == "" {
		cfg.CurrentID = existingID
		cfg.Key = ""
	}
	if useEndpoint && strings.TrimSpace(p.Endpoint) != "" {
		found := false
		for _, ep := range cfg.Endpoints {
			if normalizeGatewayURL(ep) == p.Endpoint {
				found = true
				break
			}
		}
		if !found {
			cfg.Endpoints = append(cfg.Endpoints, p.Endpoint)
		}
		cfg.PinnedEndpoint = p.Endpoint
		cfg.BestEndpoint = p.Endpoint
	}
	setMu.Unlock()
	saveSettings()

	ep := activeEndpoint()
	reg := activeRegister()
	for _, pid := range targetApps {
		pid = strings.ToLower(strings.TrimSpace(pid))
		meta, ok := findPlatformMeta(pid)
		if !ok {
			continue
		}
		setMu.Lock()
		if cfg.PlatformKeys == nil {
			cfg.PlatformKeys = map[string]string{}
		}
		cfg.PlatformKeys[pid] = existingID
		if p.Model != "" {
			if cfg.PlatformModels == nil {
				cfg.PlatformModels = map[string]string{}
			}
			cfg.PlatformModels[pid] = p.Model
		}
		setMu.Unlock()
		setPlatformMode(pid, "gateway")

		if pid == "antigravity" {
			dir := resolveDir()
			if dir == "" {
				errs = append(errs, "Antigravity 未检测到安装目录，已仅保存 KEY 绑定")
				continue
			}
			if _, err := applyShim(dir); err != nil {
				errs = append(errs, "Antigravity 垫片写入失败: "+err.Error())
				continue
			}
			if _, err := writeGatewayConfig(dir, ep, p.Key); err != nil {
				errs = append(errs, "Antigravity 通道写入失败: "+err.Error())
				continue
			}
			_ = protectAutoUpdate(dir)
			applied = append(applied, meta.Name)
			continue
		}

		if pid == "magpie" {
			mode := "uri"
			if findMagpieCLI() != "" {
				mode = "cli"
			}
			if err := applyMagpiePlatform(ep, reg, p.Key, mode, true); err != nil {
				errs = append(errs, "Magpie 导入失败: "+err.Error())
				continue
			}
			applied = append(applied, meta.Name)
			continue
		}

		var models []string
		if pid == "opencode" || pid == "pi" {
			models = fetchGatewayModels(ep, p.Key)
		}
		if err := applyNonAGPlatform(pid, ep, p.Key, p.Label, platformProto(pid), models); err != nil {
			errs = append(errs, fmt.Sprintf("%s 配置失败: %s", meta.Name, err.Error()))
			continue
		}
		applied = append(applied, meta.Name)
	}
	saveSettings()
	return existingID, applied, errs
}

func apiDeeplinkPending(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"pending":            getPendingConnect(),
		"pendingProfile":     getPendingProfileImportURI(),
		"pendingAgTheme":     getPendingAGThemeInstall(),
		"protocolRegistered": isOhlaoProtocolRegistered(),
	})
}

func apiDeeplinkReceive(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URI string `json:"uri"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid payload", http.StatusBadRequest)
		return
	}
	if isImportProfileURI(body.URI) {
		cleanURI, err := parseOhlaoImportProfileURI(body.URI)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		setPendingProfileImportURI(cleanURI)
		focusMainWindow()
		w.Header().Set("content-type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "pendingProfile": cleanURI})
		return
	}
	if isInstallAGThemeURI(body.URI) {
		agReq, err := parseOhlaoInstallAGThemeURI(body.URI)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		setPendingAGThemeInstall(agReq)
		focusMainWindow()
		w.Header().Set("content-type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "pendingAgTheme": agReq})
		return
	}
	p, err := parseOhlaoConnectURI(body.URI)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	setPendingConnect(p)
	focusMainWindow()
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "pending": p})
}

func apiDeeplinkConfirm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Apps         []string `json:"apps"`
		SetAsPrimary *bool    `json:"setAsPrimary"`
		UseEndpoint  *bool    `json:"useEndpoint"`
		AllowUntrust bool     `json:"allowUntrusted"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	p := getPendingConnect()
	if p == nil {
		http.Error(w, "no pending connect request", http.StatusNotFound)
		return
	}
	if !p.Trusted && !body.AllowUntrust {
		http.Error(w, "非官方白名单域名需要显式勾选确认", http.StatusForbidden)
		return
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
	keyID, applied, errs := applyConfirmedConnect(p, apps, setPrimary, useEP)
	clearPendingConnect()
	if len(applied) > 0 {
		emit(fmt.Sprintf("已通过 ohlao://connect 导入 %s 并同步 %s", p.Label, strings.Join(applied, " / ")), "ok")
	} else {
		emit(fmt.Sprintf("已通过 ohlao://connect 将 %s 存入加密凭证池", p.Label), "ok")
	}
	for _, e := range errs {
		emit(e, "err")
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"ok":      len(errs) == 0,
		"keyId":   keyID,
		"applied": applied,
		"errors":  errs,
	})
}

func apiDeeplinkDismiss(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind string `json:"kind"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	switch strings.ToLower(strings.TrimSpace(body.Kind)) {
	case "connect":
		clearPendingConnect()
	case "profile":
		clearPendingProfileImportURI()
	case "agtheme", "install-agtheme":
		clearPendingAGThemeInstall()
	default:
		clearPendingConnect()
		clearPendingProfileImportURI()
		clearPendingAGThemeInstall()
	}
	w.Header().Set("content-type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true})
}

func apiProtocolRegister(w http.ResponseWriter, r *http.Request) {
	err := registerOhlaoProtocol()
	w.Header().Set("content-type", "application/json")
	if err != nil {
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error(), "registered": isOhlaoProtocolRegistered()})
		return
	}
	emit("已注册 ohlao:// 快捷连接协议，现在可从官网一键直连助手", "ok")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "registered": isOhlaoProtocolRegistered()})
}
