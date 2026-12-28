package alerts

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/selfupdate"
)

// FetchGatewayKeyExpiry reads key expiry from the Sub2API /v1/usage payload
// (expires_at / days_until_expiry — the same fields internal/core/billing
// parses). costaudit.BalanceReading does not surface expiry, so this is a
// second, narrow read of the same endpoint; when the gateway omits both
// fields the result is Known=false and the expiry rule stays unknown.
func FetchGatewayKeyExpiry(ctx context.Context, client *http.Client, baseURL, apiKey string) KeyExpiry {
	ep := textutil.NormalizeGatewayURL(baseURL)
	key := strings.TrimSpace(apiKey)
	if ep == "" || key == "" {
		return KeyExpiry{UnknownReason: "缺少网关地址或 API Key"}
	}
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep+"/v1/usage", nil)
	if err != nil {
		return KeyExpiry{UnknownReason: "网关地址无效"}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return KeyExpiry{UnknownReason: "查询 Key 过期信息失败（网络）"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return KeyExpiry{UnknownReason: "网关未开放 /v1/usage 过期信息"}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return KeyExpiry{UnknownReason: "读取 Key 过期信息失败"}
	}
	var raw struct {
		ExpiresAt       string `json:"expires_at"`
		DaysUntilExpiry *int   `json:"days_until_expiry"`
	}
	if json.Unmarshal(body, &raw) != nil {
		return KeyExpiry{UnknownReason: "Key 过期信息解析失败"}
	}
	expiresAt := strings.TrimSpace(raw.ExpiresAt)
	if expiresAt == "" && raw.DaysUntilExpiry == nil {
		return KeyExpiry{UnknownReason: "网关未提供 Key 过期数据（无 expires_at）"}
	}
	out := KeyExpiry{Known: true, ExpiresAt: expiresAt, DaysUntilExpiry: raw.DaysUntilExpiry, Source: "sub2api_usage"}
	if out.DaysUntilExpiry == nil && expiresAt != "" {
		if t, perr := time.Parse(time.RFC3339, expiresAt); perr == nil {
			days := int(time.Until(t).Hours() / 24)
			if time.Until(t) < 0 && days == 0 {
				days = -1
			}
			out.DaysUntilExpiry = &days
		} else {
			// Expiry string present but unparseable: report it verbatim and
			// leave days unknown rather than inventing a countdown.
			out.Known = false
			out.UnknownReason = "网关返回的 expires_at 无法解析：" + expiresAt
		}
	}
	return out
}

// insightsClientIDs are the clients the insights worker can scan locally
// (CLIENT_CATALOG in context_insights.mjs). Registry ends outside this set
// have no local session data source.
var insightsClientIDs = map[string]bool{
	"antigravity": true, "claude": true, "codex": true, "opencode": true,
	"roo-code": true, "gemini": true, "qwen": true, "openclaw": true,
	"codebuddy": true, "kimi": true, "droid": true, "pi": true, "magpie": true,
}

// LocalUsageFromInsightsResult adapts one insights QueryInsights result map
// (clients[] + sessions[].daily) into per-platform local usage. Costs are the
// worker's local price-table estimates. todayKey is the local date
// "2006-01-02" matching the worker's daily buckets; sessions outside the
// queried range are absent from the result, so callers should query a range
// covering today (e.g. Range "7d" or "30d").
//
// Mainline wiring example:
//
//	LocalUsage: func(ctx context.Context) (map[string]alerts.LocalUsage, error) {
//		res, code := insightsSvc.QueryInsights(insights.QueryOpts{Client: "all", Range: "7d"})
//		if code != 200 { return nil, fmt.Errorf("insights %d", code) }
//		return alerts.LocalUsageFromInsightsResult(res, time.Now()), nil
//	}
func LocalUsageFromInsightsResult(res map[string]any, today time.Time) map[string]LocalUsage {
	out := map[string]LocalUsage{}
	todayKey := today.Format("2006-01-02")

	if clients, ok := res["clients"].([]any); ok {
		for _, item := range clients {
			c, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id, _ := c["id"].(string)
			if !insightsClientIDs[id] {
				continue // e.g. cursor: scanned by insights, not in the 19-client registry
			}
			lu := LocalUsage{Source: "insights_local_estimate"}
			lu.Detected, _ = c["detected"].(bool)
			lu.SessionCount = int64(num(c["sessionCount"]))
			lu.TotalTokens = int64(num(c["totalTokens"]))
			out[id] = lu
		}
	}

	if sessions, ok := res["sessions"].([]any); ok {
		for _, item := range sessions {
			sess, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id, _ := sess["client"].(string)
			lu, known := out[id]
			if !known {
				continue
			}
			daily, ok := sess["daily"].(map[string]any)
			if !ok {
				continue
			}
			day, ok := daily[todayKey].(map[string]any)
			if !ok {
				continue
			}
			tok := int64(num(day["tokens"]))
			cost := num(day["costUsd"])
			if lu.TodayTokens == nil {
				lu.TodayTokens = &tok
				lu.TodayCostUSD = &cost
			} else {
				*lu.TodayTokens += tok
				*lu.TodayCostUSD += cost
			}
			out[id] = lu
		}
	}
	return out
}

func num(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return 0
}

// SelfUpdateVersionChecks adapts the app's own selfupdate manifest into a
// VersionChecks source (platformId "ohlao-assistant"). The installer catalog
// has no per-client version data, so other clients' update checks need a
// future data source; they stay unknown until one is injected.
func SelfUpdateVersionChecks(mgr *selfupdate.Manager, currentVersion func() string, appName string) func(ctx context.Context) ([]VersionCheck, error) {
	return func(ctx context.Context) ([]VersionCheck, error) {
		if mgr == nil {
			return nil, nil
		}
		man, err := mgr.FetchManifest()
		if err != nil {
			return nil, err
		}
		cur := ""
		if currentVersion != nil {
			cur = currentVersion()
		}
		latest := ""
		if man != nil {
			latest = man.Version
		}
		return []VersionCheck{{
			PlatformID:     "ohlao-assistant",
			Name:           textutil.FirstNonEmpty(appName, "OHLAO 助手"),
			CurrentVersion: cur,
			LatestVersion:  latest,
			Source:         "selfupdate_manifest",
			Action:         "/settings",
		}}, nil
	}
}
