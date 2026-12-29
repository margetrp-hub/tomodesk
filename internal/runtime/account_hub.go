package runtime

import (
	"net/http"
	neturl "net/url"
	"strings"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/accounts"
)

type (
	accountSession      = accounts.Session
	accountStateView    = accounts.StateView
	accountGroupItem    = accounts.GroupItem
	accountCloudKeyView = accounts.CloudKeyView
)

var (
	accountOfficialSites = append([]string(nil), editionOfficialAccountSites...)
	accountOfficialHosts = func() map[string]bool {
		m := map[string]bool{}
		for _, raw := range editionOfficialAccountSites {
			if u, err := neturl.Parse(raw); err == nil && u.Hostname() != "" {
				m[strings.ToLower(u.Hostname())] = true
			}
		}
		return m
	}()

	accountTestMu          sync.RWMutex
	accountTestAllowedURLs map[string]bool

	accountJWTRe         = textutil.AccountJWTRe
	accountPersonalKeyRe = textutil.AccountPersonalKeyRe

	accountsSvcOnce sync.Once
	accountsSvc     *accounts.Service
)

func getAccountsService() *accounts.Service {
	accountsSvcOnce.Do(func() {
		accountsSvc = accounts.NewService(runtimeHost, accounts.Deps{
			ApplyNonAGPlatform:   applyNonAGPlatform,
			ApplyMagpiePlatform:  applyMagpiePlatform,
			RestoreNonAGPlatform: restoreNonAGPlatform,
			FetchGatewayModels:   fetchGatewayModels,
			FindMagpieCLI:        findMagpieCLI,
			FindPlatformMeta: func(id string) (accounts.PlatformMeta, bool) {
				m, ok := findPlatformMeta(id)
				return accounts.PlatformMeta{ID: m.ID, Name: m.Name}, ok
			},
			PlatformMode:    platformMode,
			SetPlatformMode: setPlatformMode,
			PlatformProto:   platformProto,
			PlatformRegistry: func() []accounts.PlatformMeta {
				out := make([]accounts.PlatformMeta, 0, len(platformRegistry))
				for _, p := range platformRegistry {
					out = append(out, accounts.PlatformMeta{ID: p.ID, Name: p.Name})
				}
				return out
			},
			NormalizeSub2APIGroupPlatform: normalizeSub2APIGroupPlatform,
			IsTestURLAllowed: func(norm string) bool {
				accountTestMu.RLock()
				ok := accountTestAllowedURLs[norm]
				accountTestMu.RUnlock()
				return ok
			},
			QuotaEndpoints: func() accounts.QuotaEndpoints {
				return accounts.QuotaEndpoints{
					CodexUsageURL:       officialCodexUsageURL,
					ClaudeUsageURL:      officialClaudeUsageURL,
					ClaudeProfileURL:    officialClaudeProfileURL,
					AGDailyCloudCodeURL: officialAGDailyCloudCodeURL,
					AGProdCloudCodeURL:  officialAGProdCloudCodeURL,
					GeminiCloudCodeURL:  officialGeminiCloudCodeURL,
				}
			},
			AntigravityOAuth: func() accounts.OAuthClientConfig {
				return accounts.OAuthClientConfig{
					ClientID:     editionAntigravityOAuth.ClientID,
					ClientSecret: editionAntigravityOAuth.ClientSecret,
					RedirectURI:  editionAntigravityOAuth.RedirectURI,
				}
			},
			GeminiOAuth: func() accounts.OAuthClientConfig {
				return accounts.OAuthClientConfig{
					ClientID:     editionGeminiOAuth.ClientID,
					ClientSecret: editionGeminiOAuth.ClientSecret,
					RedirectURI:  editionGeminiOAuth.RedirectURI,
				}
			},
		})
	})
	return accountsSvc
}

func officialAccountSitesCopy() []string              { return getAccountsService().OfficialSitesCopy() }
func allowedAccountSitesCopy() []string               { return getAccountsService().AllowedSitesCopy() }
func cachedAccountGroupsSnapshot() []accountGroupItem { return getAccountsService().CachedGroupsSnapshot() }
func validateAccountSiteURL(raw string) (string, error) {
	return getAccountsService().ValidateSiteURL(raw)
}
func accountSessionPath() string                 { return getAccountsService().SessionPath() }
func resetAccountSessionMemory()                 { getAccountsService().ResetSessionMemory() }
func loadAccountSession() *accountSession        { return getAccountsService().LoadSession() }
func saveAccountSession(s *accountSession) error { return getAccountsService().SaveSession(s) }
func clearAccountSession()                       { getAccountsService().ClearSession() }

func apiAccountState(w http.ResponseWriter, r *http.Request)    { getAccountsService().HandleAccountState(w, r) }
func apiAccountLogin(w http.ResponseWriter, r *http.Request)    { getAccountsService().HandleAccountLogin(w, r) }
func apiAccountLogin2FA(w http.ResponseWriter, r *http.Request) { getAccountsService().HandleAccountLogin2FA(w, r) }
func apiAccountLogout(w http.ResponseWriter, r *http.Request)   { getAccountsService().HandleAccountLogout(w, r) }
func apiAccountGroups(w http.ResponseWriter, r *http.Request)   { getAccountsService().HandleAccountGroups(w, r) }
func apiAccountKeys(w http.ResponseWriter, r *http.Request)     { getAccountsService().HandleAccountKeys(w, r) }
func apiAccountKeyCreate(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleAccountKeyCreate(w, r)
}
func apiAccountKeyUpdate(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleAccountKeyUpdate(w, r)
}
func apiAccountKeyDelete(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleAccountKeyDelete(w, r)
}
func apiAccountKeyImportLocal(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleAccountKeyImportLocal(w, r)
}
