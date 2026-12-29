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

func TestFetchKeyBillingNewAPITokenFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/usage" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/api/usage/token" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": true,
				"data": map[string]any{
					"name":            "主号令牌",
					"total_granted":   50000000, // $100
					"total_used":      12500000, // $25
					"total_available": 37500000, // $75
					"unlimited_quota": false,
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	sum := FetchKeyBilling(srv.URL+"/v1", "sk-newapi")
	if !sum.OK || sum.Mode != "oneapi_token" || sum.RemainingUSD == nil || *sum.RemainingUSD != 75.0 || sum.LimitUSD == nil || *sum.LimitUSD != 100.0 {
		t.Fatalf("unexpected new-api billing summary: %+v", sum)
	}
}

func TestFetchKeyBillingOpenAIDashboardFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/dashboard/billing/subscription":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hard_limit_usd": 50.0,
				"plan":           map[string]any{"title": "Pro Relay"},
			})
		case "/v1/dashboard/billing/usage":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_usage": 1250.0, // $12.50 in cents
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	sum := FetchKeyBilling(srv.URL, "sk-oneapi")
	if !sum.OK || sum.Mode != "openai_dashboard" || sum.RemainingUSD == nil || *sum.RemainingUSD != 37.5 || sum.LimitUSD == nil || *sum.LimitUSD != 50.0 {
		t.Fatalf("unexpected dashboard billing summary: %+v", sum)
	}
}
