package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInsightsSessionReplayAndStdioWorker(t *testing.T) {
	defer stopInsightsWorker()

	// 1. Missing ID & Path traversal rejection -> 400
	for _, badURL := range []string{
		"/api/insights/session?source=claude-code",
		"/api/insights/session?id=../secret&source=claude-code",
		"/api/insights/session?id=sub/dir&source=codex",
	} {
		req := httptest.NewRequest(http.MethodGet, badURL, nil)
		rr := httptest.NewRecorder()
		apiInsightsSession(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d", badURL, rr.Code)
		}
	}

	// 2. Method enforcement -> 405
	reqPost := httptest.NewRequest(http.MethodPost, "/api/insights/session?id=s1&source=claude", nil)
	rrPost := httptest.NewRecorder()
	apiInsightsSession(rrPost, reqPost)
	if rrPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST, got %d", rrPost.Code)
	}

	node := findNode()
	if node == "" {
		t.Skip("node not installed in test env")
	}

	tmpAppData := t.TempDir()
	t.Setenv("APPDATA", tmpAppData)
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)

	projDir := filepath.Join(tmpHome, ".claude", "projects", "replay-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	fakeSk := strings.Join([]string{"sk", "-", "proj", "-", "ReplayGoTestSecret99887766"}, "")
	fakeBearer := strings.Join([]string{"Bearer ", "eyJhbGciOiJIUzI1NiJ9", ".replayGoJwt5544"}, "")
	bigToolOutput := strings.Repeat("log_line=ok status=200 ", 1800)

	lines := strings.Join([]string{
		`{"type":"user","timestamp":"2026-12-20T01:00:00Z","cwd":"/workspace/ag-gateway","message":{"role":"user","content":"Inspect gateway auth without leaking ` + fakeSk + `"}}`,
		`{"type":"assistant","timestamp":"2026-12-20T01:00:05Z","cwd":"/workspace/ag-gateway","message":{"id":"m_1","model":"claude-sonnet-4-6","usage":{"input_tokens":1200,"cache_read_input_tokens":18000,"cache_creation_input_tokens":0,"output_tokens":300},"content":[{"type":"tool_use","id":"tu_bash_1","name":"Bash","input":{"command":"git log -n 200 --header ` + fakeBearer + `"}}]}}`,
		`{"type":"user","timestamp":"2026-12-20T01:00:08Z","cwd":"/workspace/ag-gateway","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu_bash_1","content":"` + bigToolOutput + `"}]}}`,
		`{"type":"assistant","timestamp":"2026-12-20T01:00:14Z","cwd":"/workspace/ag-gateway","message":{"id":"m_2","model":"claude-opus-4-6","usage":{"input_tokens":42000,"cache_read_input_tokens":0,"cache_creation_input_tokens":22000,"output_tokens":600},"content":[{"type":"text","text":"Switched model and analyzed output."}]}}`,
		`{"type":"assistant","timestamp":"2026-12-20T01:12:30Z","cwd":"/workspace/ag-gateway","message":{"id":"m_3","model":"claude-opus-4-6","usage":{"input_tokens":65000,"cache_read_input_tokens":0,"cache_creation_input_tokens":0,"output_tokens":450},"content":[{"type":"text","text":"Resumed after 12m coffee break."}]}}`,
	}, "\n") + "\n"

	sessFile := filepath.Join(projDir, "sess-replay-go-1.jsonl")
	if err := os.WriteFile(sessFile, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	var hookedDrops int
	prevHook := onInsightsCacheDropHook
	onInsightsCacheDropHook = func(src, id, title string, dropCount int) {
		hookedDrops = dropCount
	}
	defer func() { onInsightsCacheDropHook = prevHook }()

	res, code := queryInsightsSession("claude-code", "sess-replay-go-1", tmpHome)
	if code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %+v", code, res)
	}
	if okVal, _ := res["ok"].(bool); !okVal {
		t.Fatalf("expected ok=true, got %+v", res)
	}
	if src, _ := res["source"].(string); src != "claude" {
		t.Fatalf("expected normalized source=claude, got %q", src)
	}

	rawBytes, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	rawJSON := string(rawBytes)
	if strings.Contains(rawJSON, fakeSk) || strings.Contains(rawJSON, "replayGoJwt5544") || strings.Contains(rawJSON, "sk-proj-") {
		t.Fatalf("secret leaked in session replay JSON: %s", rawJSON)
	}

	turns, ok := res["turns"].([]any)
	if !ok || len(turns) != 3 {
		t.Fatalf("expected 3 turns, got %+v", res["turns"])
	}
	turn2 := turns[1].(map[string]any)
	if drop, _ := turn2["dropFlag"].(bool); !drop {
		t.Fatalf("expected turn 2 dropFlag=true, got %+v", turn2)
	}
	if reason, _ := turn2["dropReason"].(string); reason != "model_switch" {
		t.Fatalf("expected turn 2 dropReason=model_switch, got %q", reason)
	}

	turn3 := turns[2].(map[string]any)
	if drop, _ := turn3["dropFlag"].(bool); !drop {
		t.Fatalf("expected turn 3 dropFlag=true, got %+v", turn3)
	}
	if reason, _ := turn3["dropReason"].(string); reason != "ttl_expiry" {
		t.Fatalf("expected turn 3 dropReason=ttl_expiry, got %q", reason)
	}

	topTools, ok := res["topToolWaste"].([]any)
	if !ok || len(topTools) == 0 {
		t.Fatalf("expected non-empty topToolWaste, got %+v", res["topToolWaste"])
	}
	recs, ok := res["recommendations"].([]any)
	if !ok || len(recs) < 2 {
		t.Fatalf("expected actionable recommendations, got %+v", res["recommendations"])
	}
	if hookedDrops < 2 {
		t.Fatalf("expected onInsightsCacheDropHook to receive dropCount >= 2, got %d", hookedDrops)
	}

	// Also verify HTTP handler directly via USERPROFILE/HOME
	reqOK := httptest.NewRequest(http.MethodGet, "/api/insights/session?id=sess-replay-go-1&source=claude-code", nil)
	rrOK := httptest.NewRecorder()
	apiInsightsSession(rrOK, reqOK)
	if rrOK.Code != http.StatusOK {
		t.Fatalf("expected 200 from apiInsightsSession, got %d: %s", rrOK.Code, rrOK.Body.String())
	}
}

func TestInsightsMultiClientAndExtraDirs(t *testing.T) {
	defer stopInsightsWorker()
	node := findNode()
	if node == "" {
		t.Skip("node not installed in test env")
	}

	resetTestState(t)
	tmpHome := t.TempDir()
	tmpAppData := filepath.Join(tmpHome, "AppData")
	extraRoot := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, "CustomCodexHome"))

	// 1. Codex BOTH in $CODEX_HOME and in ~/.codex simultaneously
	codexA := filepath.Join(tmpHome, "CustomCodexHome", "sessions", "2026", "12", "25")
	codexB := filepath.Join(tmpHome, ".codex", "sessions", "2026", "12", "25")
	_ = os.MkdirAll(codexA, 0o755)
	_ = os.MkdirAll(codexB, 0o755)
	codexLine := func(id, msg string) string {
		return strings.Join([]string{
			`{"type":"session_meta","timestamp":"2026-12-25T02:00:00Z","payload":{"id":"` + id + `","cwd":"/proj/dual","model":"gpt-5.4"}}`,
			`{"type":"response_item","timestamp":"2026-12-25T02:00:01Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"` + msg + `"}]}}`,
			`{"type":"event_msg","timestamp":"2026-12-25T02:00:05Z","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":500,"output_tokens":200,"total_tokens":1200}}}}`,
		}, "\n") + "\n"
	}
	_ = os.WriteFile(filepath.Join(codexA, "rollout-a.jsonl"), []byte(codexLine("codex-a", "From CODEX_HOME")), 0o644)
	_ = os.WriteFile(filepath.Join(codexB, "rollout-b.jsonl"), []byte(codexLine("codex-b", "From default .codex")), 0o644)

	// 2. Roo Code / Cline task in VS Code globalStorage（路径按平台：Win %APPDATA%，
	// macOS ~/Library/Application Support，Linux ~/.config）
	editorBase := tmpAppData
	switch runtime.GOOS {
	case "darwin":
		editorBase = filepath.Join(tmpHome, "Library", "Application Support")
	case "linux":
		editorBase = filepath.Join(tmpHome, ".config")
	}
	rooDir := filepath.Join(editorBase, "Code", "User", "globalStorage", "rooveterinaryinc.roo-cline", "tasks", "roo-task-1")
	_ = os.MkdirAll(rooDir, 0o755)
	_ = os.WriteFile(filepath.Join(rooDir, "ui_messages.json"), []byte(`[
		{"ts":1798180000000,"say":"text","text":"Fix sidebar layout"},
		{"ts":1798180005000,"say":"api_req_started","text":"{\"tokensIn\":2000,\"tokensOut\":350,\"cacheReads\":800,\"cost\":0.012,\"model\":\"claude-sonnet-4-6\"}"}
	]`), 0o644)

	// 3. Qwen Code & OpenClaw sessions in extraRoot (tests custom multi-directory scanning!)
	qwenDir := filepath.Join(extraRoot, ".qwen", "projects")
	openclawDir := filepath.Join(extraRoot, ".openclaw", "agents", "main", "sessions")
	_ = os.MkdirAll(qwenDir, 0o755)
	_ = os.MkdirAll(openclawDir, 0o755)
	_ = os.WriteFile(filepath.Join(qwenDir, "qwen-s1.jsonl"), []byte(
		`{"role":"user","content":"Audit qwen pipeline","timestamp":"2026-12-25T03:00:00Z","cwd":"/proj/qwen"}`+"\n"+
			`{"role":"assistant","content":"Done","model":"qwen3-coder","timestamp":"2026-12-25T03:00:05Z","usage":{"prompt_tokens":1500,"completion_tokens":250}}`+"\n",
	), 0o644)
	_ = os.WriteFile(filepath.Join(openclawDir, "claw-s1.jsonl"), []byte(
		`{"role":"user","content":"Run openclaw check","timestamp":"2026-12-25T03:10:00Z","cwd":"/proj/claw"}`+"\n"+
			`{"role":"assistant","content":"OK","model":"gpt-5.4","timestamp":"2026-12-25T03:10:05Z","usage":{"input_tokens":1100,"output_tokens":180}}`+"\n",
	), 0o644)

	// Add extraRoot via /api/insights/sources
	addBody, _ := json.Marshal(map[string]any{"action": "add", "path": extraRoot})
	rrAdd := httptest.NewRecorder()
	apiInsightsSources(rrAdd, httptest.NewRequest(http.MethodPost, "/api/insights/sources", strings.NewReader(string(addBody))))
	if rrAdd.Code != http.StatusOK {
		t.Fatalf("POST /api/insights/sources add failed: %d %s", rrAdd.Code, rrAdd.Body.String())
	}

	res, code := queryContextInsights(insightsQueryOpts{Client: "all", Range: "all", Force: true})
	if code != http.StatusOK {
		t.Fatalf("queryContextInsights failed: %d %+v", code, res)
	}
	clientsRaw, _ := res["clients"].([]any)
	counts := map[string]int{}
	for _, it := range clientsRaw {
		if m, ok := it.(map[string]any); ok {
			cid, _ := m["id"].(string)
			switch v := m["sessionCount"].(type) {
			case int:
				counts[cid] = v
			case float64:
				counts[cid] = int(v)
			}
		}
	}
	if counts["codex"] != 2 {
		t.Fatalf("expected 2 codex sessions across BOTH $CODEX_HOME and ~/.codex, got %d (%+v)", counts["codex"], counts)
	}
	if counts["roo-code"] != 1 {
		t.Fatalf("expected 1 roo-code session, got %d (%+v)", counts["roo-code"], counts)
	}
	if counts["qwen"] != 1 {
		t.Fatalf("expected 1 qwen session from extraRoot, got %d (%+v)", counts["qwen"], counts)
	}
	if counts["openclaw"] != 1 {
		t.Fatalf("expected 1 openclaw session from extraRoot, got %d (%+v)", counts["openclaw"], counts)
	}

	// Verify session replay works on qwen session from extraRoot!
	rep, rcode := queryInsightsSession("qwen", "qwen-s1", "")
	if rcode != http.StatusOK {
		t.Fatalf("expected 200 replaying qwen session from extraRoot, got %d: %+v", rcode, rep)
	}
	if okVal, _ := rep["ok"].(bool); !okVal {
		t.Fatalf("expected replay ok=true, got %+v", rep)
	}

	// Remove extraRoot via /api/insights/sources
	remBody, _ := json.Marshal(map[string]any{"action": "remove", "path": extraRoot})
	rrRem := httptest.NewRecorder()
	apiInsightsSources(rrRem, httptest.NewRequest(http.MethodPost, "/api/insights/sources", strings.NewReader(string(remBody))))
	if rrRem.Code != http.StatusOK {
		t.Fatalf("POST /api/insights/sources remove failed: %d %s", rrRem.Code, rrRem.Body.String())
	}
	if len(configuredExtraSessionDirs()) != 0 {
		t.Fatalf("expected extra dirs empty after remove, got %+v", configuredExtraSessionDirs())
	}
}
