package costaudit

import (
	"math"
	"strings"
)

// OfficialUSDCNYRate is the reference FX rate used to express effective discount vs official USD list price.
const OfficialUSDCNYRate = 7.25

// ModelPrice holds official list pricing in USD per 1,000,000 tokens.
type ModelPrice struct {
	RuleName        string  `json:"ruleName"`
	InputPer1M      float64 `json:"inputPer1M"`
	OutputPer1M     float64 `json:"outputPer1M"`
	CacheWritePer1M float64 `json:"cacheWritePer1M"`
	CacheReadPer1M  float64 `json:"cacheReadPer1M"`
}

// TokenUsage captures normalized token counts across Anthropic, OpenAI Chat/Responses, and Gemini.
// InputTokens is strictly NON-cached fresh input tokens (excluding CacheCreateTokens and CacheReadTokens).
type TokenUsage struct {
	InputTokens       int64 `json:"inputTokens"`
	CacheCreateTokens int64 `json:"cacheCreateTokens"`
	CacheReadTokens   int64 `json:"cacheReadTokens"`
	OutputTokens      int64 `json:"outputTokens"`
	TotalInputTokens  int64 `json:"totalInputTokens"`
}

// CostBreakdown breaks down official list cost and theoretical cache savings.
type CostBreakdown struct {
	PriceRule             string  `json:"priceRule"`
	OfficialCostUSD       float64 `json:"officialCostUsd"`
	UncachedEquivalentUSD float64 `json:"uncachedEquivalentUsd"`
	CacheSavedUSD         float64 `json:"cacheSavedUsd"`
	CacheHitRatePct       float64 `json:"cacheHitRatePct"`
	ExpectedCacheDiscount float64 `json:"expectedCacheDiscount"` // e.g. 0.10 means 90% off cached input
}

// ResolveModelPrice maps a model ID to official provider list pricing (USD / 1M tokens).
func ResolveModelPrice(model string) ModelPrice {
	s := strings.ToLower(strings.TrimSpace(model))
	switch {
	// Anthropic Claude 4.5 / 4.6 / 4 / 3.x
	case strings.Contains(s, "opus-4-5") || strings.Contains(s, "opus-4.5") || strings.Contains(s, "opus-4-6") || strings.Contains(s, "opus-4.6"):
		return ModelPrice{RuleName: "Claude Opus 4.5/4.6", InputPer1M: 5.0, OutputPer1M: 25.0, CacheWritePer1M: 6.25, CacheReadPer1M: 0.50}
	case strings.Contains(s, "opus"):
		return ModelPrice{RuleName: "Claude Opus", InputPer1M: 15.0, OutputPer1M: 75.0, CacheWritePer1M: 18.75, CacheReadPer1M: 1.50}
	case strings.Contains(s, "sonnet"):
		return ModelPrice{RuleName: "Claude Sonnet", InputPer1M: 3.0, OutputPer1M: 15.0, CacheWritePer1M: 3.75, CacheReadPer1M: 0.30}
	case strings.Contains(s, "haiku-4") || strings.Contains(s, "haiku-3-5") || strings.Contains(s, "haiku-3.5"):
		return ModelPrice{RuleName: "Claude Haiku", InputPer1M: 0.80, OutputPer1M: 4.0, CacheWritePer1M: 1.00, CacheReadPer1M: 0.08}
	case strings.Contains(s, "haiku"):
		return ModelPrice{RuleName: "Claude Haiku (Legacy)", InputPer1M: 0.25, OutputPer1M: 1.25, CacheWritePer1M: 0.30, CacheReadPer1M: 0.03}

	// OpenAI GPT-5 / Codex / o-series / GPT-4o
	case strings.Contains(s, "gpt-5.4") || strings.Contains(s, "gpt-5.3") || strings.Contains(s, "gpt-5.2"):
		return ModelPrice{RuleName: "OpenAI GPT-5.x", InputPer1M: 2.50, OutputPer1M: 10.0, CacheWritePer1M: 2.50, CacheReadPer1M: 0.25}
	case strings.Contains(s, "gpt-5-mini") || strings.Contains(s, "gpt-4o-mini") || strings.Contains(s, "o4-mini") || strings.Contains(s, "o3-mini"):
		return ModelPrice{RuleName: "OpenAI Mini", InputPer1M: 0.25, OutputPer1M: 2.0, CacheWritePer1M: 0.25, CacheReadPer1M: 0.025}
	case strings.Contains(s, "gpt-5") || strings.Contains(s, "codex"):
		return ModelPrice{RuleName: "OpenAI GPT-5 / Codex", InputPer1M: 1.25, OutputPer1M: 10.0, CacheWritePer1M: 1.25, CacheReadPer1M: 0.125}
	case strings.Contains(s, "o3") || strings.Contains(s, "gpt-4.1") || strings.Contains(s, "gpt-4o"):
		return ModelPrice{RuleName: "OpenAI GPT-4o / 4.1 / o3", InputPer1M: 2.50, OutputPer1M: 10.0, CacheWritePer1M: 2.50, CacheReadPer1M: 0.625}

	// Google Gemini
	case strings.Contains(s, "gemini") && strings.Contains(s, "pro"):
		return ModelPrice{RuleName: "Gemini Pro", InputPer1M: 1.25, OutputPer1M: 10.0, CacheWritePer1M: 1.25, CacheReadPer1M: 0.3125}
	case strings.Contains(s, "gemini") && strings.Contains(s, "flash"):
		return ModelPrice{RuleName: "Gemini Flash", InputPer1M: 0.30, OutputPer1M: 2.50, CacheWritePer1M: 0.30, CacheReadPer1M: 0.075}

	// DeepSeek / Qwen / Kimi / GLM
	case strings.Contains(s, "deepseek-reasoner") || strings.Contains(s, "deepseek-r1"):
		return ModelPrice{RuleName: "DeepSeek Reasoner", InputPer1M: 0.55, OutputPer1M: 2.19, CacheWritePer1M: 0.55, CacheReadPer1M: 0.14}
	case strings.Contains(s, "deepseek"):
		return ModelPrice{RuleName: "DeepSeek Chat", InputPer1M: 0.28, OutputPer1M: 0.42, CacheWritePer1M: 0.28, CacheReadPer1M: 0.028}
	case strings.Contains(s, "kimi") || strings.Contains(s, "glm") || strings.Contains(s, "qwen"):
		return ModelPrice{RuleName: "CN Frontier Model", InputPer1M: 0.60, OutputPer1M: 2.40, CacheWritePer1M: 0.60, CacheReadPer1M: 0.06}

	default:
		return ModelPrice{RuleName: "Default Reference (3/15)", InputPer1M: 3.0, OutputPer1M: 15.0, CacheWritePer1M: 3.75, CacheReadPer1M: 0.30}
	}
}

// ComputeOfficialCost computes exact official list USD cost and cache hit rate metrics.
func ComputeOfficialCost(model string, u TokenUsage) CostBreakdown {
	p := ResolveModelPrice(model)
	freshIn := maxInt64(0, u.InputTokens)
	cacheCreate := maxInt64(0, u.CacheCreateTokens)
	cacheRead := maxInt64(0, u.CacheReadTokens)
	out := maxInt64(0, u.OutputTokens)
	totalIn := freshIn + cacheCreate + cacheRead

	officialUSD := (float64(freshIn)/1e6)*p.InputPer1M +
		(float64(cacheCreate)/1e6)*p.CacheWritePer1M +
		(float64(cacheRead)/1e6)*p.CacheReadPer1M +
		(float64(out)/1e6)*p.OutputPer1M

	uncachedUSD := (float64(totalIn)/1e6)*p.InputPer1M +
		(float64(out)/1e6)*p.OutputPer1M

	saved := uncachedUSD - officialUSD
	if saved < 0 {
		saved = 0
	}
	var hitPct float64
	if totalIn > 0 {
		hitPct = float64(cacheRead) * 100.0 / float64(totalIn)
	}
	var expectedDisc float64
	if p.InputPer1M > 0 {
		expectedDisc = p.CacheReadPer1M / p.InputPer1M
	}

	return CostBreakdown{
		PriceRule:             p.RuleName,
		OfficialCostUSD:       round6(officialUSD),
		UncachedEquivalentUSD: round6(uncachedUSD),
		CacheSavedUSD:         round6(saved),
		CacheHitRatePct:       round2(hitPct),
		ExpectedCacheDiscount: round4(expectedDisc),
	}
}

func round6(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1e6) / 1e6
}

func round4(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1e4) / 1e4
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
