package billing

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchKeyBillingWalletAndCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"balance": 12.5,
			"usage": map[string]any{
				"today": map[string]any{
					"input_tokens":      1000,
					"cache_read_tokens": 9000,
					"actual_cost":       0.42,
				},
			},
		})
	}))
	defer srv.Close()

	sum := FetchKeyBilling(srv.URL, "sk-test")
	if !sum.OK || sum.BalanceUSD == nil || *sum.BalanceUSD != 12.5 || !sum.HasCacheStat || sum.CacheHitRate < 89.9 {
		t.Fatalf("unexpected billing summary: %+v", sum)
	}
}
