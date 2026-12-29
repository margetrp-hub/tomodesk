package runtime

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/billing"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
)

type relayKeyUsageItem struct {
	ID                string          `json:"id"`
	Label             string          `json:"label"`
	Mask              string          `json:"mask"`
	SiteHost          string          `json:"siteHost"`
	GroupName         string          `json:"groupName,omitempty"`
	GroupPlatform     string          `json:"groupPlatform,omitempty"`
	Model             string          `json:"model,omitempty"`
	Protocol          string          `json:"protocol,omitempty"`
	NominalMultiplier float64         `json:"nominalMultiplier,omitempty"`
	IsCurrent         bool            `json:"isCurrent,omitempty"`
	Billing           billing.Summary `json:"billing"`
}

func cleanRelayHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return strings.TrimSpace(raw)
	}
	return u.Host
}

// apiUsageRelay GET /api/usage/relay
// Aggregates live relay balance, today/total cost, requests, tokens, cache hit rate,
// and subscription windows across saved API KEYs (Sub2API/OHLAO, New-API, One-API, etc.).
func apiUsageRelay(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json; charset=utf-8")

	setMu.Lock()
	keysCopy := append([]keyEntry{}, cfg.Keys...)
	curID := strings.TrimSpace(cfg.CurrentID)
	setMu.Unlock()

	if len(keysCopy) > 16 {
		keysCopy = keysCopy[:16]
	}

	items := make([]relayKeyUsageItem, len(keysCopy))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup

	for i, k := range keysCopy {
		wg.Add(1)
		go func(idx int, entry keyEntry) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			ep := endpointForKeyEntry(entry)
			summary := fetchKeyBilling(ep, entry.Key)
			items[idx] = relayKeyUsageItem{
				ID:                entry.ID,
				Label:             entry.Label,
				Mask:              textutil.MaskKey(entry.Key),
				SiteHost:          cleanRelayHost(ep),
				GroupName:         entry.GroupName,
				GroupPlatform:     entry.GroupPlatform,
				Model:             entry.Model,
				Protocol:          entry.Protocol,
				NominalMultiplier: entry.NominalMultiplier,
				IsCurrent:         entry.ID == curID,
				Billing:           summary,
			}
		}(i, k)
	}
	wg.Wait()

	var (
		totalRemainingUSD float64
		hasRemaining      bool
		totalTodayCostUSD float64
		totalCostUSD      float64
		totalTodayReqs    int64
		totalReqs         int64
		totalTodayTokens  int64
		totalTokens       int64
		cacheWeightedNum  float64
		cacheWeightedDen  float64
		cacheSimpleSum    float64
		cacheSimpleCount  int
		activeKeyCount    int
	)

	// Deduplicate shared wallet balance per siteHost so multi-key accounts sharing one wallet don't double-count
	walletCounted := map[string]bool{}
	for _, it := range items {
		b := it.Billing
		if !b.OK {
			continue
		}
		activeKeyCount++
		if b.Mode == "quota_limited" && b.RemainingUSD != nil {
			totalRemainingUSD += *b.RemainingUSD
			hasRemaining = true
		} else if b.BalanceUSD != nil {
			hostKey := strings.ToLower(it.SiteHost)
			if !walletCounted[hostKey] {
				walletCounted[hostKey] = true
				totalRemainingUSD += *b.BalanceUSD
				hasRemaining = true
			}
		} else if b.RemainingUSD != nil {
			totalRemainingUSD += *b.RemainingUSD
			hasRemaining = true
		}
		totalTodayCostUSD += b.TodayCost
		if b.TotalCost > 0 {
			totalCostUSD += b.TotalCost
		} else if b.UsedUSD != nil && *b.UsedUSD > 0 {
			totalCostUSD += *b.UsedUSD
		} else if b.QuotaUsedUSD != nil && *b.QuotaUsedUSD > 0 {
			totalCostUSD += *b.QuotaUsedUSD
		}
		totalTodayReqs += b.TodayRequests
		totalReqs += b.TotalRequests
		totalTodayTokens += b.TodayTokens
		totalTokens += b.TotalTokens
		if b.HasCacheStat {
			denom := float64(b.TodayInputTokens + b.TodayCacheReadTokens)
			if denom > 0 {
				cacheWeightedNum += float64(b.TodayCacheReadTokens) * 100.0
				cacheWeightedDen += denom
			} else {
				cacheSimpleSum += b.CacheHitRate
				cacheSimpleCount++
			}
		}
	}

	avgCacheHitRate := 0.0
	hasCacheStat := false
	if cacheWeightedDen > 0 {
		avgCacheHitRate = cacheWeightedNum / cacheWeightedDen
		hasCacheStat = true
	} else if cacheSimpleCount > 0 {
		avgCacheHitRate = cacheSimpleSum / float64(cacheSimpleCount)
		hasCacheStat = true
	}

	resp := map[string]any{
		"ok":          true,
		"fetchedAt":   time.Now().Unix(),
		"edition":     editionID,
		"brandName":   displayBrandName,
		"keys":        items,
		"activeKeys":  activeKeyCount,
		"totalKeys":   len(items),
		"summary": map[string]any{
			"hasRemaining":     hasRemaining,
			"remainingUsd":     totalRemainingUSD,
			"todayCostUsd":     totalTodayCostUSD,
			"totalCostUsd":     totalCostUSD,
			"todayRequests":    totalTodayReqs,
			"totalRequests":    totalReqs,
			"todayTokens":      totalTodayTokens,
			"totalTokens":      totalTokens,
			"hasCacheStat":     hasCacheStat,
			"cacheHitRate":     avgCacheHitRate,
			"activeKeyCount":   activeKeyCount,
			"totalKeyCount":    len(items),
		},
	}
	_ = json.NewEncoder(w).Encode(resp)
}
