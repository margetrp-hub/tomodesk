package billing

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
)

// Summary represents normalized balance, quota, subscription, and cache-hit metrics for a relay API key.
type Summary struct {
	OK                   bool     `json:"ok"`
	Empty                bool     `json:"empty,omitempty"`
	Mode                 string   `json:"mode,omitempty"`
	PlanName             string   `json:"planName,omitempty"`
	Status               string   `json:"status,omitempty"`
	Primary              string   `json:"primary,omitempty"`
	Detail               string   `json:"detail,omitempty"`
	CacheHitRate         float64  `json:"cacheHitRate,omitempty"`
	HasCacheStat         bool     `json:"hasCacheStat,omitempty"`
	TodayCost            float64  `json:"todayCost,omitempty"`
	TodayRequests        int64    `json:"todayRequests,omitempty"`
	TodayTokens          int64    `json:"todayTokens,omitempty"`
	TodayInputTokens     int64    `json:"todayInputTokens,omitempty"`
	TodayOutputTokens    int64    `json:"todayOutputTokens,omitempty"`
	TodayCacheReadTokens int64    `json:"todayCacheReadTokens,omitempty"`
	TotalCost            float64  `json:"totalCost,omitempty"`
	TotalRequests        int64    `json:"totalRequests,omitempty"`
	TotalTokens          int64    `json:"totalTokens,omitempty"`
	BalanceUSD           *float64 `json:"balanceUsd,omitempty"`
	QuotaUsedUSD         *float64 `json:"quotaUsedUsd,omitempty"`
	RemainingUSD         *float64 `json:"remainingUsd,omitempty"`
	LimitUSD             *float64 `json:"limitUsd,omitempty"`
	UsedUSD              *float64 `json:"usedUsd,omitempty"`
	DailyUsageUSD        *float64 `json:"dailyUsageUsd,omitempty"`
	DailyLimitUSD        *float64 `json:"dailyLimitUsd,omitempty"`
	WeeklyUsageUSD       *float64 `json:"weeklyUsageUsd,omitempty"`
	WeeklyLimitUSD       *float64 `json:"weeklyLimitUsd,omitempty"`
	MonthlyUsageUSD      *float64 `json:"monthlyUsageUsd,omitempty"`
	MonthlyLimitUSD      *float64 `json:"monthlyLimitUsd,omitempty"`
	ExpiresAt            string   `json:"expiresAt,omitempty"`
	DaysUntilExpiry      *int     `json:"daysUntilExpiry,omitempty"`
	Unlimited            bool     `json:"unlimited,omitempty"`
	Currency             string   `json:"currency,omitempty"`
	NeedsTopup           bool     `json:"needsTopup,omitempty"`
	Error                string   `json:"error,omitempty"`
}

func ptrFloat(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	cp := v
	return &cp
}

func doAuthedGET(client *http.Client, urlStr, key string) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	return resp.StatusCode, body, err
}

// FetchKeyBilling queries balance/quota across Sub2API, New-API/One-API, OpenAI Billing Dashboard,
// DeepSeek, and OpenRouter endpoints, normalizing the result for UI cards and statuslines.
func FetchKeyBilling(ep, key string) Summary {
	ep = textutil.NormalizeGatewayURL(ep)
	key = strings.TrimSpace(key)
	if ep == "" || key == "" {
		return Summary{Empty: true}
	}
	client := &http.Client{Timeout: 6 * time.Second}
	lowEP := strings.ToLower(ep)

	// Fast-path known official API balance endpoints
	if strings.Contains(lowEP, "deepseek.com") {
		if s, ok := fetchDeepSeekBilling(client, ep, key); ok {
			return s
		}
	}
	if strings.Contains(lowEP, "openrouter.ai") {
		if s, ok := fetchOpenRouterBilling(client, ep, key); ok {
			return s
		}
	}

	// 1. Sub2API / OHLAO native /v1/usage
	if s, handled := fetchSub2APIBilling(client, ep, key); handled {
		return s
	}

	// 2. New-API / One-API / Veloera token usage (/api/usage/token)
	if s, ok := fetchNewAPITokenUsage(client, ep, key); ok {
		return s
	}

	// 3. Standard One-API / OpenAI Dashboard billing (/v1/dashboard/billing/subscription + usage)
	if s, ok := fetchOpenAIDashboardBilling(client, ep, key); ok {
		return s
	}

	return Summary{Error: "该站点暂不支持通过 API Key 查询余额"}
}

func fetchSub2APIBilling(client *http.Client, ep, key string) (Summary, bool) {
	code, body, err := doAuthedGET(client, ep+"/v1/usage", key)
	if err != nil {
		return Summary{Error: "网络查询失败"}, true
	}
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return Summary{Error: "KEY 无效或已禁用"}, true
	}
	if code != http.StatusOK {
		// 404 / 405 / 501 => let fallback protocols try (New-API / One-API)
		return Summary{}, false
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
				Requests            int64   `json:"requests"`
				InputTokens         int64   `json:"input_tokens"`
				OutputTokens        int64   `json:"output_tokens"`
				CacheCreationTokens int64   `json:"cache_creation_tokens"`
				CacheReadTokens     int64   `json:"cache_read_tokens"`
				TotalTokens         int64   `json:"total_tokens"`
				Cost                float64 `json:"cost"`
				ActualCost          float64 `json:"actual_cost"`
			} `json:"today"`
			Total *struct {
				Requests            int64   `json:"requests"`
				InputTokens         int64   `json:"input_tokens"`
				OutputTokens        int64   `json:"output_tokens"`
				CacheCreationTokens int64   `json:"cache_creation_tokens"`
				CacheReadTokens     int64   `json:"cache_read_tokens"`
				TotalTokens         int64   `json:"total_tokens"`
				Cost                float64 `json:"cost"`
				ActualCost          float64 `json:"actual_cost"`
			} `json:"total"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Summary{}, false
	}
	// If response JSON has none of Sub2API's fields, fall through to New-API / One-API
	if raw.Mode == "" && raw.Balance == nil && raw.Quota == nil && raw.Subscription == nil && raw.Usage == nil && raw.PlanName == "" {
		return Summary{}, false
	}

	var cacheHitRate float64
	var hasCacheStat bool
	var todayCost float64
	var todayReqs, todayTok, todayIn, todayOut, todayCacheRead int64
	var totalCost float64
	var totalReqs, totalTok int64
	if raw.Usage != nil && raw.Usage.Today != nil {
		t := raw.Usage.Today
		todayCost = t.ActualCost
		if todayCost == 0 && t.Cost > 0 {
			todayCost = t.Cost
		}
		todayReqs = t.Requests
		todayIn = t.InputTokens
		todayOut = t.OutputTokens
		todayCacheRead = t.CacheReadTokens
		todayTok = t.TotalTokens
		if todayTok == 0 {
			todayTok = t.InputTokens + t.OutputTokens + t.CacheCreationTokens + t.CacheReadTokens
		}
		denom := t.InputTokens + t.CacheReadTokens
		if denom > 0 {
			cacheHitRate = float64(t.CacheReadTokens) * 100.0 / float64(denom)
			hasCacheStat = true
		}
	}
	if raw.Usage != nil && raw.Usage.Total != nil {
		tot := raw.Usage.Total
		totalCost = tot.ActualCost
		if totalCost == 0 && tot.Cost > 0 {
			totalCost = tot.Cost
		}
		totalReqs = tot.Requests
		totalTok = tot.TotalTokens
		if totalTok == 0 {
			totalTok = tot.InputTokens + tot.OutputTokens + tot.CacheCreationTokens + tot.CacheReadTokens
		}
		if !hasCacheStat {
			denom := tot.InputTokens + tot.CacheReadTokens
			if denom > 0 {
				cacheHitRate = float64(tot.CacheReadTokens) * 100.0 / float64(denom)
				hasCacheStat = true
			}
		}
	}
	withCache := func(s Summary) Summary {
		s.CacheHitRate = cacheHitRate
		s.HasCacheStat = hasCacheStat
		s.TodayCost = todayCost
		s.TodayRequests = todayReqs
		s.TodayTokens = todayTok
		s.TodayInputTokens = todayIn
		s.TodayOutputTokens = todayOut
		s.TodayCacheReadTokens = todayCacheRead
		s.TotalCost = totalCost
		s.TotalRequests = totalReqs
		s.TotalTokens = totalTok
		s.ExpiresAt = strings.TrimSpace(raw.ExpiresAt)
		if raw.DaysUntilExpiry != nil {
			d := *raw.DaysUntilExpiry
			s.DaysUntilExpiry = &d
		}
		s.Currency = "USD"
		if raw.Balance != nil {
			b := *raw.Balance
			s.BalanceUSD = &b
		}
		if raw.Quota != nil {
			u := raw.Quota.Used
			s.QuotaUsedUSD = &u
		}
		if raw.Subscription != nil {
			sub := raw.Subscription
			if sub.DailyLimitUSD != nil && *sub.DailyLimitUSD > 0 {
				s.DailyUsageUSD = ptrFloat(sub.DailyUsageUSD)
				s.DailyLimitUSD = ptrFloat(*sub.DailyLimitUSD)
			}
			if sub.WeeklyLimitUSD != nil && *sub.WeeklyLimitUSD > 0 {
				s.WeeklyUsageUSD = ptrFloat(sub.WeeklyUsageUSD)
				s.WeeklyLimitUSD = ptrFloat(*sub.WeeklyLimitUSD)
			}
			if sub.MonthlyLimitUSD != nil && *sub.MonthlyLimitUSD > 0 {
				s.MonthlyUsageUSD = ptrFloat(sub.MonthlyUsageUSD)
				s.MonthlyLimitUSD = ptrFloat(*sub.MonthlyLimitUSD)
			}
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
			OK:           true,
			Mode:         raw.Mode,
			PlanName:     plan,
			Status:       status,
			Primary:      fmt.Sprintf("剩余 $%.2f / $%.2f", q.Remaining, q.Limit),
			Detail:       detail,
			RemainingUSD: ptrFloat(q.Remaining),
			LimitUSD:     ptrFloat(q.Limit),
			UsedUSD:      ptrFloat(q.Used),
			NeedsTopup:   needsTopup,
		}), true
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
		var firstRem, firstLim, firstUsed *float64
		for _, p := range []period{
			{"今日", sub.DailyUsageUSD, sub.DailyLimitUSD},
			{"本周", sub.WeeklyUsageUSD, sub.WeeklyLimitUSD},
			{"本月", sub.MonthlyUsageUSD, sub.MonthlyLimitUSD},
		} {
			if p.limit != nil && *p.limit > 0 {
				parts = append(parts, fmt.Sprintf("%s $%.2f/$%.2f", p.label, p.used, *p.limit))
				if firstLim == nil {
					rem := math.Max(0, *p.limit-p.used)
					firstRem = ptrFloat(rem)
					firstLim = ptrFloat(*p.limit)
					firstUsed = ptrFloat(p.used)
				}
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
			OK:           true,
			Mode:         raw.Mode,
			PlanName:     plan,
			Status:       status,
			Primary:      primary,
			Detail:       strings.Join(detailParts, " · "),
			RemainingUSD: firstRem,
			LimitUSD:     firstLim,
			UsedUSD:      firstUsed,
			NeedsTopup:   needsTopup,
		}), true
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
			OK:           true,
			Mode:         raw.Mode,
			PlanName:     plan,
			Status:       status,
			Primary:      fmt.Sprintf("余额 $%.2f", *raw.Balance),
			RemainingUSD: ptrFloat(*raw.Balance),
			NeedsTopup:   needsTopup,
		}), true
	}

	return withCache(Summary{
		OK:       true,
		Mode:     raw.Mode,
		PlanName: strings.TrimSpace(raw.PlanName),
		Status:   "active",
		Primary:  "可用",
	}), true
}

func fetchNewAPITokenUsage(client *http.Client, ep, key string) (Summary, bool) {
	code, body, err := doAuthedGET(client, ep+"/api/usage/token", key)
	if err != nil || code != http.StatusOK {
		return Summary{}, false
	}
	var resp struct {
		Code bool `json:"code"`
		Data *struct {
			Name           string  `json:"name"`
			TotalGranted   float64 `json:"total_granted"`
			TotalUsed      float64 `json:"total_used"`
			TotalAvailable float64 `json:"total_available"`
			UnlimitedQuota bool    `json:"unlimited_quota"`
			ExpiresAt      int64   `json:"expires_at"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &resp) != nil || !resp.Code || resp.Data == nil {
		return Summary{}, false
	}
	d := resp.Data
	const quotaPerUSD = 500000.0
	usedUSD := d.TotalUsed / quotaPerUSD
	if d.UnlimitedQuota {
		return Summary{
			OK:           true,
			Mode:         "oneapi_token",
			PlanName:     textutil.FirstNonEmpty(d.Name, "无限额度"),
			Status:       "active",
			Primary:      "无限额度",
			Detail:       fmt.Sprintf("已用 $%.2f", usedUSD),
			UsedUSD:      ptrFloat(usedUSD),
			QuotaUsedUSD: ptrFloat(usedUSD),
			Unlimited:    true,
			Currency:     "USD",
		}, true
	}
	limitUSD := d.TotalGranted / quotaPerUSD
	remUSD := d.TotalAvailable / quotaPerUSD
	if limitUSD <= 0 && remUSD > 0 {
		limitUSD = remUSD + usedUSD
	}
	status := "active"
	needsTopup := false
	if remUSD <= 0 {
		status = "exhausted"
		needsTopup = true
	} else if limitUSD > 0 && remUSD < limitUSD*0.1 {
		status = "low"
	}
	var detailParts []string
	if usedUSD > 0 {
		detailParts = append(detailParts, fmt.Sprintf("已用 $%.2f", usedUSD))
	}
	if d.ExpiresAt > 0 {
		exp := time.Unix(d.ExpiresAt, 0)
		days := int(math.Ceil(time.Until(exp).Hours() / 24))
		if days < 0 {
			detailParts = append(detailParts, "已过期")
			needsTopup = true
		} else if days == 0 {
			detailParts = append(detailParts, "今日到期")
		} else if days <= 3650 {
			detailParts = append(detailParts, fmt.Sprintf("剩余 %d 天", days))
		}
	}
	primary := fmt.Sprintf("余额 $%.2f", remUSD)
	if limitUSD > 0 {
		primary = fmt.Sprintf("剩余 $%.2f / $%.2f", remUSD, limitUSD)
	}
	return Summary{
		OK:           true,
		Mode:         "oneapi_token",
		PlanName:     textutil.FirstNonEmpty(d.Name, "令牌额度"),
		Status:       status,
		Primary:      primary,
		Detail:       strings.Join(detailParts, " · "),
		BalanceUSD:   ptrFloat(remUSD),
		RemainingUSD: ptrFloat(remUSD),
		LimitUSD:     ptrFloat(limitUSD),
		UsedUSD:      ptrFloat(usedUSD),
		QuotaUsedUSD: ptrFloat(usedUSD),
		Currency:     "USD",
		NeedsTopup:   needsTopup,
	}, true
}

func fetchOpenAIDashboardBilling(client *http.Client, ep, key string) (Summary, bool) {
	code, body, err := doAuthedGET(client, ep+"/v1/dashboard/billing/subscription", key)
	if err != nil {
		return Summary{}, false
	}
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return Summary{Error: "KEY 无效或已禁用"}, true
	}
	if code != http.StatusOK {
		return Summary{}, false
	}
	var sub struct {
		HardLimitUSD       float64 `json:"hard_limit_usd"`
		SystemHardLimitUSD float64 `json:"system_hard_limit_usd"`
		AccessUntil        int64   `json:"access_until"`
		Plan               struct {
			Title string `json:"title"`
		} `json:"plan"`
	}
	if json.Unmarshal(body, &sub) != nil {
		return Summary{}, false
	}
	limitUSD := sub.HardLimitUSD
	if limitUSD <= 0 {
		limitUSD = sub.SystemHardLimitUSD
	}
	if limitUSD <= 0 {
		return Summary{}, false
	}

	// Fetch total usage over the last 95 days (standard One-API / OpenAI window)
	now := time.Now()
	start := now.AddDate(0, 0, -95).Format("2006-01-02")
	end := now.AddDate(0, 0, 1).Format("2006-01-02")
	usedUSD := 0.0
	hasUsage := false
	if uCode, uBody, uErr := doAuthedGET(client, fmt.Sprintf("%s/v1/dashboard/billing/usage?start_date=%s&end_date=%s", ep, start, end), key); uErr == nil && uCode == http.StatusOK {
		var u struct {
			TotalUsage *float64 `json:"total_usage"`
		}
		if json.Unmarshal(uBody, &u) == nil && u.TotalUsage != nil {
			usedUSD = *u.TotalUsage / 100.0
			hasUsage = true
		}
	}

	if limitUSD >= 100000000 {
		detail := ""
		if hasUsage {
			detail = fmt.Sprintf("已用 $%.2f", usedUSD)
		}
		return Summary{
			OK:           true,
			Mode:         "openai_dashboard",
			PlanName:     textutil.FirstNonEmpty(sub.Plan.Title, "无限额度"),
			Status:       "active",
			Primary:      "无限额度",
			Detail:       detail,
			UsedUSD:      ptrFloat(usedUSD),
			QuotaUsedUSD: ptrFloat(usedUSD),
			Unlimited:    true,
			Currency:     "USD",
		}, true
	}

	remUSD := math.Max(0, limitUSD-usedUSD)
	status := "active"
	needsTopup := false
	if remUSD <= 0 {
		status = "exhausted"
		needsTopup = true
	} else if remUSD < limitUSD*0.1 {
		status = "low"
	}
	detail := ""
	if hasUsage {
		detail = fmt.Sprintf("已用 $%.2f", usedUSD)
	}
	return Summary{
		OK:           true,
		Mode:         "openai_dashboard",
		PlanName:     textutil.FirstNonEmpty(sub.Plan.Title, "额度余额"),
		Status:       status,
		Primary:      fmt.Sprintf("剩余 $%.2f / $%.2f", remUSD, limitUSD),
		Detail:       detail,
		BalanceUSD:   ptrFloat(remUSD),
		RemainingUSD: ptrFloat(remUSD),
		LimitUSD:     ptrFloat(limitUSD),
		UsedUSD:      ptrFloat(usedUSD),
		QuotaUsedUSD: ptrFloat(usedUSD),
		Currency:     "USD",
		NeedsTopup:   needsTopup,
	}, true
}

func fetchDeepSeekBilling(client *http.Client, ep, key string) (Summary, bool) {
	code, body, err := doAuthedGET(client, ep+"/user/balance", key)
	if err != nil || code != http.StatusOK {
		return Summary{}, false
	}
	var resp struct {
		IsAvailable  bool `json:"is_available"`
		BalanceInfos []struct {
			Currency     string `json:"currency"`
			TotalBalance string `json:"total_balance"`
		} `json:"balance_infos"`
	}
	if json.Unmarshal(body, &resp) != nil || len(resp.BalanceInfos) == 0 {
		return Summary{}, false
	}
	b := resp.BalanceInfos[0]
	val, _ := strconv.ParseFloat(strings.TrimSpace(b.TotalBalance), 64)
	sym := "$"
	if strings.EqualFold(b.Currency, "CNY") {
		sym = "¥"
	}
	return Summary{
		OK:           true,
		Mode:         "deepseek",
		PlanName:     "DeepSeek 余额",
		Status:       map[bool]string{true: "active", false: "exhausted"}[resp.IsAvailable && val > 0],
		Primary:      fmt.Sprintf("余额 %s%.2f", sym, val),
		BalanceUSD:   ptrFloat(val),
		RemainingUSD: ptrFloat(val),
		Currency:     textutil.FirstNonEmpty(b.Currency, "CNY"),
		NeedsTopup:   !resp.IsAvailable || val <= 0,
	}, true
}

func fetchOpenRouterBilling(client *http.Client, ep, key string) (Summary, bool) {
	code, body, err := doAuthedGET(client, ep+"/v1/auth/key", key)
	if err != nil || code != http.StatusOK {
		return Summary{}, false
	}
	var resp struct {
		Data *struct {
			Label          string   `json:"label"`
			Usage          float64  `json:"usage"`
			Limit          *float64 `json:"limit"`
			LimitRemaining *float64 `json:"limit_remaining"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &resp) != nil || resp.Data == nil {
		return Summary{}, false
	}
	d := resp.Data
	if d.Limit == nil || *d.Limit <= 0 {
		return Summary{
			OK:           true,
			Mode:         "openrouter",
			PlanName:     textutil.FirstNonEmpty(d.Label, "OpenRouter"),
			Status:       "active",
			Primary:      fmt.Sprintf("已用 $%.2f（无限额）", d.Usage),
			UsedUSD:      ptrFloat(d.Usage),
			QuotaUsedUSD: ptrFloat(d.Usage),
			Unlimited:    true,
			Currency:     "USD",
		}, true
	}
	rem := math.Max(0, *d.Limit-d.Usage)
	if d.LimitRemaining != nil {
		rem = math.Max(0, *d.LimitRemaining)
	}
	return Summary{
		OK:           true,
		Mode:         "openrouter",
		PlanName:     textutil.FirstNonEmpty(d.Label, "OpenRouter"),
		Status:       map[bool]string{true: "exhausted", false: "active"}[rem <= 0],
		Primary:      fmt.Sprintf("剩余 $%.2f / $%.2f", rem, *d.Limit),
		Detail:       fmt.Sprintf("已用 $%.2f", d.Usage),
		BalanceUSD:   ptrFloat(rem),
		RemainingUSD: ptrFloat(rem),
		LimitUSD:     ptrFloat(*d.Limit),
		UsedUSD:      ptrFloat(d.Usage),
		QuotaUsedUSD: ptrFloat(d.Usage),
		Currency:     "USD",
		NeedsTopup:   rem <= 0,
	}, true
}
