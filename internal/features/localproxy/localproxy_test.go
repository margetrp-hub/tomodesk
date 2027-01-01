package localproxy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
)

func TestLocalProxyEditionDisabledReturns403(t *testing.T) {
	svc := NewService(&appctx.Host{
		AppDataDir: func() string { return t.TempDir() },
		AppName:    func() string { return "OHLAO" },
	}, Deps{
		Enabled: func() bool { return false },
	})

	rec := httptest.NewRecorder()
	svc.HandleStatus(rec, httptest.NewRequest(http.MethodGet, "/api/local-proxy/status", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when disabled by edition, got %d %s", rec.Code, rec.Body.String())
	}
	if err := svc.StartOnAddr("127.0.0.1:0"); err == nil {
		t.Fatal("expected StartOnAddr rejected when disabled")
	}
}

func TestLocalProxyAuthQuotaRoutingFailoverRefreshAndStreaming(t *testing.T) {
	var refreshCalls atomic.Int32
	var codexHits atomic.Int32

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/claude/messages":
			// First account hits 429 -> must fail over to second account
			if auth == "Bearer tok-cl-high" {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":"rate_limited"}`))
				return
			}
			if auth != "Bearer tok-cl-backup" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var req struct {
				Stream bool `json:"stream"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":100,\"cache_read_input_tokens\":300}}}\n\n")
				_, _ = io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello \"}}\n\n")
				_, _ = io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"world\"}}\n\n")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      "msg_1",
				"model":   "claude-sonnet-4-6",
				"content": []map[string]any{{"type": "text", "text": "ok from claude"}},
				"usage":   map[string]any{"input_tokens": 50, "output_tokens": 10, "cache_read_input_tokens": 150},
			})

		case "/codex/chat":
			codexHits.Add(1)
			// Stale token triggers 401 -> single refresh -> succeeds with fresh token
			if auth == "Bearer tok-cx-stale" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if auth != "Bearer tok-cx-fresh" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      "chatcmpl_1",
				"object":  "chat.completion",
				"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": "codex ok"}}},
				"usage":   map[string]any{"prompt_tokens": 200, "prompt_tokens_details": map[string]any{"cached_tokens": 100}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	svc := NewService(&appctx.Host{
		AppDataDir: func() string { return t.TempDir() },
		AppName:    func() string { return "TomoDeskTest" },
		EmitLog:    func(string, string) {},
	}, Deps{
		Enabled: func() bool { return true },
		ListAccounts: func(platform string) []AccountCandidate {
			all := []AccountCandidate{
				{ID: "cl-low", Platform: "claude", Email: "low@a.com", AccessToken: "tok-cl-backup", QuotaStatus: "ok", MinRemainingPct: 55},
				{ID: "cl-high", Platform: "claude", Email: "high@a.com", AccessToken: "tok-cl-high", QuotaStatus: "ok", MinRemainingPct: 95},
				{ID: "cl-exp", Platform: "claude", Email: "exp@a.com", AccessToken: "tok-cl-exp", QuotaStatus: "expired", MinRemainingPct: 100},
				{ID: "cx-1", Platform: "codex", Email: "cx@a.com", AccessToken: "tok-cx-stale", AccountID: "acct_1", QuotaStatus: "ok", MinRemainingPct: 80},
			}
			var out []AccountCandidate
			for _, a := range all {
				if platform == "" || a.Platform == platform {
					out = append(out, a)
				}
			}
			return out
		},
		RefreshAccount: func(_ context.Context, accountID string) (string, error) {
			refreshCalls.Add(1)
			if accountID == "cx-1" {
				return "tok-cx-fresh", nil
			}
			return "", io.EOF
		},
		Upstreams: Upstreams{
			ClaudeMessagesURL: upstream.URL + "/claude/messages",
			CodexChatURL:      upstream.URL + "/codex/chat",
		},
	})

	if err := svc.StartOnAddr("127.0.0.1:0"); err != nil {
		t.Fatalf("StartOnAddr failed: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })

	st := svc.Status()
	if !st.Running || !strings.HasPrefix(st.ClientKey, "sk-tomo-local-") {
		t.Fatalf("unexpected initial status: %+v", st)
	}
	baseURL := "http://" + st.Listen

	// 1. Auth rejection on missing/wrong key
	respUnauth, err := http.Get(baseURL + "/v1/models")
	if err != nil {
		t.Fatalf("GET /v1/models failed: %v", err)
	}
	_ = respUnauth.Body.Close()
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without key, got %d", respUnauth.StatusCode)
	}

	// 2. GET /v1/models with Bearer key
	reqModels, _ := http.NewRequest(http.MethodGet, baseURL+"/v1/models", nil)
	reqModels.Header.Set("Authorization", "Bearer "+st.ClientKey)
	respModels, err := http.DefaultClient.Do(reqModels)
	if err != nil || respModels.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/models authed failed: err=%v resp=%v", err, respModels)
	}
	mBody, _ := io.ReadAll(respModels.Body)
	_ = respModels.Body.Close()
	if !strings.Contains(string(mBody), "claude-sonnet-4-6") || !strings.Contains(string(mBody), "gpt-5.4") {
		t.Fatalf("unexpected /v1/models payload: %s", string(mBody))
	}

	// 3. OpenAI /v1/chat/completions -> Claude SSE streaming with 429 failover (cl-high -> cl-low)
	reqStream, _ := http.NewRequest(http.MethodPost, baseURL+"/v1/chat/completions",
		strings.NewReader(`{"model":"claude-sonnet-4-6","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	reqStream.Header.Set("Authorization", "Bearer "+st.ClientKey)
	reqStream.Header.Set("Content-Type", "application/json")
	respStream, err := http.DefaultClient.Do(reqStream)
	if err != nil || respStream.StatusCode != http.StatusOK {
		t.Fatalf("streaming claude chat failed: err=%v resp=%v", err, respStream)
	}
	sBody, _ := io.ReadAll(respStream.Body)
	_ = respStream.Body.Close()
	if respStream.Header.Get("X-TomoDesk-Account") != "cl-low" {
		t.Fatalf("expected failover to cl-low, got %q", respStream.Header.Get("X-TomoDesk-Account"))
	}
	if !strings.Contains(string(sBody), "hello ") || !strings.Contains(string(sBody), "[DONE]") {
		t.Fatalf("unexpected translated SSE stream: %s", string(sBody))
	}

	// 4. Anthropic /v1/messages using x-api-key header (cl-high is cooled down, routes straight to cl-low)
	reqAnth, _ := http.NewRequest(http.MethodPost, baseURL+"/v1/messages",
		strings.NewReader(`{"model":"claude-sonnet-4-6","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`))
	reqAnth.Header.Set("x-api-key", st.ClientKey)
	respAnth, err := http.DefaultClient.Do(reqAnth)
	if err != nil || respAnth.StatusCode != http.StatusOK {
		t.Fatalf("anthropic /v1/messages failed: err=%v resp=%v", err, respAnth)
	}
	aBody, _ := io.ReadAll(respAnth.Body)
	_ = respAnth.Body.Close()
	if !strings.Contains(string(aBody), "ok from claude") {
		t.Fatalf("unexpected anthropic response: %s", string(aBody))
	}

	// 5. Codex /v1/chat/completions with 401 -> RefreshAccount -> retry success
	reqCx, _ := http.NewRequest(http.MethodPost, baseURL+"/v1/chat/completions",
		strings.NewReader(`{"model":"gpt-5.4","messages":[{"role":"user","content":"ping"}]}`))
	reqCx.Header.Set("Authorization", "Bearer "+st.ClientKey)
	respCx, err := http.DefaultClient.Do(reqCx)
	if err != nil || respCx.StatusCode != http.StatusOK {
		t.Fatalf("codex chat failed: err=%v resp=%v", err, respCx)
	}
	cxBody, _ := io.ReadAll(respCx.Body)
	_ = respCx.Body.Close()
	if !strings.Contains(string(cxBody), "codex ok") || refreshCalls.Load() != 1 || codexHits.Load() != 2 {
		t.Fatalf("expected 1 refresh & 2 upstream hits, got refresh=%d hits=%d body=%s", refreshCalls.Load(), codexHits.Load(), string(cxBody))
	}

	// 6. Verify aggregated stats (failovers, prompt cache hit rate, per-account calls)
	after := svc.Status()
	if after.Stats.TotalRequests != 3 || after.Stats.SuccessRequests != 3 || after.Stats.Failovers != 1 || after.Stats.CacheHitPct <= 0 {
		t.Fatalf("unexpected proxy stats: %+v", after.Stats)
	}

	// 7. Stop releases port cleanly
	if err := svc.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if svc.Status().Running {
		t.Fatal("expected Running=false after Stop")
	}
}

func TestLocalProxyAutoStartPersistence(t *testing.T) {
	dir := t.TempDir()
	newSvc := func() *Service {
		return NewService(&appctx.Host{
			AppDataDir: func() string { return dir },
			AppName:    func() string { return "TomoDeskAutoStartTest" },
			EmitLog:    func(string, string) {},
		}, Deps{
			Enabled: func() bool { return true },
		})
	}

	svc1 := newSvc()
	if err := svc1.StartOnAddr("127.0.0.1:0"); err != nil {
		t.Fatalf("StartOnAddr failed: %v", err)
	}
	// Simulate process exit without explicit Stop(): AutoStart must stay true on disk.
	_ = svc1.ln.Close()

	svc2 := newSvc()
	svc2.mu.Lock()
	svc2.ensureConfigLocked()
	autoStart := svc2.cfg.AutoStart
	svc2.mu.Unlock()
	if !autoStart {
		t.Fatal("expected AutoStart=true persisted across restart")
	}

	// Explicit Stop clears AutoStart to false.
	if err := svc2.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	svc3 := newSvc()
	svc3.mu.Lock()
	svc3.ensureConfigLocked()
	autoStartAfterStop := svc3.cfg.AutoStart
	svc3.mu.Unlock()
	if autoStartAfterStop {
		t.Fatal("expected AutoStart=false after explicit Stop")
	}
}
