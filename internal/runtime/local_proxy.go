package runtime

import (
	"context"
	"net/http"
	"sync"

	"github.com/margetrp-hub/tomodesk/internal/features/localproxy"
)

var (
	localProxyOnce sync.Once
	localProxySvc  *localproxy.Service
)

func getLocalProxyService() *localproxy.Service {
	localProxyOnce.Do(func() {
		localProxySvc = localproxy.NewService(runtimeHost, localproxy.Deps{
			Enabled:     func() bool { return editionLocalProxyEnabled },
			DefaultPort: func() int { return editionLocalProxyPort },
			ListAccounts: func(platform string) []localproxy.AccountCandidate {
				raw := getAccountsService().ListProxyCandidates(platform)
				out := make([]localproxy.AccountCandidate, 0, len(raw))
				for _, r := range raw {
					out = append(out, localproxy.AccountCandidate{
						ID:              r.ID,
						Platform:        r.Platform,
						Email:           r.Email,
						Label:           r.Label,
						Plan:            r.Plan,
						AccessToken:     r.AccessToken,
						AccountID:       r.AccountID,
						QuotaStatus:     r.QuotaStatus,
						MinRemainingPct: r.MinRemainingPct,
						Active:          r.Active,
					})
				}
				return out
			},
			RefreshAccount: func(ctx context.Context, accountID string) (string, error) {
				return getAccountsService().RefreshProxyAccountToken(ctx, accountID)
			},
		})
	})
	return localProxySvc
}

func apiLocalProxyStatus(w http.ResponseWriter, r *http.Request) {
	getLocalProxyService().HandleStatus(w, r)
}
func apiLocalProxyStart(w http.ResponseWriter, r *http.Request) {
	getLocalProxyService().HandleStart(w, r)
}
func apiLocalProxyStop(w http.ResponseWriter, r *http.Request) {
	getLocalProxyService().HandleStop(w, r)
}
func apiLocalProxyConfig(w http.ResponseWriter, r *http.Request) {
	getLocalProxyService().HandleConfig(w, r)
}
func apiLocalProxyRegenerateKey(w http.ResponseWriter, r *http.Request) {
	getLocalProxyService().HandleRegenerateKey(w, r)
}
