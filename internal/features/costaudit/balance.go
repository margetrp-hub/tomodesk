package costaudit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// BalanceReading represents a single high-precision billing/quota reading from an API gateway.
type BalanceReading struct {
	OK                     bool     `json:"ok"`
	Source                 string   `json:"source,omitempty"` // "sub2api_usage" | "newapi_billing" | "none"
	BalanceUSD             *float64 `json:"balanceUsd,omitempty"`
	QuotaUsedUSD           *float64 `json:"quotaUsedUsd,omitempty"`
	QuotaRemainingUSD      *float64 `json:"quotaRemainingUsd,omitempty"`
	TodayActualCostUSD     *float64 `json:"todayActualCostUsd,omitempty"`
	TodayInputTokens       int64    `json:"todayInputTokens,omitempty"`
	TodayCacheReadTokens   int64    `json:"todayCacheReadTokens,omitempty"`
	UpstreamCacheHitPct    *float64 `json:"upstreamCacheHitPct,omitempty"`
	Error                  string   `json:"error,omitempty"`
	ReadAt                 int64    `json:"readAt"`
}

// FetchGatewayBalance queries Sub2API (/v1/usage) first, then falls back to NewAPI/OneAPI
// (/v1/dashboard/billing/usage + /subscription) to get the sharpest numeric balance signal.
func FetchGatewayBalance(ctx context.Context, client *http.Client, baseURL, apiKey string) BalanceReading {
	ep := normalizeBaseURL(baseURL)
	key := strings.TrimSpace(apiKey)
	now := time.Now().Unix()
	if ep == "" || key == "" {
		return BalanceReading{Source: "none", Error: "缺少网关地址或 API Key", ReadAt: now}
	}
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}

	if r, ok := fetchSub2APIBalance(ctx, client, ep, key, now); ok {
		return r
	}
	if r, ok := fetchNewAPIBalance(ctx, client, ep, key, now); ok {
		return r
	}
	return BalanceReading{
		OK:     false,
		Source: "none",
		Error:  "该站点未开放标准余额/用量接口（/v1/usage 或 /v1/dashboard/billing），仅执行缓存命中率核验",
		ReadAt: now,
	}
}

func fetchSub2APIBalance(ctx context.Context, client *http.Client, ep, key string, now int64) (BalanceReading, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep+"/v1/usage", nil)
	if err != nil {
		return BalanceReading{}, false
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return BalanceReading{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return BalanceReading{}, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return BalanceReading{}, false
	}

	var raw struct {
		Balance *float64 `json:"balance"`
		Quota   *struct {
			Used      float64 `json:"used"`
			Limit     float64 `json:"limit"`
			Remaining float64 `json:"remaining"`
		} `json:"quota"`
		Usage *struct {
			Today *struct {
				InputTokens     int64    `json:"input_tokens"`
				CacheReadTokens int64    `json:"cache_read_tokens"`
				ActualCost      *float64 `json:"actual_cost"`
			} `json:"today"`
		} `json:"usage"`
	}
	if json.Unmarshal(body, &raw) != nil {
		return BalanceReading{}, false
	}
	if raw.Balance == nil && raw.Quota == nil && (raw.Usage == nil || raw.Usage.Today == nil) {
		return BalanceReading{}, false
	}

	out := BalanceReading{
		OK:         true,
		Source:     "sub2api_usage",
		BalanceUSD: raw.Balance,
		ReadAt:     now,
	}
	if raw.Quota != nil {
		used := raw.Quota.Used
		rem := raw.Quota.Remaining
		out.QuotaUsedUSD = &used
		out.QuotaRemainingUSD = &rem
	}
	if raw.Usage != nil && raw.Usage.Today != nil {
		t := raw.Usage.Today
		out.TodayActualCostUSD = t.ActualCost
		out.TodayInputTokens = t.InputTokens
		out.TodayCacheReadTokens = t.CacheReadTokens
		if denom := t.InputTokens + t.CacheReadTokens; denom > 0 {
			pct := round2(float64(t.CacheReadTokens) * 100.0 / float64(denom))
			out.UpstreamCacheHitPct = &pct
		}
	}
	return out, true
}

func fetchNewAPIBalance(ctx context.Context, client *http.Client, ep, key string, now int64) (BalanceReading, bool) {
	// 1. /v1/dashboard/billing/usage returns total_usage in US cents
	usageReq, err := http.NewRequestWithContext(ctx, http.MethodGet, ep+"/v1/dashboard/billing/usage", nil)
	if err != nil {
		return BalanceReading{}, false
	}
	usageReq.Header.Set("Authorization", "Bearer "+key)
	usageReq.Header.Set("Accept", "application/json")
	uResp, err := client.Do(usageReq)
	if err != nil {
		return BalanceReading{}, false
	}
	uBody, _ := io.ReadAll(io.LimitReader(uResp.Body, 256*1024))
	uResp.Body.Close()

	var usedUSD *float64
	if uResp.StatusCode == http.StatusOK {
		var uDoc struct {
			TotalUsage *float64 `json:"total_usage"`
		}
		if json.Unmarshal(uBody, &uDoc) == nil && uDoc.TotalUsage != nil {
			v := *uDoc.TotalUsage / 100.0
			usedUSD = &v
		}
	}

	// 2. /v1/dashboard/billing/subscription returns hard_limit_usd
	var remUSD *float64
	subReq, err := http.NewRequestWithContext(ctx, http.MethodGet, ep+"/v1/dashboard/billing/subscription", nil)
	if err == nil {
		subReq.Header.Set("Authorization", "Bearer "+key)
		subReq.Header.Set("Accept", "application/json")
		if sResp, serr := client.Do(subReq); serr == nil {
			sBody, _ := io.ReadAll(io.LimitReader(sResp.Body, 256*1024))
			sResp.Body.Close()
			if sResp.StatusCode == http.StatusOK {
				var sDoc struct {
					HardLimitUSD *float64 `json:"hard_limit_usd"`
				}
				if json.Unmarshal(sBody, &sDoc) == nil && sDoc.HardLimitUSD != nil && usedUSD != nil {
					rem := *sDoc.HardLimitUSD - *usedUSD
					remUSD = &rem
				}
			}
		}
	}

	if usedUSD == nil && remUSD == nil {
		return BalanceReading{}, false
	}
	return BalanceReading{
		OK:                true,
		Source:            "newapi_billing",
		QuotaUsedUSD:      usedUSD,
		QuotaRemainingUSD: remUSD,
		BalanceUSD:        remUSD,
		ReadAt:            now,
	}, true
}

// ComputeDeductionDelta extracts the highest-precision positive deduction delta between before & after readings.
// Priority: TodayActualCostUSD (6dp on Sub2API) > QuotaUsedUSD > QuotaRemainingUSD > BalanceUSD.
func ComputeDeductionDelta(before, after BalanceReading) (delta float64, signal string, ok bool) {
	if !before.OK || !after.OK {
		return 0, "", false
	}
	if before.TodayActualCostUSD != nil && after.TodayActualCostUSD != nil {
		d := *after.TodayActualCostUSD - *before.TodayActualCostUSD
		if d > 1e-8 {
			return round6(d), "today_actual_cost", true
		}
	}
	if before.QuotaUsedUSD != nil && after.QuotaUsedUSD != nil {
		d := *after.QuotaUsedUSD - *before.QuotaUsedUSD
		if d > 1e-8 {
			return round6(d), "quota_used", true
		}
	}
	if before.QuotaRemainingUSD != nil && after.QuotaRemainingUSD != nil {
		d := *before.QuotaRemainingUSD - *after.QuotaRemainingUSD
		if d > 1e-8 {
			return round6(d), "quota_remaining", true
		}
	}
	if before.BalanceUSD != nil && after.BalanceUSD != nil {
		d := *before.BalanceUSD - *after.BalanceUSD
		if d > 1e-8 {
			return round6(d), "wallet_balance", true
		}
	}
	// Both readings succeeded, check if a top-up increased balance or zero deduction was reported
	if (before.BalanceUSD != nil && after.BalanceUSD != nil && *after.BalanceUSD > *before.BalanceUSD+1e-6) ||
		(before.QuotaRemainingUSD != nil && after.QuotaRemainingUSD != nil && *after.QuotaRemainingUSD > *before.QuotaRemainingUSD+1e-6) {
		return -1, "topup_detected", true
	}
	return 0, "zero_delta", true
}

func normalizeBaseURL(raw string) string {
	u := strings.TrimSpace(raw)
	u = strings.TrimRight(u, "/")
	for _, suf := range []string{"/v1", "/ag"} {
		if strings.HasSuffix(strings.ToLower(u), suf) {
			u = strings.TrimRight(u[:len(u)-len(suf)], "/")
		}
	}
	return u
}

func formatDeltaSourceLabel(src string) string {
	switch src {
	case "today_actual_cost":
		return "Sub2API 今日实扣账本"
	case "quota_used":
		return "已用额度增量"
	case "quota_remaining":
		return "剩余额度差值"
	case "wallet_balance":
		return "钱包余额差值"
	case "topup_detected":
		return "核验期间检测到充值入账"
	case "zero_delta":
		return "上游延迟记账或零扣费"
	default:
		return fmt.Sprintf("余额源 (%s)", src)
	}
}
