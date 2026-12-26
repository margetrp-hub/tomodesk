package billing

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
)

// Summary represents normalized balance, quota, subscription, and cache-hit metrics for a relay API key.
type Summary struct {
	OK           bool     `json:"ok"`
	Empty        bool     `json:"empty,omitempty"`
	Mode         string   `json:"mode,omitempty"`
	PlanName     string   `json:"planName,omitempty"`
	Status       string   `json:"status,omitempty"`
	Primary      string   `json:"primary,omitempty"`
	Detail       string   `json:"detail,omitempty"`
	CacheHitRate float64  `json:"cacheHitRate,omitempty"`
	HasCacheStat bool     `json:"hasCacheStat,omitempty"`
	TodayCost    float64  `json:"todayCost,omitempty"`
	BalanceUSD   *float64 `json:"balanceUsd,omitempty"`
	QuotaUsedUSD *float64 `json:"quotaUsedUsd,omitempty"`
	NeedsTopup   bool     `json:"needsTopup,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// FetchKeyBilling queries /v1/usage on a Sub2API-compatible gateway and normalizes the response.
func FetchKeyBilling(ep, key string) Summary {
	ep = textutil.NormalizeGatewayURL(ep)
	key = strings.TrimSpace(key)
	if ep == "" || key == "" {
		return Summary{Empty: true}
	}
	req, err := http.NewRequest("GET", ep+"/v1/usage", nil)
	if err != nil {
		return Summary{Error: "请求地址无效"}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return Summary{Error: "网络查询失败"}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return Summary{Error: "读取响应失败"}
	}
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return Summary{Error: "KEY 无效或已禁用"}
	}
	if resp.StatusCode != 200 {
		return Summary{Error: fmt.Sprintf("查询失败 (HTTP %d)", resp.StatusCode)}
	}

	var raw struct {
		Mode            string   `json:"mode"`
		Status          string   `json:"status"`
		IsValid         *bool    `json:"isValid"`
		PlanName        string   `json:"planName"`
		Balance         *float64 `json:"balance"`
		ExpiresAt       string   `json:"expires_at"`
		DaysUntilExpiry *int     `json:"days_until_expiry"`
		Quota           *struct {
			Used      float64 `json:"used"`
			Limit     float64 `json:"limit"`
			Remaining float64 `json:"remaining"`
		} `json:"quota"`
		Subscription *struct {
			DailyUsageUSD   float64  `json:"daily_usage_usd"`
			DailyLimitUSD   *float64 `json:"daily_limit_usd"`
			WeeklyUsageUSD  float64  `json:"weekly_usage_usd"`
			WeeklyLimitUSD  *float64 `json:"weekly_limit_usd"`
			MonthlyUsageUSD float64  `json:"monthly_usage_usd"`
			MonthlyLimitUSD *float64 `json:"monthly_limit_usd"`
		} `json:"subscription"`
		Usage *struct {
			Today *struct {
				InputTokens     int64   `json:"input_tokens"`
				CacheReadTokens int64   `json:"cache_read_tokens"`
				ActualCost      float64 `json:"actual_cost"`
			} `json:"today"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Summary{Error: "响应解析失败"}
	}

	var cacheHitRate float64
	var hasCacheStat bool
	var todayCost float64
	if raw.Usage != nil && raw.Usage.Today != nil {
		todayCost = raw.Usage.Today.ActualCost
		denom := raw.Usage.Today.InputTokens + raw.Usage.Today.CacheReadTokens
		if denom > 0 {
			cacheHitRate = float64(raw.Usage.Today.CacheReadTokens) * 100.0 / float64(denom)
			hasCacheStat = true
		}
	}
	withCache := func(s Summary) Summary {
		s.CacheHitRate = cacheHitRate
		s.HasCacheStat = hasCacheStat
		s.TodayCost = todayCost
		if raw.Balance != nil {
			b := *raw.Balance
			s.BalanceUSD = &b
		}
		if raw.Quota != nil {
			u := raw.Quota.Used
			s.QuotaUsedUSD = &u
		}
		return s
	}

	if raw.Mode == "quota_limited" && raw.Quota != nil {
		plan := strings.TrimSpace(raw.PlanName)
		if plan == "" {
			plan = "额度卡"
		}
		q := raw.Quota
		status := "active"
		needsTopup := false
		if q.Remaining <= 0 || raw.Status == "quota_exhausted" || raw.Status == "expired" || (raw.IsValid != nil && !*raw.IsValid) {
			status = "exhausted"
			needsTopup = true
		} else if q.Limit > 0 && q.Remaining < q.Limit*0.1 {
			status = "low"
		}
		detail := ""
		if raw.DaysUntilExpiry != nil {
			if *raw.DaysUntilExpiry > 0 {
				detail = fmt.Sprintf("剩余 %d 天", *raw.DaysUntilExpiry)
			} else if *raw.DaysUntilExpiry == 0 {
				detail = "今日到期"
			} else {
				detail = "已过期"
			}
		}
		return withCache(Summary{
			OK:         true,
			Mode:       raw.Mode,
			PlanName:   plan,
			Status:     status,
			Primary:    fmt.Sprintf("剩余 $%.2f / $%.2f", q.Remaining, q.Limit),
			Detail:     detail,
			NeedsTopup: needsTopup,
		})
	}

	if raw.Subscription != nil {
		plan := strings.TrimSpace(raw.PlanName)
		if plan == "" {
			plan = "订阅套餐"
		}
		sub := raw.Subscription
		type period struct {
			label string
			used  float64
			limit *float64
		}
		var parts []string
		periodFull, periodNear := false, false
		for _, p := range []period{
			{"今日", sub.DailyUsageUSD, sub.DailyLimitUSD},
			{"本周", sub.WeeklyUsageUSD, sub.WeeklyLimitUSD},
			{"本月", sub.MonthlyUsageUSD, sub.MonthlyLimitUSD},
		} {
			if p.limit != nil && *p.limit > 0 {
				parts = append(parts, fmt.Sprintf("%s $%.2f/$%.2f", p.label, p.used, *p.limit))
				if p.used >= *p.limit {
					periodFull = true
				} else if p.used >= (*p.limit)*0.9 {
					periodNear = true
				}
			}
		}
		primary := ""
		var detailParts []string
		if len(parts) > 0 {
			primary = parts[0]
			detailParts = append(detailParts, parts[1:]...)
		}
		if raw.Balance != nil {
			balStr := fmt.Sprintf("钱包 $%.2f", *raw.Balance)
			if primary == "" {
				primary = balStr
			} else {
				detailParts = append(detailParts, balStr)
			}
		}
		if primary == "" {
			primary = "套餐有效"
		}
		status := "active"
		needsTopup := false
		if periodFull && (raw.Balance == nil || *raw.Balance <= 0) {
			status = "exhausted"
			needsTopup = true
		} else if periodNear {
			status = "low"
		}
		return withCache(Summary{
			OK:         true,
			Mode:       raw.Mode,
			PlanName:   plan,
			Status:     status,
			Primary:    primary,
			Detail:     strings.Join(detailParts, " · "),
			NeedsTopup: needsTopup,
		})
	}

	if raw.Balance != nil {
		plan := strings.TrimSpace(raw.PlanName)
		if plan == "" {
			plan = "钱包余额"
		}
		status := "active"
		needsTopup := false
		if *raw.Balance <= 0 {
			status = "exhausted"
			needsTopup = true
		} else if *raw.Balance < 1.0 {
			status = "low"
		}
		return withCache(Summary{
			OK:         true,
			Mode:       raw.Mode,
			PlanName:   plan,
			Status:     status,
			Primary:    fmt.Sprintf("$%.2f", *raw.Balance),
			NeedsTopup: needsTopup,
		})
	}

	return withCache(Summary{
		OK:       true,
		Mode:     raw.Mode,
		PlanName: strings.TrimSpace(raw.PlanName),
		Status:   "active",
		Primary:  "可用",
	})
}
