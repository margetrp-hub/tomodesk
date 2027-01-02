package insights

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ohlao/tomodesk/internal/core/appctx"
)

func TestNativeZeroNodeInsightsEngine(t *testing.T) {
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	home := t.TempDir()
	now := time.Now()
	ts := now.Format(time.RFC3339)

	// 1. Mock Claude Code JSONL session
	claudeDir := filepath.Join(home, ".claude", "projects", "demo-proj")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeLine1 := `{"type":"user","sessionId":"cl-1","cwd":"G:/demo","timestamp":"` + ts + `","message":{"role":"user","content":"优化桌面应用性能"}}`
	claudeLine2 := `{"type":"assistant","sessionId":"cl-1","requestId":"req-1","timestamp":"` + ts + `","message":{"role":"assistant","model":"claude-sonnet-4","usage":{"input_tokens":1200,"output_tokens":400,"cache_read_input_tokens":8000,"cache_creation_input_tokens":200},"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}`
	if err := os.WriteFile(filepath.Join(claudeDir, "cl-1.jsonl"), []byte(claudeLine1+"\n"+claudeLine2+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Mock Codex JSONL session
	codexDir := filepath.Join(home, ".codex", "sessions", "2027", "01", "01")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexLines := `{"type":"session_meta","timestamp":"` + ts + `","payload":{"id":"cx-1","cwd":"G:/wiki"}}` + "\n" +
		`{"type":"turn_context","timestamp":"` + ts + `","payload":{"model":"gpt-5-codex"}}` + "\n" +
		`{"type":"event_msg","timestamp":"` + ts + `","payload":{"type":"user_message","message":"重构侧栏应用列表"}}` + "\n" +
		`{"type":"event_msg","timestamp":"` + ts + `","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":5000,"cached_input_tokens":4000,"output_tokens":600}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(codexDir, "rollout-cx-1.jsonl"), []byte(codexLines), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Mock Gemini CLI JSON session
	gemDir := filepath.Join(home, ".gemini", "tmp", "hash1", "chats")
	if err := os.MkdirAll(gemDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gemJSON := `{"sessionId":"gm-1","messages":[{"type":"user","timestamp":"` + ts + `","content":"检查内存占用"},{"type":"gemini","timestamp":"` + ts + `","model":"gemini-2.5-pro","tokens":{"input":1000,"output":300,"cached":2000}}]}`
	if err := os.WriteFile(filepath.Join(gemDir, "session-gm-1.json"), []byte(gemJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	// 4. Mock Antigravity brain transcript.jsonl (+ transcript_full.jsonl which must NOT be double-counted)
	agLogsDir := filepath.Join(home, ".gemini", "antigravity", "brain", "conv-demo-001", ".system_generated", "logs")
	if err := os.MkdirAll(agLogsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	agLines := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"` + ts + `","content":"<USER_REQUEST>\n分析本地 Token 统计\n</USER_REQUEST>"}` + "\n" +
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"` + ts + `","model":"gemini-4-hydrogen-tiered-high","input_tokens":3000,"cache_read_tokens":12000,"output_tokens":500,"tool_calls":[{"name":"read_file"}]}` + "\n"
	if err := os.WriteFile(filepath.Join(agLogsDir, "transcript.jsonl"), []byte(agLines), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agLogsDir, "transcript_full.jsonl"), []byte(agLines), 0o644); err != nil {
		t.Fatal(err)
	}

	// Service with ZERO Node.js installed (FindNode returns "")
	svc := NewService(&appctx.Host{
		AppDataDir: func() string { return t.TempDir() },
		AppName:    func() string { return "TestOHLAO" },
		FindNode:   func() string { return "" },
	}, Deps{})

	res, code := svc.QueryInsights(QueryOpts{
		Client:     "all",
		Range:      "today",
		CustomHome: home,
	})
	if code != 200 {
		t.Fatalf("expected 200, got %d: %+v", code, res)
	}
	if ok, _ := res["ok"].(bool); !ok {
		t.Fatalf("expected ok=true without Node.js, got %+v", res)
	}
	if engine, _ := res["engine"].(string); engine != "native-go" {
		t.Fatalf("expected native-go engine, got %q", engine)
	}
	kpi, _ := res["kpi"].(map[string]any)
	if got := kpi["totalSessions"]; got != 4 {
		t.Fatalf("expected 4 sessions across Claude/Codex/Gemini/Antigravity, got %v", got)
	}
	if got := kpi["totalTokens"].(int64); got != (9800 + 5600 + 3300 + 15500) {
		t.Fatalf("unexpected totalTokens: got %d want %d", got, 9800+5600+3300+15500)
	}
	hourly, _ := res["hourlySeries"].([]any)
	if len(hourly) == 0 {
		t.Fatalf("expected non-empty hourlySeries")
	}
	sessions, _ := res["sessions"].([]any)
	if len(sessions) != 4 {
		t.Fatalf("expected 4 session rows, got %d", len(sessions))
	}

	// Verify filtering specifically by client=antigravity returns exact tokens and 1 turn
	agRes, agCode := svc.QueryInsights(QueryOpts{
		Client:     "antigravity",
		Range:      "today",
		CustomHome: home,
	})
	if agCode != 200 {
		t.Fatalf("expected 200 for antigravity filter, got %d", agCode)
	}
	agKpi, _ := agRes["kpi"].(map[string]any)
	if agKpi["totalTokens"].(int64) != 15500 || agKpi["totalTurns"].(int) != 1 {
		t.Fatalf("unexpected antigravity KPI: %+v", agKpi)
	}
	// Verify daily map exists on sessions for alerts.LocalUsageFromInsightsResult compatibility
	firstSess, _ := sessions[0].(map[string]any)
	if _, ok := firstSess["daily"].(map[string]any); !ok {
		t.Fatalf("expected daily map on session row for alerts compatibility")
	}
	clientsOut, _ := res["clients"].([]any)
	for _, raw := range clientsOut {
		cm, _ := raw.(map[string]any)
		if cm["id"] != "" && cm["label"] == "" {
			t.Fatalf("expected non-empty label on insights client pill: %+v", cm)
		}
	}
}
