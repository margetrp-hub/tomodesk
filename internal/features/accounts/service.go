package accounts

import (
	"errors"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
	"github.com/margetrp-hub/tomodesk/internal/platform/sysutil"
)

// PlatformMeta describes the minimal platform identity metadata needed by account key sync.
type PlatformMeta struct {
	ID   string
	Name string
}

// QuotaEndpoints holds the upstream official quota query base URLs.
type QuotaEndpoints struct {
	CodexUsageURL       string
	CodexTokenURL       string
	ClaudeUsageURL      string
	ClaudeProfileURL    string
	ClaudeTokenURL      string
	AGDailyCloudCodeURL string
	AGProdCloudCodeURL  string
	AGTokenURL          string
	AGUserInfoURL       string
	GeminiCloudCodeURL  string
	GeminiTokenURL      string
}

// OAuthClientConfig holds native desktop OAuth client parameters injected by an edition or env.
type OAuthClientConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURI  string
}

// Deps injects the platform-layer callbacks required by the Accounts & Official Auth feature
// without importing internal/runtime.
type Deps struct {
	ApplyNonAGPlatform            func(id, ep, apiKey, keyLabel, proto string, models []string) error
	ApplyMagpiePlatform           func(ep, regURL, apiKey, mode string, includeKey bool) error
	RestoreNonAGPlatform          func(id string) error
	FetchGatewayModels            func(endpoint, apiKey string) []string
	FindMagpieCLI                 func() string
	FindPlatformMeta              func(id string) (PlatformMeta, bool)
	PlatformMode                  func(platformID string) string
	SetPlatformMode               func(platformID, mode string)
	PlatformProto                 func(platformID string) string
	PlatformRegistry              func() []PlatformMeta
	NormalizeSub2APIGroupPlatform func(raw string) string

	// Optional hooks used by tests or runtime adapters.
	IsTestURLAllowed func(norm string) bool
	QuotaEndpoints   func() QuotaEndpoints
	AntigravityOAuth func() OAuthClientConfig
	GeminiOAuth      func() OAuthClientConfig
}

// Service manages cloud site account auth, API key lifecycle sync, and official multi-account vaulting.
type Service struct {
	host *appctx.Host
	deps Deps

	// Cloud account hub state.
	accountMu            sync.Mutex
	accountRefreshMu     sync.Mutex
	accountCache         *Session
	accountLoadedPath    string
	accountGroupsCache   map[int64]GroupItem
	accountCloudLocalMap map[int64]string
	accountLocalKeySeq   uint64

	// Service-local test site allowlist (unit tests only; empty in production).
	testMu          sync.RWMutex
	testAllowedURLs map[string]bool

	// Official accounts vault state.
	officialAcctMu         sync.Mutex
	officialAcctVault      *officialAccountVault
	officialAcctLoadedPath string

	// Service-local quota endpoint overrides (unit tests only).
	quotaMu        sync.RWMutex
	quotaOverrides *QuotaEndpoints

	// Official OAuth session store & loopback callback listeners.
	oauthMu       sync.Mutex
	oauthSessions map[string]*officialOAuthSession
	oauthServers  map[string]*http.Server
}

// NewService constructs an isolated Accounts & Official Auth service backed by host and deps.
func NewService(host *appctx.Host, deps Deps) *Service {
	return &Service{
		host:                 host,
		deps:                 deps,
		accountCloudLocalMap: map[int64]string{},
	}
}

// RegisterTestSite temporarily allows a local httptest.Server base URL for this Service instance.
func (s *Service) RegisterTestSite(baseURL string) func() {
	norm := strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	s.testMu.Lock()
	if s.testAllowedURLs == nil {
		s.testAllowedURLs = map[string]bool{}
	}
	s.testAllowedURLs[norm] = true
	s.testMu.Unlock()
	return func() {
		s.testMu.Lock()
		delete(s.testAllowedURLs, norm)
		s.testMu.Unlock()
	}
}

// SetQuotaEndpoints overrides official quota query endpoints on this Service instance (for unit tests).
func (s *Service) SetQuotaEndpoints(ep QuotaEndpoints) {
	cp := ep
	s.quotaMu.Lock()
	s.quotaOverrides = &cp
	s.quotaMu.Unlock()
}

func (s *Service) quotaEndpoints() QuotaEndpoints {
	var ep QuotaEndpoints
	if s.deps.QuotaEndpoints != nil {
		ep = s.deps.QuotaEndpoints()
	} else {
		ep = QuotaEndpoints{
			CodexUsageURL:       DefaultCodexUsageURL,
			ClaudeUsageURL:      DefaultClaudeUsageURL,
			AGDailyCloudCodeURL: DefaultAGDailyCloudCodeURL,
			AGProdCloudCodeURL:  DefaultAGProdCloudCodeURL,
			GeminiCloudCodeURL:  DefaultGeminiCloudCodeURL,
		}
	}
	s.quotaMu.RLock()
	if s.quotaOverrides != nil {
		ov := *s.quotaOverrides
		if ov.CodexUsageURL != "" {
			ep.CodexUsageURL = ov.CodexUsageURL
		}
		if ov.CodexTokenURL != "" {
			ep.CodexTokenURL = ov.CodexTokenURL
		}
		if ov.ClaudeUsageURL != "" {
			ep.ClaudeUsageURL = ov.ClaudeUsageURL
		}
		if ov.ClaudeProfileURL != "" {
			ep.ClaudeProfileURL = ov.ClaudeProfileURL
		}
		if ov.ClaudeTokenURL != "" {
			ep.ClaudeTokenURL = ov.ClaudeTokenURL
		}
		if ov.AGDailyCloudCodeURL != "" {
			ep.AGDailyCloudCodeURL = ov.AGDailyCloudCodeURL
		}
		if ov.AGProdCloudCodeURL != "" {
			ep.AGProdCloudCodeURL = ov.AGProdCloudCodeURL
		}
		if ov.AGTokenURL != "" {
			ep.AGTokenURL = ov.AGTokenURL
		}
		if ov.AGUserInfoURL != "" {
			ep.AGUserInfoURL = ov.AGUserInfoURL
		}
		if ov.GeminiCloudCodeURL != "" {
			ep.GeminiCloudCodeURL = ov.GeminiCloudCodeURL
		}
		if ov.GeminiTokenURL != "" {
			ep.GeminiTokenURL = ov.GeminiTokenURL
		}
	}
	if ep.CodexTokenURL == "" {
		ep.CodexTokenURL = DefaultCodexTokenURL
	}
	if ep.ClaudeTokenURL == "" {
		ep.ClaudeTokenURL = DefaultClaudeTokenURL
	}
	if ep.ClaudeProfileURL == "" {
		ep.ClaudeProfileURL = DefaultClaudeProfileURL
	}
	if ep.AGTokenURL == "" {
		ep.AGTokenURL = DefaultAGGoogleTokenURL
	}
	if ep.AGUserInfoURL == "" {
		ep.AGUserInfoURL = DefaultAGGoogleUserInfoURL
	}
	if ep.GeminiTokenURL == "" {
		ep.GeminiTokenURL = DefaultAGGoogleTokenURL
	}
	s.quotaMu.RUnlock()
	return ep
}

func (s *Service) appDataDir() string {
	if s.host != nil && s.host.AppDataDir != nil {
		return s.host.AppDataDir()
	}
	return sysutil.AppDataDir()
}

func (s *Service) appName() string {
	if s.host != nil && s.host.AppName != nil {
		if name := strings.TrimSpace(s.host.AppName()); name != "" {
			return name
		}
	}
	return "TomoDesk"
}

func (s *Service) homeDir() string {
	if s.host != nil && s.host.HomeDir != nil {
		return s.host.HomeDir()
	}
	return clientpaths.HomeDir()
}

func (s *Service) codexHomeDir() string {
	if d := strings.TrimSpace(os.Getenv("CODEX_HOME")); d != "" {
		return d
	}
	if s.host != nil && s.host.HomeDir != nil {
		if h := strings.TrimSpace(s.host.HomeDir()); h != "" {
			return filepath.Join(h, ".codex")
		}
	}
	return clientpaths.CodexHomeDir()
}

func (s *Service) version() string {
	if s.host != nil && s.host.Version != nil {
		return s.host.Version()
	}
	return "0.0.0"
}

func (s *Service) userAgent() string {
	app := strings.TrimSpace(s.appName())
	if app == "" {
		app = "TomoDesk"
	}
	ver := strings.TrimSpace(s.version())
	if ver == "" {
		ver = "dev"
	}
	return app + "/" + ver
}

func (s *Service) officialAccountSites() []string {
	if s.host != nil && s.host.OfficialAccountSites != nil {
		return s.host.OfficialAccountSites()
	}
	return nil
}

func (s *Service) officialAccountHosts() map[string]bool {
	if s.host != nil && s.host.OfficialAccountHosts != nil {
		return s.host.OfficialAccountHosts()
	}
	out := map[string]bool{}
	for _, raw := range s.officialAccountSites() {
		if u, err := neturl.Parse(raw); err == nil && u.Hostname() != "" {
			out[strings.ToLower(u.Hostname())] = true
		}
	}
	return out
}

func (s *Service) settingsSnapshot() coresettings.Settings {
	if s.host != nil && s.host.SettingsSnapshot != nil {
		return s.host.SettingsSnapshot()
	}
	return coresettings.Settings{}
}

func (s *Service) updateSettings(fn func(*coresettings.Settings)) {
	if s.host != nil && s.host.UpdateSettings != nil {
		s.host.UpdateSettings(fn)
	}
}

func (s *Service) saveSettings() {
	if s.host != nil && s.host.SaveSettings != nil {
		s.host.SaveSettings()
	}
}

func (s *Service) activeEndpoint() string {
	if s.host != nil && s.host.ActiveEndpoint != nil {
		return s.host.ActiveEndpoint()
	}
	return ""
}

func (s *Service) activeRegister() string {
	if s.host != nil && s.host.ActiveRegister != nil {
		return s.host.ActiveRegister()
	}
	return ""
}

func (s *Service) emitLog(text, kind string) {
	if s.host != nil && s.host.EmitLog != nil {
		s.host.EmitLog(text, kind)
	}
}

func (s *Service) protect(plain []byte) (string, error) {
	if s.host == nil || s.host.Protect == nil {
		return "", errors.New("vault protect handler not configured")
	}
	return s.host.Protect(plain)
}

func (s *Service) unprotect(enc string) ([]byte, error) {
	if s.host == nil || s.host.Unprotect == nil {
		return nil, errors.New("vault unprotect handler not configured")
	}
	return s.host.Unprotect(enc)
}

func (s *Service) resolveAGDir() string {
	if s.host != nil && s.host.ResolveAGDir != nil {
		return s.host.ResolveAGDir()
	}
	return ""
}

func (s *Service) agVersion(dir string) string {
	if s.host != nil && s.host.AGVersion != nil {
		return s.host.AGVersion(dir)
	}
	return ""
}

func (s *Service) applyShim(dir string) (bool, error) {
	if s.host != nil && s.host.ApplyShim != nil {
		return s.host.ApplyShim(dir)
	}
	return false, errors.New("apply shim handler not configured")
}

func (s *Service) writeGatewayConfig(dir, ep, key string) (bool, error) {
	if s.host != nil && s.host.WriteGatewayConfig != nil {
		return s.host.WriteGatewayConfig(dir, ep, key)
	}
	return false, errors.New("write gateway config handler not configured")
}

func (s *Service) disableGatewayForOfficial(dir string) (bool, error) {
	if s.host != nil && s.host.DisableGatewayForOfficial != nil {
		return s.host.DisableGatewayForOfficial(dir)
	}
	return false, nil
}

func (s *Service) protectAutoUpdate(dir string) error {
	if s.host != nil && s.host.ProtectAutoUpdate != nil {
		return s.host.ProtectAutoUpdate(dir)
	}
	return nil
}

func (s *Service) launchAGApp(dir string, restart bool) {
	if s.host != nil && s.host.LaunchAGApp != nil {
		s.host.LaunchAGApp(dir, restart)
	}
}

func (s *Service) findPlatformMeta(id string) (PlatformMeta, bool) {
	if s.deps.FindPlatformMeta != nil {
		return s.deps.FindPlatformMeta(id)
	}
	return PlatformMeta{}, false
}

func (s *Service) platformRegistry() []PlatformMeta {
	if s.deps.PlatformRegistry != nil {
		return s.deps.PlatformRegistry()
	}
	return nil
}

func (s *Service) platformMode(platformID string) string {
	if s.deps.PlatformMode != nil {
		return s.deps.PlatformMode(platformID)
	}
	return ""
}

func (s *Service) setPlatformMode(platformID, mode string) {
	if s.deps.SetPlatformMode != nil {
		s.deps.SetPlatformMode(platformID, mode)
	}
}

func (s *Service) platformProto(platformID string) string {
	if s.deps.PlatformProto != nil {
		return s.deps.PlatformProto(platformID)
	}
	return ""
}

func (s *Service) normalizeSub2APIGroupPlatform(raw string) string {
	if s.deps.NormalizeSub2APIGroupPlatform != nil {
		return s.deps.NormalizeSub2APIGroupPlatform(raw)
	}
	return strings.ToLower(strings.TrimSpace(raw))
}

func (s *Service) findMagpieCLI() string {
	if s.deps.FindMagpieCLI != nil {
		return s.deps.FindMagpieCLI()
	}
	return ""
}

func (s *Service) applyMagpiePlatform(ep, regURL, apiKey, mode string, includeKey bool) error {
	if s.deps.ApplyMagpiePlatform != nil {
		return s.deps.ApplyMagpiePlatform(ep, regURL, apiKey, mode, includeKey)
	}
	return errors.New("apply magpie platform handler not configured")
}

func (s *Service) fetchGatewayModels(endpoint, apiKey string) []string {
	if s.deps.FetchGatewayModels != nil {
		return s.deps.FetchGatewayModels(endpoint, apiKey)
	}
	return nil
}

func (s *Service) applyNonAGPlatform(id, ep, apiKey, keyLabel, proto string, models []string) error {
	if s.deps.ApplyNonAGPlatform != nil {
		return s.deps.ApplyNonAGPlatform(id, ep, apiKey, keyLabel, proto, models)
	}
	return errors.New("apply platform handler not configured")
}

func (s *Service) restoreNonAGPlatform(id string) error {
	if s.deps.RestoreNonAGPlatform != nil {
		return s.deps.RestoreNonAGPlatform(id)
	}
	return nil
}
