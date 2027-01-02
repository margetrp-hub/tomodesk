package runtime

import (
	"context"
	"net/http"
	"time"

	"github.com/ohlao/tomodesk/internal/core/textutil"
	"github.com/ohlao/tomodesk/internal/features/accounts"
)

type (
	officialQuotaBucket       = accounts.OfficialQuotaBucket
	officialQuotaSnapshot     = accounts.OfficialQuotaSnapshot
	officialAccountRecord     = accounts.OfficialAccountRecord
	officialAccountPublicView = accounts.OfficialAccountPublicView
	officialLiveStatus        = accounts.OfficialLiveStatus
)

var (
	officialCodexUsageURL       = accounts.DefaultCodexUsageURL
	officialClaudeUsageURL      = accounts.DefaultClaudeUsageURL
	officialClaudeProfileURL    = accounts.DefaultClaudeProfileURL
	officialAGDailyCloudCodeURL = accounts.DefaultAGDailyCloudCodeURL
	officialAGProdCloudCodeURL  = accounts.DefaultAGProdCloudCodeURL
	officialGeminiCloudCodeURL  = accounts.DefaultGeminiCloudCodeURL
)

func officialAccountsVaultPath() string            { return getAccountsService().OfficialAccountsVaultPath() }
func resetOfficialAccountsMemory()                 { getAccountsService().ResetOfficialAccountsMemory() }
func sanitizeOfficialQuotaError(raw string) string { return textutil.SanitizeErrorSnippet(raw) }
func collectOfficialAccountsPublicState() ([]officialAccountPublicView, map[string]officialLiveStatus) {
	return getAccountsService().CollectOfficialAccountsPublicState()
}
func fetchAntigravityOfficialQuota(ctx context.Context, client *http.Client, rec officialAccountRecord, now time.Time) (*officialQuotaSnapshot, string) {
	return getAccountsService().FetchAntigravityOfficialQuota(ctx, client, rec, now)
}

func apiOfficialAccountsList(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsList(w, r)
}
func apiOfficialAccountsCapture(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsCapture(w, r)
}
func apiOfficialAccountsImport(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsImport(w, r)
}
func apiOfficialAccountsLogin(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsLogin(w, r)
}
func apiOfficialAccountsSwitch(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsSwitch(w, r)
}
func apiOfficialAccountsUpdate(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsUpdate(w, r)
}
func apiOfficialAccountsDelete(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsDelete(w, r)
}
func apiOfficialAccountsQuota(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsQuota(w, r)
}
func apiOfficialAccountsOAuthStart(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsOAuthStart(w, r)
}
func apiOfficialAccountsOAuthStatus(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsOAuthStatus(w, r)
}
func apiOfficialAccountsOAuthExchange(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsOAuthExchange(w, r)
}
func apiOfficialAccountsOAuthCancel(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsOAuthCancel(w, r)
}
func apiOfficialAccountsExitIP(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleOfficialAccountsExitIP(w, r)
}
func apiExternalToolsScan(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleExternalToolsScan(w, r)
}
func apiExternalToolsImport(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleExternalToolsImport(w, r)
}
func apiExternalToolsDismiss(w http.ResponseWriter, r *http.Request) {
	getAccountsService().HandleExternalToolsDismiss(w, r)
}
