package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestCostAuditEndpointsAndMonitorFlow(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)

	costAuditMu.Lock()
	oldLedger := costAuditLedger
	oldSched := costAuditScheduler
	costAuditLedger = nil
	costAuditScheduler = nil
	costAuditMu.Unlock()
	defer func() {
		stopCostAuditScheduler()
		costAuditMu.Lock()
		costAuditLedger = oldLedger
		costAuditScheduler = oldSched
		costAuditMu.Unlock()
	}()

	var costMicro atomic.Int64
	mockRelay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/usage":
			c := float64(costMicro.Load()) / 1e6
			_ = json.NewEncoder(w).Encode(map[string]any{
				"balance": 15.0 - c,
				"usage": map[string]any{
					"today": map[string]any{
						"input_tokens":      1000,
						"cache_read_tokens": 9000,
						"actual_cost":       c,
					},
				},
			})
		case "/v1/chat/completions":
			var req struct {
				Stream   bool `json:"stream"`
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"1，2，\"}}]}\n\n"))
				_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"3，4，5\"}}]}\n\n"))
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
				return
			}
			last := ""
			if len(req.Messages) > 0 {
				last = req.Messages[len(req.Messages)-1].Content
			}
			switch last {
			case "ciallo":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model":   "gpt-4o-mini",
					"choices": []map[string]any{{"message": map[string]any{"content": "Ciallo～(∠・ω< )⌒★"}}},
				})
			case "叮咚鸡":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model":   "gpt-4o-mini",
					"choices": []map[string]any{{"message": map[string]any{"content": "大狗大狗叫叫叫"}}},
				})
			default:
				costMicro.Add(300)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model": "gpt-4o-mini",
					"usage": map[string]any{
						"prompt_tokens":     1600,
						"completion_tokens": 10,
						"prompt_tokens_details": map[string]any{
							"cached_tokens": 1400,
						},
					},
				})
			}
		}
	}))
	defer mockRelay.Close()

	setMu.Lock()
	oldCfg := cfg
	cfg = settings{
		CurrentID: "k-audit-1",
		Keys: []keyEntry{
			{
				ID:                "k-audit-1",
				Key:               "sk-audit-demo-123456",
				Label:             "主力测试站",
				BaseURL:           mockRelay.URL,
				Model:             "gpt-4o-mini",
				Protocol:          "openai",
				NominalMultiplier: 1.0,
				QuotaCNYRate:      1.5,
			},
		},
	}
	setMu.Unlock()
	defer func() {
		setMu.Lock()
		cfg = oldCfg
		setMu.Unlock()
	}()

	// 1. Run IQ + Fake-First-Token audit via /api/cost-audit/run
	runBody := bytes.NewBufferString(`{"keyId":"k-audit-1","model":"gpt-4o-mini","protocol":"openai","testIq":true,"testFakeFirstToken":true,"skipCostProbe":true}`)
	wRun := httptest.NewRecorder()
	apiCostAuditRun(wRun, httptest.NewRequest(http.MethodPost, "/api/cost-audit/run", runBody))
	if wRun.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", wRun.Code, wRun.Body.String())
	}
	var runResp struct {
		OK     bool `json:"ok"`
		Report struct {
			OK           bool   `json:"ok"`
			HealthStatus string `json:"healthStatus"`
			IQ           *struct {
				Passed    bool `json:"passed"`
				PassCount int  `json:"passCount"`
			} `json:"iq"`
			Stream *struct {
				FakeFirstTokenDetected bool   `json:"fakeFirstTokenDetected"`
				FakeType               string `json:"fakeType"`
			} `json:"stream"`
		} `json:"report"`
	}
	if err := json.Unmarshal(wRun.Body.Bytes(), &runResp); err != nil {
		t.Fatal(err)
	}
	if !runResp.OK || runResp.Report.IQ == nil || !runResp.Report.IQ.Passed || runResp.Report.IQ.PassCount != 2 {
		t.Fatalf("expected IQ 2/2 pass, got %s", wRun.Body.String())
	}
	if runResp.Report.Stream == nil || runResp.Report.Stream.FakeFirstTokenDetected || runResp.Report.Stream.FakeType != "clean" {
		t.Fatalf("expected clean SSE stream, got %s", wRun.Body.String())
	}

	// 2. Configure 10m monitor + runNow via /api/cost-audit/monitor
	monBody := bytes.NewBufferString(`{"action":"upsert","keyId":"k-audit-1","model":"gpt-4o-mini","protocol":"openai","enabled":true,"intervalMinutes":10,"runNow":true}`)
	wMon := httptest.NewRecorder()
	apiCostAuditMonitor(wMon, httptest.NewRequest(http.MethodPost, "/api/cost-audit/monitor", monBody))
	if wMon.Code != http.StatusOK {
		t.Fatalf("monitor upsert failed: %d %s", wMon.Code, wMon.Body.String())
	}

	// 3. Passive snapshot via /api/billing + verify /api/cost-audit/state aggregates report, monitor & snapshot
	wBill := httptest.NewRecorder()
	apiBilling(wBill, httptest.NewRequest(http.MethodGet, "/api/billing?keyId=k-audit-1", nil))
	if wBill.Code != http.StatusOK {
		t.Fatalf("billing failed: %d", wBill.Code)
	}

	wState := httptest.NewRecorder()
	apiCostAuditState(wState, httptest.NewRequest(http.MethodGet, "/api/cost-audit/state?keyId=k-audit-1", nil))
	var stateResp struct {
		OK             bool `json:"ok"`
		Reports        []any `json:"reports"`
		Monitors       []struct {
			KeyID           string `json:"keyId"`
			Enabled         bool   `json:"enabled"`
			IntervalMinutes int    `json:"intervalMinutes"`
			PassRuns        int    `json:"passRuns"`
		} `json:"monitors"`
		Reconciliation []struct {
			KeyID         string `json:"keyId"`
			SnapshotCount int    `json:"snapshotCount"`
		} `json:"reconciliation"`
	}
	if err := json.Unmarshal(wState.Body.Bytes(), &stateResp); err != nil {
		t.Fatal(err)
	}
	if !stateResp.OK || len(stateResp.Reports) != 1 || len(stateResp.Monitors) != 1 || stateResp.Monitors[0].IntervalMinutes != 10 || stateResp.Monitors[0].PassRuns != 1 {
		t.Fatalf("unexpected state response: %s", wState.Body.String())
	}
	if len(stateResp.Reconciliation) != 1 || stateResp.Reconciliation[0].SnapshotCount != 1 {
		t.Fatalf("expected passive billing snapshot recorded, got %s", wState.Body.String())
	}
}
