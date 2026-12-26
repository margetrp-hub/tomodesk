package costaudit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCostAuditHealthyCacheDiscounted(t *testing.T) {
	var turn int32
	var actualCostBits atomic.Int64 // micro-USD

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/usage":
			cost := float64(actualCostBits.Load()) / 1e6
			bal := 10.0 - cost
			_ = json.NewEncoder(w).Encode(map[string]any{
				"balance": bal,
				"usage": map[string]any{
					"today": map[string]any{
						"input_tokens":      5000,
						"cache_read_tokens": 20000,
						"actual_cost":       cost,
					},
				},
			})
		case "/v1/messages":
			n := atomic.AddInt32(&turn, 1)
			if n == 1 {
				// Turn 1 (cold): 2000 cache_create + 100 fresh + 20 out on Sonnet ($3/$15/$3.75/$0.30)
				// Official = 0.0003 + 0.0075 + 0.0003 = $0.0081
				actualCostBits.Add(8100) // exact 1.0x
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model": "claude-sonnet-4-5",
					"usage": map[string]any{
						"input_tokens":                100,
						"cache_creation_input_tokens": 2000,
						"cache_read_input_tokens":     0,
						"output_tokens":               20,
					},
				})
			} else {
				// Turn 2 (cache hit): 2000 cache_read + 100 fresh + 20 out
				// Official = 0.0003 + 0.0006 + 0.0003 = $0.0012 (85% cheaper!)
				actualCostBits.Add(1200) // exact 1.0x honoring 90% cache discount
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model": "claude-sonnet-4-5",
					"usage": map[string]any{
						"input_tokens":                100,
						"cache_creation_input_tokens": 0,
						"cache_read_input_tokens":     2000,
						"output_tokens":               20,
					},
				})
			}
		}
	}))
	defer srv.Close()

	rep := RunAudit(context.Background(), ProbeRequest{
		KeyID:             "k1",
		BaseURL:           srv.URL,
		APIKey:            "sk-test-demo",
		Model:             "claude-sonnet-4-5",
		NominalMultiplier: 1.0,
		QuotaCNYRate:      1.5,
		TestCache:         true,
	}, &ProbeOptions{
		Client:          srv.Client(),
		SettleDelays:    []time.Duration{0},
		BetweenTurnWait: 0,
		SessionSeed:     "unit-test-1",
	})

	if !rep.OK {
		t.Fatalf("expected OK report, got error=%q", rep.Error)
	}
	if rep.HealthStatus != "healthy" {
		t.Fatalf("expected healthy status, got %q (%s)", rep.HealthStatus, rep.VerdictTitle)
	}
	if rep.CacheStatus != "discounted" || rep.CacheHitRatePct < 90 {
		t.Fatalf("expected cache discounted with >90%% hit rate, got status=%q pct=%.2f", rep.CacheStatus, rep.CacheHitRatePct)
	}
	if rep.RealMultiplier == nil || *rep.RealMultiplier < 0.98 || *rep.RealMultiplier > 1.02 {
		t.Fatalf("expected ~1.0x multiplier, got %v", rep.RealMultiplier)
	}
	if rep.CNYPerOfficialUSD == nil || *rep.CNYPerOfficialUSD < 1.48 || *rep.CNYPerOfficialUSD > 1.52 {
		t.Fatalf("expected ~1.50 CNY/USD, got %v", rep.CNYPerOfficialUSD)
	}
}

func TestCostAuditDetectsFakeCacheDiscount(t *testing.T) {
	var turn int32
	var actualCostBits atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/usage":
			cost := float64(actualCostBits.Load()) / 1e6
			_ = json.NewEncoder(w).Encode(map[string]any{
				"balance": 10.0 - cost,
				"usage":   map[string]any{"today": map[string]any{"actual_cost": cost}},
			})
		case "/v1/messages":
			n := atomic.AddInt32(&turn, 1)
			if n == 1 {
				actualCostBits.Add(8100) // Turn 1 official $0.0081 -> 1.0x
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model": "claude-sonnet-4-5",
					"usage": map[string]any{"input_tokens": 100, "cache_creation_input_tokens": 2000, "output_tokens": 20},
				})
			} else {
				// Shady relay reports 2000 cache_read_input_tokens, but STILL deducts $0.0072 (full input price!)
				actualCostBits.Add(7200)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model": "claude-sonnet-4-5",
					"usage": map[string]any{"input_tokens": 100, "cache_read_input_tokens": 2000, "output_tokens": 20},
				})
			}
		}
	}))
	defer srv.Close()

	rep := RunAudit(context.Background(), ProbeRequest{
		KeyID:             "k-shady",
		BaseURL:           srv.URL,
		APIKey:            "sk-test-shady",
		Model:             "claude-sonnet-4-5",
		NominalMultiplier: 1.0,
		TestCache:         true,
	}, &ProbeOptions{
		Client:          srv.Client(),
		SettleDelays:    []time.Duration{0},
		BetweenTurnWait: 0,
		SessionSeed:     "unit-test-shady",
	})

	if rep.CacheStatus != "hit_overbilled" || rep.HealthStatus != "abnormal" {
		t.Fatalf("expected hit_overbilled + abnormal, got cache=%q health=%q (%s)", rep.CacheStatus, rep.HealthStatus, rep.VerdictTitle)
	}
}

func TestLedgerPersistenceAndReconciliation(t *testing.T) {
	ledger := NewLedger(t.TempDir())
	b1, b2 := 10.0, 8.75
	c1, c2 := 65.0, 82.5
	_ = ledger.RecordSnapshot(BalanceSnapshot{Timestamp: 1000, KeyID: "k1", KeyLabel: "主力", BalanceUSD: &b1, UpstreamCacheHitPct: &c1})
	_ = ledger.RecordSnapshot(BalanceSnapshot{Timestamp: 2000, KeyID: "k1", KeyLabel: "主力", BalanceUSD: &b2, UpstreamCacheHitPct: &c2})
	_ = ledger.SaveReport(AuditReport{OK: true, ID: "r1", KeyID: "k1", KeyLabel: "主力", AuditedAt: 2100, HealthStatus: "healthy", CacheHitRatePct: 91.2, CacheTested: true})

	sums := ledger.SummarizeReconciliation()
	if len(sums) != 1 || sums[0].ObservedDeductedUSD != 1.25 || sums[0].LatestAudit == nil {
		t.Fatalf("unexpected reconciliation summary: %+v", sums)
	}
}

func TestIQDualQuestionProbeAndScheduler(t *testing.T) {
	failSecond := atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		prompt := ""
		if len(body.Messages) > 0 {
			prompt = body.Messages[0].Content
		}
		reply := "unknown"
		switch prompt {
		case "ciallo":
			reply = "Ciallo～(∠・ω< )⌒★"
		case "叮咚鸡":
			if failSecond.Load() {
				reply = "抱歉，我不明白这是什么意思。"
			} else {
				reply = "叮咚鸡，叮咚鸡，大狗大狗叫叫叫！"
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "gpt-5.2",
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": reply}},
			},
		})
	}))
	defer srv.Close()

	// Both pass
	passRes := RunIQProbe(context.Background(), srv.Client(), srv.URL, "sk-iq", "openai", "gpt-5.2")
	if !passRes.Passed || passRes.PassCount != 2 || passRes.TotalCount != 2 {
		t.Fatalf("expected 2/2 IQ pass, got %+v", passRes)
	}

	// Partial pass (1/2) MUST fail overall
	failSecond.Store(true)
	failRes := RunIQProbe(context.Background(), srv.Client(), srv.URL, "sk-iq", "openai", "gpt-5.2")
	if failRes.Passed || failRes.PassCount != 1 || failRes.TotalCount != 2 {
		t.Fatalf("expected 1/2 IQ fail, got %+v", failRes)
	}

	// Scheduler persistence + alert callback
	var alertCount atomic.Int32
	dir := t.TempDir()
	sched := NewIQScheduler(dir, srv.Client(), func(keyID string) (ResolvedKeyCredentials, bool) {
		return ResolvedKeyCredentials{BaseURL: srv.URL, APIKey: "sk-iq", KeyLabel: "GPT 主力", SiteHost: "relay.example"}, true
	}, func(entry IQMonitorEntry, reason string) {
		alertCount.Add(1)
	})
	_, err := sched.UpsertMonitor("k-gpt", "GPT 主力", "relay.example", "gpt-5.2", "openai", true, 10, false)
	if err != nil {
		t.Fatalf("upsert monitor failed: %v", err)
	}
	entry, err := sched.RunNow(context.Background(), "k-gpt")
	if err != nil {
		t.Fatalf("run now failed: %v", err)
	}
	if entry.LastPassed == nil || *entry.LastPassed || entry.ConsecutiveFails != 1 || alertCount.Load() != 1 {
		t.Fatalf("expected failure + 1 alert, got entry=%+v alerts=%d", entry, alertCount.Load())
	}

	// Reload from disk verifies persistence & default 10m interval
	sched2 := NewIQScheduler(dir, srv.Client(), nil, nil)
	list := sched2.ListMonitors()
	if len(list) != 1 || list[0].IntervalMinutes != 10 || len(list[0].History) != 1 {
		t.Fatalf("expected persisted monitor with 10m interval, got %+v", list)
	}
}

func TestFakeFirstTokenClassification(t *testing.T) {
	// 1. Empty padding trap (immediate empty chunks, 2.2s real char delay)
	pad := FakeFirstTokenResult{
		HeaderTTFBMs:              80,
		FirstSSEEventMs:           90,
		RealFirstCharMs:           2300,
		SecondChunkGapMs:          60,
		TotalDurationMs:           2600,
		EmptyChunksBeforeRealChar: 4,
		VisibleChunks:             8,
		OutputChars:               40,
		FirstVisibleText:          "1，2",
	}
	classifyFakeFirstToken(&pad)
	if !pad.FakeFirstTokenDetected || pad.FakeType != "empty_padding" {
		t.Fatalf("expected empty_padding detection, got %+v", pad)
	}

	// 2. First-char bait + 3.2s stall trap
	stall := FakeFirstTokenResult{
		HeaderTTFBMs:              110,
		FirstSSEEventMs:           120,
		RealFirstCharMs:           150,
		SecondChunkGapMs:          3200,
		TotalDurationMs:           3800,
		EmptyChunksBeforeRealChar: 0,
		VisibleChunks:             6,
		OutputChars:               40,
		FirstVisibleText:          "1",
	}
	classifyFakeFirstToken(&stall)
	if !stall.FakeFirstTokenDetected || stall.FakeType != "first_char_stall" {
		t.Fatalf("expected first_char_stall detection, got %+v", stall)
	}

	// 3. Genuine reasoning model (thinking tokens arrive early, visible text later) -> MUST NOT false-positive
	think := FakeFirstTokenResult{
		HeaderTTFBMs:              100,
		FirstSSEEventMs:           110,
		FirstReasoningMs:          140,
		RealFirstCharMs:           3200,
		SecondChunkGapMs:          45,
		TotalDurationMs:           3600,
		EmptyChunksBeforeRealChar: 12,
		VisibleChunks:             10,
		OutputChars:               42,
		FirstVisibleText:          "1，2",
	}
	classifyFakeFirstToken(&think)
	if think.FakeFirstTokenDetected || think.FakeType != "clean" {
		t.Fatalf("reasoning model should not be flagged as fake first token, got %+v", think)
	}

	// 4. End-to-end SSE parser over live httptest stream
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			"data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"content\":\"\"}}]}\n\n",
			"data: {\"choices\":[{\"delta\":{\"content\":\"1，2，\"}}]}\n\n",
			"data: {\"choices\":[{\"delta\":{\"content\":\"3，4，5\"}}]}\n\n",
			"data: [DONE]\n\n",
		}
		for _, c := range chunks {
			_, _ = w.Write([]byte(c))
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer srv.Close()

	live := RunStreamFakeFirstTokenProbe(context.Background(), srv.Client(), srv.URL, "sk-sse", "openai", "gpt-5.2")
	if live.Error != "" || live.FakeFirstTokenDetected || live.FakeType != "clean" || live.VisibleChunks != 2 || live.EmptyChunksBeforeRealChar != 1 {
		t.Fatalf("unexpected live SSE probe result: %+v", live)
	}
}
