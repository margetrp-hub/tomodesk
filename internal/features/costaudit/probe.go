package costaudit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

// ProbeRequest specifies inputs for a single API key real-deduction & cache-hit audit.
type ProbeRequest struct {
	KeyID             string  `json:"keyId"`
	KeyLabel          string  `json:"keyLabel"`
	KeyMask           string  `json:"keyMask"`
	BaseURL           string  `json:"baseUrl"`
	APIKey            string  `json:"-"`
	Model             string  `json:"model"`
	Protocol          string  `json:"protocol"` // "anthropic" | "openai" | "responses" | "" (auto)
	NominalMultiplier  float64 `json:"nominalMultiplier"`
	QuotaCNYRate       float64 `json:"quotaCnyRate"` // CNY paid per $1 gateway quota (0 = not set)
	TestCache          bool    `json:"testCache"`    // Run 2-turn prompt cache hit & discount verification
	TestIQ             bool    `json:"testIq"`       // Run simultaneous dual-question IQ test (ciallo->ω & 叮咚鸡->大狗)
	TestFakeFirstToken bool    `json:"testFakeFirstToken"` // Run real SSE stream fake-first-token (假首字) detection
	SkipCostProbe      bool    `json:"skipCostProbe"`      // Optional: only run IQ / fake-first-token without cost turns
}

// TurnResult captures real token usage, official list cost, and measured deduction for one probe turn.
type TurnResult struct {
	Turn             int           `json:"turn"`
	Role             string        `json:"role"` // "cold" | "cache_hit"
	LatencyMs        int64         `json:"latencyMs"`
	ModelReturned    string        `json:"modelReturned,omitempty"`
	Usage            TokenUsage    `json:"usage"`
	Cost             CostBreakdown `json:"cost"`
	DeductedQuota    *float64      `json:"deductedQuota,omitempty"`
	DeductSignal     string        `json:"deductSignal,omitempty"`
	RealMultiplier   *float64      `json:"realMultiplier,omitempty"`
	UncachedMult     *float64      `json:"uncachedMultiplier,omitempty"`
	Error            string        `json:"error,omitempty"`
}

// AuditReport is the full real-deduction + prompt-cache verification report for an API key.
type AuditReport struct {
	OK                    bool           `json:"ok"`
	ID                    string         `json:"id"`
	KeyID                 string         `json:"keyId"`
	KeyLabel              string         `json:"keyLabel,omitempty"`
	KeyMask               string         `json:"keyMask,omitempty"`
	SiteHost              string         `json:"siteHost,omitempty"`
	Protocol              string         `json:"protocol"`
	Model                 string         `json:"model"`
	PriceRule             string         `json:"priceRule"`
	AuditedAt             int64          `json:"auditedAt"`
	NominalMultiplier     float64        `json:"nominalMultiplier"`
	QuotaCNYRate          float64        `json:"quotaCnyRate,omitempty"`
	BalanceSource         string         `json:"balanceSource"`
	DeductSignalLabel     string         `json:"deductSignalLabel,omitempty"`
	Turns                 []TurnResult   `json:"turns"`

	// Aggregated Real-Cost Verdict (aligned with ohlao-ops)
	TotalOfficialCostUSD  float64        `json:"totalOfficialCostUsd"`
	TotalDeductedQuota    *float64       `json:"totalDeductedQuota,omitempty"`
	RealMultiplier        *float64       `json:"realMultiplier,omitempty"`
	RatioDriftPct         *float64       `json:"ratioDriftPct,omitempty"`
	CNYPerOfficialUSD     *float64       `json:"cnyPerOfficialUsd,omitempty"`
	OfficialDiscountFold  *float64       `json:"officialDiscountFold,omitempty"` // e.g. 2.1 means 2.1折
	BillingKind           string         `json:"billingKind"`                    // "token" | "per_unit" | "unverified"

	// Prompt Cache Audit Verdict (Sub2API / relay cache trap detector)
	CacheTested           bool           `json:"cacheTested"`
	CacheHitRatePct       float64        `json:"cacheHitRatePct"`
	CacheStatus           string         `json:"cacheStatus"` // "discounted" | "hit_overbilled" | "no_hit" | "untested" | "hit_unverified"
	CacheSummary          string         `json:"cacheSummary"`
	Turn2DeductionDropPct *float64       `json:"turn2DeductionDropPct,omitempty"`
	UpstreamTodayCachePct *float64       `json:"upstreamTodayCachePct,omitempty"`

	// Model IQ & SSE Fake-First-Token Verdicts
	IQ                    *IQAuditResult        `json:"iq,omitempty"`
	Stream                *FakeFirstTokenResult `json:"stream,omitempty"`

	// Overall Health & Anti-False-Positive Guards
	HealthStatus          string         `json:"healthStatus"` // "healthy" | "fluctuating" | "abnormal" | "unverified"
	VerdictTitle          string         `json:"verdictTitle"`
	Warnings              []string       `json:"warnings,omitempty"`
	Error                 string         `json:"error,omitempty"`
}

// ProbeOptions allows deterministic clock/sleep injection in unit tests.
type ProbeOptions struct {
	Client          *http.Client
	SettleDelays    []time.Duration
	BetweenTurnWait time.Duration
	SessionSeed     string
}

func defaultProbeOptions(opts *ProbeOptions) ProbeOptions {
	out := ProbeOptions{
		Client:          &http.Client{Timeout: 45 * time.Second},
		SettleDelays:    []time.Duration{700 * time.Millisecond, 1500 * time.Millisecond, 2600 * time.Millisecond},
		BetweenTurnWait: 1200 * time.Millisecond,
		SessionSeed:     fmt.Sprintf("td-audit-%d", time.Now().UnixNano()),
	}
	if opts != nil {
		if opts.Client != nil {
			out.Client = opts.Client
		}
		if opts.SettleDelays != nil {
			out.SettleDelays = opts.SettleDelays
		}
		if opts.BetweenTurnWait > 0 {
			out.BetweenTurnWait = opts.BetweenTurnWait
		}
		if strings.TrimSpace(opts.SessionSeed) != "" {
			out.SessionSeed = opts.SessionSeed
		}
	}
	return out
}

// DetectProtocol picks "anthropic" | "responses" | "openai" based on hint & model name.
func DetectProtocol(hint, model string) string {
	h := strings.ToLower(strings.TrimSpace(hint))
	m := strings.ToLower(strings.TrimSpace(model))
	switch h {
	case "anthropic", "claude":
		return "anthropic"
	case "responses":
		return "responses"
	case "openai":
		return "openai"
	}
	if strings.Contains(m, "claude") || strings.Contains(m, "sonnet") || strings.Contains(m, "opus") || strings.Contains(m, "haiku") {
		return "anthropic"
	}
	if strings.Contains(m, "codex") {
		return "responses"
	}
	return "openai"
}

// buildCacheableSystemBlock builds a deterministic ~1,600-token system prompt (>1024 token threshold
// required by both Anthropic and OpenAI automatic prompt caching) unique per audit run so Turn 1
// starts cold and Turn 2 reliably tests real prompt cache hits.
func buildCacheableSystemBlock(seed string) string {
	var sb strings.Builder
	sb.WriteString("TomoDesk Cost & Prompt Cache Audit Reference Specification (Session ")
	sb.WriteString(seed)
	sb.WriteString(").\n")
	sb.WriteString("Answer every user verification prompt concisely in at most 8 words.\n\n")
	for i := 1; i <= 42; i++ {
		fmt.Fprintf(&sb,
			"Section %02d [seed=%s]: Deterministic engineering audit anchor paragraph for verifying real upstream prompt cache retention, token billing fidelity, and cache read discount integrity across repeated turns without leaking personal data.\n",
			i, seed,
		)
	}
	return sb.String()
}

// RunAudit executes a 1-turn (basic) or 2-turn (with Prompt Cache hit & discount check)
// real-deduction verification against the target API key.
func RunAudit(ctx context.Context, req ProbeRequest, opts *ProbeOptions) AuditReport {
	cfg := defaultProbeOptions(opts)
	ep := normalizeBaseURL(req.BaseURL)
	proto := DetectProtocol(req.Protocol, req.Model)
	model := strings.TrimSpace(req.Model)
	if model == "" {
		if proto == "anthropic" {
			model = "claude-sonnet-4-5"
		} else {
			model = "gpt-4o-mini"
		}
	}
	nominal := req.NominalMultiplier
	if nominal <= 0 {
		nominal = 1.0
	}

	now := time.Now()
	report := AuditReport{
		ID:                fmt.Sprintf("audit-%d", now.UnixNano()),
		KeyID:             req.KeyID,
		KeyLabel:          req.KeyLabel,
		KeyMask:           req.KeyMask,
		SiteHost:          hostOnly(ep),
		Protocol:          proto,
		Model:             model,
		PriceRule:         ResolveModelPrice(model).RuleName,
		AuditedAt:         now.Unix(),
		NominalMultiplier: round4(nominal),
		QuotaCNYRate:      round4(req.QuotaCNYRate),
		BillingKind:       "unverified",
		CacheTested:       req.TestCache,
		CacheStatus:       "untested",
		HealthStatus:      "unverified",
	}

	if ep == "" || strings.TrimSpace(req.APIKey) == "" {
		report.Error = "缺少网关地址或 API Key"
		return report
	}

	sysPrompt := buildCacheableSystemBlock(cfg.SessionSeed)
	totalTurns := 1
	if req.TestCache {
		totalTurns = 2
	}

	if !req.SkipCostProbe {
		before0 := FetchGatewayBalance(ctx, cfg.Client, ep, req.APIKey)
		report.BalanceSource = before0.Source
		if before0.UpstreamCacheHitPct != nil {
			report.UpstreamTodayCachePct = before0.UpstreamCacheHitPct
		}
		if !before0.OK && before0.Error != "" {
			report.Warnings = append(report.Warnings, before0.Error)
		}

		curBalance := before0
		var totalOfficial float64
		var totalDeduct float64
		var anyDeduct bool
		var lastSignal string

		for turn := 1; turn <= totalTurns; turn++ {
			if turn == 2 && cfg.BetweenTurnWait > 0 {
				select {
				case <-ctx.Done():
					report.Error = "核验已取消"
					return report
				case <-time.After(cfg.BetweenTurnWait):
				}
			}

			role := "cold"
			userMsg := "Confirm audit turn 1 with: OK-1."
			if turn == 2 {
				role = "cache_hit"
				userMsg = "Confirm audit turn 2 with: OK-2."
			}

			t0 := time.Now()
			usage, returnedModel, err := sendProbeCall(ctx, cfg.Client, ep, req.APIKey, proto, model, sysPrompt, userMsg)
			latMs := time.Since(t0).Milliseconds()
			tr := TurnResult{
				Turn:          turn,
				Role:          role,
				LatencyMs:     latMs,
				ModelReturned: returnedModel,
				Usage:         usage,
			}
			if err != nil {
				tr.Error = err.Error()
				report.Turns = append(report.Turns, tr)
				if turn == 1 {
					report.Error = err.Error()
					return report
				}
				report.Warnings = append(report.Warnings, fmt.Sprintf("第 2 轮缓存探测请求失败: %s", err.Error()))
				break
			}

			effectiveModel := model
			if strings.TrimSpace(returnedModel) != "" {
				effectiveModel = returnedModel
			}
			tr.Cost = ComputeOfficialCost(effectiveModel, usage)
			report.PriceRule = tr.Cost.PriceRule
			totalOfficial += tr.Cost.OfficialCostUSD

			// Poll post-turn balance to absorb async gateway settlement lag
			if curBalance.OK {
				after, delta, sig, ok := waitForDeduction(ctx, cfg.Client, ep, req.APIKey, curBalance, cfg.SettleDelays)
				if after.OK {
					if after.UpstreamCacheHitPct != nil {
						report.UpstreamTodayCachePct = after.UpstreamCacheHitPct
					}
					curBalance = after
				}
				if ok {
					tr.DeductSignal = sig
					lastSignal = sig
					if delta > 0 {
						d := delta
						tr.DeductedQuota = &d
						totalDeduct += d
						anyDeduct = true
						if tr.Cost.OfficialCostUSD > 1e-7 {
							rm := round4(d / tr.Cost.OfficialCostUSD)
							tr.RealMultiplier = &rm
						}
						if tr.Cost.UncachedEquivalentUSD > 1e-7 {
							um := round4(d / tr.Cost.UncachedEquivalentUSD)
							tr.UncachedMult = &um
						}
					} else if sig == "topup_detected" {
						report.Warnings = append(report.Warnings, "核验期间余额上涨（疑似有充值入账），本次实扣结果不可用，请重试")
					}
				}
			}

			report.Turns = append(report.Turns, tr)
		}

		report.OK = true
		report.TotalOfficialCostUSD = round6(totalOfficial)
		if lastSignal != "" {
			report.DeductSignalLabel = formatDeltaSourceLabel(lastSignal)
		}

		// Evaluate Prompt Cache Verdict (Turn 2)
		evaluateCacheAudit(&report)

		// Evaluate Real Cost Multiplier & Drift Verdict
		if anyDeduct && totalOfficial > 1e-7 {
			td := round6(totalDeduct)
			report.TotalDeductedQuota = &td
			realMult := round4(totalDeduct / totalOfficial)
			report.RealMultiplier = &realMult
			drift := round2(((realMult - nominal) / nominal) * 100.0)
			report.RatioDriftPct = &drift
			report.BillingKind = "token"

			// Guard 1: Check for per-unit flat billing across 2 turns
			if len(report.Turns) == 2 && report.Turns[0].DeductedQuota != nil && report.Turns[1].DeductedQuota != nil {
				d1 := *report.Turns[0].DeductedQuota
				d2 := *report.Turns[1].DeductedQuota
				o1 := report.Turns[0].Cost.OfficialCostUSD
				o2 := report.Turns[1].Cost.OfficialCostUSD
				if d1 > 0 && d2 > 0 && o1 > 0 && o2 > 0 {
					deductDiff := math.Abs(d1-d2) / math.Max(d1, d2)
					officialDiff := math.Abs(o1-o2) / math.Max(o1, o2)
					if deductDiff < 0.02 && officialDiff > 0.35 {
						report.BillingKind = "per_unit"
						report.Warnings = append(report.Warnings, fmt.Sprintf("两轮 Token 官方成本相差 %.0f%% 但实扣几乎相同（$%.4f vs $%.4f），疑似「按次计费」分组", officialDiff*100, d1, d2))
					}
				}
			}

			// Guard 2: Balance rounding / quantization protection (e.g. $0.01 step on tiny official cost)
			if lastSignal == "wallet_balance" && totalOfficial < 0.005 && math.Abs(totalDeduct-math.Round(totalDeduct*100)/100) < 1e-6 {
				report.Warnings = append(report.Warnings, "钱包余额仅精确到 $0.01，而本次官方基准成本不足 $0.005，倍率可能存在四舍五入放大，建议结合累计对账判断")
			}

			// Guard 3: Concurrency contamination protection
			if realMult > nominal*5.0 && totalDeduct > 0.05 {
				report.Warnings = append(report.Warnings, "测得倍率异常偏高（>5×标称），若该 KEY 同时在其他窗口跑对话会被并入本次差值，建议空闲时复测")
			}

			if req.QuotaCNYRate > 0 {
				cnyPerUSD := round4(realMult * req.QuotaCNYRate)
				report.CNYPerOfficialUSD = &cnyPerUSD
				fold := round2((cnyPerUSD / OfficialUSDCNYRate) * 10.0)
				report.OfficialDiscountFold = &fold
			}

			switch {
			case report.BillingKind == "per_unit":
				report.HealthStatus = "fluctuating"
				report.VerdictTitle = "疑似按次计费"
			case report.CacheStatus == "hit_overbilled":
				report.HealthStatus = "abnormal"
				report.VerdictTitle = fmt.Sprintf("缓存命中疑按原价扣费（实测 %.2fx）", realMult)
			case drift > 20.0:
				report.HealthStatus = "abnormal"
				report.VerdictTitle = fmt.Sprintf("实扣偏高 +%.1f%%（实测 %.2fx vs 标称 %.2fx）", drift, realMult, nominal)
			case drift > 5.0 || drift < -15.0:
				report.HealthStatus = "fluctuating"
				report.VerdictTitle = fmt.Sprintf("实扣略有波动 %+.1f%%（实测 %.2fx）", drift, realMult)
			default:
				report.HealthStatus = "healthy"
				report.VerdictTitle = fmt.Sprintf("实扣与标称一致（实测 %.2fx）", realMult)
			}
		} else {
			report.HealthStatus = "unverified"
			if before0.OK {
				report.VerdictTitle = "上游延迟记账或未返回扣费增量"
				report.Warnings = append(report.Warnings, "扣后轮询未检测到余额变化（可能为异步延迟入账或按月套餐不扣余额）")
			} else {
				report.VerdictTitle = "未开放余额接口 · 已完成缓存核验"
			}
		}
	} else {
		report.OK = true
		report.HealthStatus = "healthy"
		report.VerdictTitle = "已完成智商与流式专项体检"
	}

	// Run optional Model IQ Dual-Question Test AFTER cost turns so its tokens never contaminate cost deltas.
	if req.TestIQ {
		iq := RunIQProbe(ctx, cfg.Client, ep, req.APIKey, proto, model)
		report.IQ = &iq
		if !iq.Passed {
			report.Warnings = append(report.Warnings, iq.Summary)
			if report.HealthStatus != "abnormal" {
				report.HealthStatus = "abnormal"
				if req.SkipCostProbe || report.RealMultiplier == nil {
					report.VerdictTitle = iq.Summary
				} else {
					report.VerdictTitle = fmt.Sprintf("%s · 智商未过", report.VerdictTitle)
				}
			}
		}
	}

	// Run optional SSE Fake-First-Token (假首字) Detection AFTER cost turns.
	if req.TestFakeFirstToken {
		sr := RunStreamFakeFirstTokenProbe(ctx, cfg.Client, ep, req.APIKey, proto, model)
		report.Stream = &sr
		if sr.FakeFirstTokenDetected {
			report.Warnings = append(report.Warnings, sr.Diagnosis)
			if report.HealthStatus != "abnormal" {
				report.HealthStatus = "abnormal"
				if req.SkipCostProbe || report.RealMultiplier == nil {
					report.VerdictTitle = sr.Diagnosis
				} else {
					report.VerdictTitle = fmt.Sprintf("%s · 疑假首字", report.VerdictTitle)
				}
			}
		} else if sr.Error != "" {
			report.Warnings = append(report.Warnings, "流式首字检测异常: "+sr.Error)
		}
	}

	return report
}

func evaluateCacheAudit(report *AuditReport) {
	if !report.CacheTested || len(report.Turns) < 2 {
		if len(report.Turns) == 1 && report.Turns[0].Cost.CacheHitRatePct > 0 {
			report.CacheHitRatePct = report.Turns[0].Cost.CacheHitRatePct
		}
		return
	}
	t1 := report.Turns[0]
	t2 := report.Turns[1]
	if t2.Error != "" {
		report.CacheStatus = "untested"
		report.CacheSummary = "第 2 轮缓存探测失败，未能完成缓存核验"
		return
	}

	report.CacheHitRatePct = t2.Cost.CacheHitRatePct
	if t2.Usage.CacheReadTokens <= 0 || t2.Cost.CacheHitRatePct < 10.0 {
		report.CacheStatus = "no_hit"
		report.CacheSummary = fmt.Sprintf("第 2 轮缓存命中率仅 %.1f%%（命中 %d / %d tokens），上游未生效 Prompt Cache（可能存在轮询换号或代理剥离缓存头）",
			t2.Cost.CacheHitRatePct, t2.Usage.CacheReadTokens, t2.Usage.TotalInputTokens)
		report.Warnings = append(report.Warnings, "两轮相同长前缀未命中 Prompt Cache，长对话成本会成倍上升")
		return
	}

	// Cache DID hit in usage JSON — now verify whether actual billing honored the cache discount!
	if t1.DeductedQuota != nil && t2.DeductedQuota != nil && *t1.DeductedQuota > 0 {
		d1 := *t1.DeductedQuota
		d2 := *t2.DeductedQuota
		dropPct := round2((1.0 - d2/d1) * 100.0)
		report.Turn2DeductionDropPct = &dropPct

		// If Turn 2 hit >= 50% cache, official input cost drops sharply (~60%-85%).
		// If Turn 2 real multiplier jumped > 1.8x Turn 1's real multiplier (and Turn 2 barely dropped < 20%),
		// the relay likely reported cache_read_tokens while still billing full input price!
		if t2.Cost.CacheHitRatePct >= 50.0 && t1.RealMultiplier != nil && t2.RealMultiplier != nil &&
			*t2.RealMultiplier > (*t1.RealMultiplier)*1.8 && dropPct < 20.0 {
			report.CacheStatus = "hit_overbilled"
			report.CacheSummary = fmt.Sprintf("第 2 轮上报缓存命中 %.1f%%，但实扣仅降 %.1f%%（倍率从 %.2fx 飙至 %.2fx），疑似吞掉 Prompt Cache 折扣！",
				t2.Cost.CacheHitRatePct, dropPct, *t1.RealMultiplier, *t2.RealMultiplier)
			report.Warnings = append(report.Warnings, "检测到「假缓存扣费」特征：上游返回了 cache_read_tokens，但实扣金额未同步享受缓存折扣")
			return
		}

		report.CacheStatus = "discounted"
		report.CacheSummary = fmt.Sprintf("缓存真省钱：第 2 轮命中率 %.1f%%，单轮实扣同步下降 %.1f%%（$%.5f → $%.5f）",
			t2.Cost.CacheHitRatePct, dropPct, d1, d2)
		return
	}

	report.CacheStatus = "hit_unverified"
	report.CacheSummary = fmt.Sprintf("第 2 轮命中率 %.1f%%（命中 %d tokens，理论省 $%.5f），因未读到单轮实扣差值，暂无法核验折扣是否落账",
		t2.Cost.CacheHitRatePct, t2.Usage.CacheReadTokens, t2.Cost.CacheSavedUSD)
}

func waitForDeduction(ctx context.Context, client *http.Client, ep, apiKey string, before BalanceReading, delays []time.Duration) (BalanceReading, float64, string, bool) {
	if len(delays) == 0 {
		delays = []time.Duration{0}
	}
	var lastAfter BalanceReading
	var lastDelta float64
	var lastSig string
	var lastOK bool
	for _, d := range delays {
		if d > 0 {
			select {
			case <-ctx.Done():
				return lastAfter, lastDelta, lastSig, lastOK
			case <-time.After(d):
			}
		}
		after := FetchGatewayBalance(ctx, client, ep, apiKey)
		delta, sig, ok := ComputeDeductionDelta(before, after)
		lastAfter, lastDelta, lastSig, lastOK = after, delta, sig, ok
		if ok && (delta > 0 || sig == "topup_detected") {
			return after, delta, sig, true
		}
	}
	return lastAfter, lastDelta, lastSig, lastOK
}

func sendProbeCall(ctx context.Context, client *http.Client, ep, apiKey, proto, model, sysPrompt, userMsg string) (TokenUsage, string, error) {
	switch proto {
	case "anthropic":
		return callAnthropicProbe(ctx, client, ep, apiKey, model, sysPrompt, userMsg)
	case "responses":
		return callOpenAIResponsesProbe(ctx, client, ep, apiKey, model, sysPrompt, userMsg)
	default:
		return callOpenAIChatProbe(ctx, client, ep, apiKey, model, sysPrompt, userMsg)
	}
}

func callAnthropicProbe(ctx context.Context, client *http.Client, ep, apiKey, model, sysPrompt, userMsg string) (TokenUsage, string, error) {
	payload := map[string]any{
		"model":      model,
		"max_tokens": 32,
		"system": []map[string]any{
			{
				"type":          "text",
				"text":          sysPrompt,
				"cache_control": map[string]string{"type": "ephemeral"},
			},
		},
		"messages": []map[string]any{
			{"role": "user", "content": userMsg},
		},
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/messages", bytes.NewReader(rawBody))
	if err != nil {
		return TokenUsage{}, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("anthropic-beta", "prompt-caching-2024-07-31")

	resp, err := client.Do(req)
	if err != nil {
		return TokenUsage{}, "", fmt.Errorf("Anthropic 探针网络失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return TokenUsage{}, "", fmt.Errorf("Anthropic 接口返回 HTTP %d: %s", resp.StatusCode, shortErrText(body))
	}
	var doc struct {
		Model string `json:"model"`
		Usage struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return TokenUsage{}, "", fmt.Errorf("解析 Anthropic usage 失败: %w", err)
	}
	u := TokenUsage{
		InputTokens:       doc.Usage.InputTokens,
		CacheCreateTokens: doc.Usage.CacheCreationInputTokens,
		CacheReadTokens:   doc.Usage.CacheReadInputTokens,
		OutputTokens:      doc.Usage.OutputTokens,
		TotalInputTokens:  doc.Usage.InputTokens + doc.Usage.CacheCreationInputTokens + doc.Usage.CacheReadInputTokens,
	}
	if u.TotalInputTokens == 0 && u.OutputTokens == 0 {
		return u, doc.Model, fmt.Errorf("上游响应未返回有效的 usage Token 统计")
	}
	return u, doc.Model, nil
}

func callOpenAIChatProbe(ctx context.Context, client *http.Client, ep, apiKey, model, sysPrompt, userMsg string) (TokenUsage, string, error) {
	payload := map[string]any{
		"model":      model,
		"max_tokens": 32,
		"messages": []map[string]any{
			{"role": "system", "content": sysPrompt},
			{"role": "user", "content": userMsg},
		},
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/chat/completions", bytes.NewReader(rawBody))
	if err != nil {
		return TokenUsage{}, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return TokenUsage{}, "", fmt.Errorf("OpenAI 探针网络失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return TokenUsage{}, "", fmt.Errorf("OpenAI Chat 返回 HTTP %d: %s", resp.StatusCode, shortErrText(body))
	}
	var doc struct {
		Model string `json:"model"`
		Usage struct {
			PromptTokens        int64 `json:"prompt_tokens"`
			CompletionTokens    int64 `json:"completion_tokens"`
			PromptTokensDetails struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return TokenUsage{}, "", fmt.Errorf("解析 OpenAI usage 失败: %w", err)
	}
	cached := doc.Usage.PromptTokensDetails.CachedTokens
	fresh := maxInt64(0, doc.Usage.PromptTokens-cached)
	u := TokenUsage{
		InputTokens:      fresh,
		CacheReadTokens:  cached,
		OutputTokens:     doc.Usage.CompletionTokens,
		TotalInputTokens: doc.Usage.PromptTokens,
	}
	if u.TotalInputTokens == 0 && u.OutputTokens == 0 {
		return u, doc.Model, fmt.Errorf("上游响应未返回有效的 usage Token 统计")
	}
	return u, doc.Model, nil
}

func callOpenAIResponsesProbe(ctx context.Context, client *http.Client, ep, apiKey, model, sysPrompt, userMsg string) (TokenUsage, string, error) {
	payload := map[string]any{
		"model":             model,
		"instructions":      sysPrompt,
		"input":             userMsg,
		"max_output_tokens": 32,
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/responses", bytes.NewReader(rawBody))
	if err != nil {
		return TokenUsage{}, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := client.Do(req)
	if err != nil {
		return TokenUsage{}, "", fmt.Errorf("Responses 探针网络失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Graceful fallback to /v1/chat/completions if relay does not implement /v1/responses
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
			return callOpenAIChatProbe(ctx, client, ep, apiKey, model, sysPrompt, userMsg)
		}
		return TokenUsage{}, "", fmt.Errorf("Responses 返回 HTTP %d: %s", resp.StatusCode, shortErrText(body))
	}
	var doc struct {
		Model string `json:"model"`
		Usage struct {
			InputTokens        int64 `json:"input_tokens"`
			OutputTokens       int64 `json:"output_tokens"`
			InputTokensDetails struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"input_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return TokenUsage{}, "", fmt.Errorf("解析 Responses usage 失败: %w", err)
	}
	cached := doc.Usage.InputTokensDetails.CachedTokens
	fresh := maxInt64(0, doc.Usage.InputTokens-cached)
	u := TokenUsage{
		InputTokens:      fresh,
		CacheReadTokens:  cached,
		OutputTokens:     doc.Usage.OutputTokens,
		TotalInputTokens: doc.Usage.InputTokens,
	}
	if u.TotalInputTokens == 0 && u.OutputTokens == 0 {
		return u, doc.Model, fmt.Errorf("上游响应未返回有效的 usage Token 统计")
	}
	return u, doc.Model, nil
}

func hostOnly(ep string) string {
	s := strings.TrimPrefix(strings.TrimPrefix(ep, "https://"), "http://")
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		return s[:idx]
	}
	return s
}

func shortErrText(body []byte) string {
	s := strings.TrimSpace(string(body))
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	runes := []rune(s)
	if len(runes) > 140 {
		return string(runes[:140]) + "…"
	}
	return s
}
