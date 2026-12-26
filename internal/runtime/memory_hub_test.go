package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMemoryHubRulesSharedMCPHealthCleanAndGeminiRehydrate(t *testing.T) {
	resetTestState(t)
	tmpHome := t.TempDir()
	tmpAppData := filepath.Join(tmpHome, "AppData")
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, ".codex"))

	// 预置用户手写规则内容，验证标记块无损合并与剥离
	_ = os.MkdirAll(filepath.Join(tmpHome, ".claude"), 0o700)
	_ = os.WriteFile(filepath.Join(tmpHome, ".claude", "CLAUDE.md"), []byte("# My Handcrafted Claude Rule\nKeep this untouched.\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(tmpHome, ".codex"), 0o700)
	_ = os.WriteFile(filepath.Join(tmpHome, ".codex", "AGENTS.md"), []byte("# My Codex Rule\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(tmpHome, ".gemini"), 0o700)
	_ = os.WriteFile(filepath.Join(tmpHome, ".gemini", "GEMINI.md"), []byte("# My Gemini Rule\n"), 0o600)

	secured := withSecurity("127.0.0.1:0", buildMux())
	postJSON := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, bytes.NewReader(raw))
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}
	getAPI := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}

	// 1. GET /api/memory/rules 返回 3 套内置预设
	wRules := getAPI("/api/memory/rules")
	if wRules.Code != http.StatusOK {
		t.Fatalf("GET /api/memory/rules failed: %d %s", wRules.Code, wRules.Body.String())
	}
	var rulesOut struct {
		OK             bool                   `json:"ok"`
		Presets        []memoryRulePreset     `json:"presets"`
		ActivePresetID string                 `json:"activePresetId"`
		Targets        []memoryRuleTargetInfo `json:"targets"`
	}
	if err := json.Unmarshal(wRules.Body.Bytes(), &rulesOut); err != nil || !rulesOut.OK || len(rulesOut.Presets) != 3 || len(rulesOut.Targets) < 8 {
		t.Fatalf("unexpected rules state: err=%v out=%+v", err, rulesOut)
	}

	// 内置预设不可删除（400）
	if wDelBI := postJSON("/api/memory/rules/delete", map[string]any{"id": "default-eng"}); wDelBI.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 deleting built-in preset, got %d", wDelBI.Code)
	}

	// 新建自定义预设 -> 同步到 5 端 -> 验证用户手写内容 100% 保留 + .bak-ohlao 备份 -> 清除标记块 -> 删除自定义预设
	wSave := postJSON("/api/memory/rules/save", map[string]any{
		"name":    "团队规范",
		"summary": "自定义测试规范",
		"content": "## 团队规范\n- 严格单测覆盖",
	})
	if wSave.Code != http.StatusOK {
		t.Fatalf("save custom preset failed: %d %s", wSave.Code, wSave.Body.String())
	}
	var saveOut struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(wSave.Body.Bytes(), &saveOut)

	wSync := postJSON("/api/memory/rules/sync", map[string]any{
		"presetId": saveOut.ID,
		"targets":  []string{"claude", "codex", "gemini", "antigravity", "cursor"},
	})
	if wSync.Code != http.StatusOK {
		t.Fatalf("sync rules failed: %d %s", wSync.Code, wSync.Body.String())
	}
	claudeMD := readFileString(filepath.Join(tmpHome, ".claude", "CLAUDE.md"))
	if !strings.Contains(claudeMD, "# My Handcrafted Claude Rule") || !strings.Contains(claudeMD, memoryRuleMarkerStart) || !strings.Contains(claudeMD, "严格单测覆盖") {
		t.Fatalf("claude CLAUDE.md merge failed:\n%s", claudeMD)
	}
	if !exists(backupPath(filepath.Join(tmpHome, ".claude", "CLAUDE.md"))) {
		t.Fatalf("expected .bak-ohlao created for CLAUDE.md")
	}

	// 清除标记块，用户原手写内容保持不变
	if wClr := postJSON("/api/memory/rules/sync", map[string]any{"clear": true, "targets": []string{"claude"}}); wClr.Code != http.StatusOK {
		t.Fatalf("clear rules failed: %d %s", wClr.Code, wClr.Body.String())
	}
	claudeMDAfter := readFileString(filepath.Join(tmpHome, ".claude", "CLAUDE.md"))
	if strings.Contains(claudeMDAfter, memoryRuleMarkerStart) || !strings.Contains(claudeMDAfter, "# My Handcrafted Claude Rule") {
		t.Fatalf("claude CLAUDE.md strip failed:\n%s", claudeMDAfter)
	}
	if wDelCus := postJSON("/api/memory/rules/delete", map[string]any{"id": saveOut.ID}); wDelCus.Code != http.StatusOK {
		t.Fatalf("delete custom preset failed: %d %s", wDelCus.Code, wDelCus.Body.String())
	}

	// 2. 跨端共享本地持久记忆库（Memory MCP）挂载与图谱统计
	graphFile := sharedMemoryGraphFilePath()
	_ = os.MkdirAll(filepath.Dir(graphFile), 0o755)
	_ = os.WriteFile(graphFile, []byte("{\"type\":\"entity\",\"name\":\"OHLAO\"}\n{\"type\":\"relation\",\"from\":\"OHLAO\",\"to\":\"MCP\"}\n"), 0o600)

	if wMTog := postJSON("/api/memory/mcp-toggle", map[string]any{
		"engine":  "memory",
		"clients": []string{"claude", "codex"},
		"enabled": true,
	}); wMTog.Code != http.StatusOK {
		t.Fatalf("memory mcp toggle failed: %d %s", wMTog.Code, wMTog.Body.String())
	}
	wMSt := getAPI("/api/memory/mcp-status")
	if wMSt.Code != http.StatusOK {
		t.Fatalf("GET /api/memory/mcp-status failed: %d %s", wMSt.Code, wMSt.Body.String())
	}
	var mStOut struct {
		OK            bool                    `json:"ok"`
		EntityCount   int                     `json:"entityCount"`
		RelationCount int                     `json:"relationCount"`
		Engines       []memoryMCPEngineStatus `json:"engines"`
	}
	if err := json.Unmarshal(wMSt.Body.Bytes(), &mStOut); err != nil || !mStOut.OK || mStOut.EntityCount != 1 || mStOut.RelationCount != 1 || !mStOut.Engines[0].Clients["claude"] || !mStOut.Engines[0].Clients["codex"] {
		t.Fatalf("unexpected memory mcp status: err=%v out=%+v", err, mStOut)
	}

	// 3. 上下文健康体检与一键安全瘦身（绝不删 .bak-ohlao / settings.json / .enc）
	debugDir := filepath.Join(tmpHome, ".claude", "debug")
	_ = os.MkdirAll(debugDir, 0o700)
	tmpDebugFile := filepath.Join(debugDir, "trace.log")
	_ = os.WriteFile(tmpDebugFile, []byte("debug-temp-data"), 0o600)

	oldBak := filepath.Join(tmpHome, ".claude", "settings.json.bak-20250101")
	_ = os.WriteFile(oldBak, []byte("{}"), 0o600)
	oldTime := time.Now().Add(-30 * 24 * time.Hour)
	_ = os.Chtimes(oldBak, oldTime, oldTime)

	latestOhlaoBak := filepath.Join(tmpHome, ".claude", "settings.json.bak-ohlao")
	_ = os.WriteFile(latestOhlaoBak, []byte("{}"), 0o600)
	_ = os.Chtimes(latestOhlaoBak, oldTime, oldTime)

	wHealth := getAPI("/api/memory/health")
	if wHealth.Code != http.StatusOK || !strings.Contains(wHealth.Body.String(), `"temp_files"`) {
		t.Fatalf("GET /api/memory/health failed: %d %s", wHealth.Code, wHealth.Body.String())
	}
	wClean := postJSON("/api/memory/clean", map[string]any{"categories": []string{"temp_files", "stale_backups"}})
	if wClean.Code != http.StatusOK {
		t.Fatalf("POST /api/memory/clean failed: %d %s", wClean.Code, wClean.Body.String())
	}
	if exists(tmpDebugFile) || exists(oldBak) {
		t.Fatalf("expected temp debug file and stale backup removed")
	}
	if !exists(latestOhlaoBak) {
		t.Fatalf("latest .bak-ohlao must NEVER be deleted by memory clean")
	}

	// 4. Gemini CLI 压缩后记忆回灌开关（无损保留原有 GEMINI.md 内容）
	if wGemOn := postJSON("/api/hooks/toggle", map[string]any{"kind": "rehydrate", "target": "gemini", "enabled": true}); wGemOn.Code != http.StatusOK {
		t.Fatalf("enable gemini rehydrate failed: %d %s", wGemOn.Code, wGemOn.Body.String())
	}
	gemMD := readFileString(filepath.Join(tmpHome, ".gemini", "GEMINI.md"))
	if !strings.Contains(gemMD, "# My Gemini Rule") || !strings.Contains(gemMD, rehydrateMarkerStart) {
		t.Fatalf("expected gemini rehydrate marker injected preserving user rule:\n%s", gemMD)
	}
	wHooks := getAPI("/api/hooks/state")
	if wHooks.Code != http.StatusOK || !strings.Contains(wHooks.Body.String(), `"gemini":true`) {
		t.Fatalf("expected /api/hooks/state rehydrate.gemini=true, got %d %s", wHooks.Code, wHooks.Body.String())
	}
	if wGemOff := postJSON("/api/hooks/toggle", map[string]any{"kind": "rehydrate", "target": "gemini", "enabled": false}); wGemOff.Code != http.StatusOK {
		t.Fatalf("disable gemini rehydrate failed: %d %s", wGemOff.Code, wGemOff.Body.String())
	}
	gemMDAfter := readFileString(filepath.Join(tmpHome, ".gemini", "GEMINI.md"))
	if strings.Contains(gemMDAfter, rehydrateMarkerStart) || !strings.Contains(gemMDAfter, "# My Gemini Rule") {
		t.Fatalf("expected gemini rehydrate marker cleanly stripped:\n%s", gemMDAfter)
	}
}

func TestMemoryHealthMultiClientSelectiveClean(t *testing.T) {
	resetTestState(t)
	tmpHome := t.TempDir()
	tmpAppData := filepath.Join(tmpHome, "AppData")
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, "CustomCodex"))

	// Create cleanable temp files across multiple clients: custom Codex, default .codex, OpenClaw, and Qwen
	codexA := filepath.Join(tmpHome, "CustomCodex", "tmp", "cx-a.tmp")
	codexB := filepath.Join(tmpHome, ".codex", "tmp", "cx-b.tmp")
	clawTmp := filepath.Join(tmpHome, ".openclaw", "tmp", "claw.tmp")
	qwenTmp := filepath.Join(tmpHome, ".qwen", "tmp", "qwen.tmp")
	for _, f := range []string{codexA, codexB, clawTmp, qwenTmp} {
		_ = os.MkdirAll(filepath.Dir(f), 0o700)
		_ = os.WriteFile(f, []byte("temp-payload"), 0o600)
	}

	items, cands, clients := scanMemoryHealthCandidates()
	if len(cands) < 4 || len(items) != 3 {
		t.Fatalf("expected >=4 candidates across multi-client roots, got cands=%d items=%+v", len(cands), items)
	}
	clientMap := map[string]int{}
	for _, cl := range clients {
		clientMap[cl.ID] = cl.FileCount
	}
	if clientMap["codex"] != 2 || clientMap["openclaw"] != 1 || clientMap["qwen"] != 1 {
		t.Fatalf("unexpected multi-client health breakdown: %+v", clientMap)
	}

	// Selective clean ONLY qwen -> codex & openclaw must stay intact!
	cleaned, _ := cleanMemoryHealthCandidatesSafe([]string{"temp_files"}, []string{"qwen"})
	if cleaned != 1 {
		t.Fatalf("expected 1 cleaned file for qwen only, got %d", cleaned)
	}
	if exists(qwenTmp) {
		t.Fatalf("expected qwen temp file removed")
	}
	if !exists(codexA) || !exists(codexB) || !exists(clawTmp) {
		t.Fatalf("non-selected clients must remain untouched!")
	}
}

func TestMemoryRulesReadWriteGraphAndNativeDiscoveryV302(t *testing.T) {
	resetTestState(t)
	tmpHome := t.TempDir()
	tmpAppData := filepath.Join(tmpHome, "AppData")
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, "CodexHome"))

	// Seed real rule files & native memories
	codexAgents := filepath.Join(tmpHome, "CodexHome", "AGENTS.md")
	_ = os.MkdirAll(filepath.Dir(codexAgents), 0o755)
	_ = os.WriteFile(codexAgents, []byte("# Original Codex Rules\nKeep edits small.\n"), 0o600)

	codexMem := filepath.Join(tmpHome, "CodexHome", "memories", "MEMORY.md")
	_ = os.MkdirAll(filepath.Dir(codexMem), 0o755)
	_ = os.WriteFile(codexMem, []byte("# Codex Long-Term Memory\nPrefers Go + React.\n"), 0o600)

	claudeMem := filepath.Join(tmpHome, ".claude", "projects", "demo", "memory", "prefs.md")
	_ = os.MkdirAll(filepath.Dir(claudeMem), 0o755)
	_ = os.WriteFile(claudeMem, []byte("# Claude Project Memory\nAlways run tests.\n"), 0o600)

	secured := withSecurity("127.0.0.1:0", buildMux())
	getAPI := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}
	postJSON := func(path string, body map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, bytes.NewReader(raw))
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		return w
	}

	// 1. Read original Codex AGENTS.md & write back with .bak-ohlao backup
	wRead := getAPI("/api/memory/rules/read?target=codex")
	if wRead.Code != http.StatusOK || !strings.Contains(wRead.Body.String(), "Original Codex Rules") {
		t.Fatalf("GET /api/memory/rules/read failed: %d %s", wRead.Code, wRead.Body.String())
	}
	wWrite := postJSON("/api/memory/rules/write-target", map[string]any{
		"target":  "codex",
		"content": "# Updated Codex Rules\nKeep edits focused.\n",
	})
	if wWrite.Code != http.StatusOK || !exists(backupPath(codexAgents)) {
		t.Fatalf("POST /api/memory/rules/write-target failed or missing backup: %d %s", wWrite.Code, wWrite.Body.String())
	}

	// 2. Shared knowledge graph add / read / delete
	wAdd := postJSON("/api/memory/graph/add", map[string]any{
		"name":         "工程偏好",
		"entityType":   "preference",
		"observations": []string{"始终使用小步验证", "禁止明文输出密钥"},
	})
	if wAdd.Code != http.StatusOK || !strings.Contains(wAdd.Body.String(), "工程偏好") {
		t.Fatalf("POST /api/memory/graph/add failed: %d %s", wAdd.Code, wAdd.Body.String())
	}
	wGraph := getAPI("/api/memory/graph")
	if wGraph.Code != http.StatusOK || !strings.Contains(wGraph.Body.String(), `"entityCount":1`) {
		t.Fatalf("GET /api/memory/graph failed: %d %s", wGraph.Code, wGraph.Body.String())
	}
	wDel := postJSON("/api/memory/graph/delete", map[string]any{"name": "工程偏好"})
	if wDel.Code != http.StatusOK || !strings.Contains(wDel.Body.String(), `"entityCount":0`) {
		t.Fatalf("POST /api/memory/graph/delete failed: %d %s", wDel.Code, wDel.Body.String())
	}

	// 3. Native memories discovery + whitelist-guarded read
	wNative := getAPI("/api/memory/native")
	if wNative.Code != http.StatusOK || !strings.Contains(wNative.Body.String(), "MEMORY.md") || !strings.Contains(wNative.Body.String(), "prefs.md") {
		t.Fatalf("GET /api/memory/native failed: %d %s", wNative.Code, wNative.Body.String())
	}
	wReadOK := getAPI("/api/memory/native/read?path=" + neturl.QueryEscape(codexMem))
	if wReadOK.Code != http.StatusOK || !strings.Contains(wReadOK.Body.String(), "Prefers Go + React") {
		t.Fatalf("GET /api/memory/native/read allowed file failed: %d %s", wReadOK.Code, wReadOK.Body.String())
	}
	secretFile := filepath.Join(tmpHome, "secret.txt")
	_ = os.WriteFile(secretFile, []byte("top-secret"), 0o600)
	wReadDenied := getAPI("/api/memory/native/read?path=" + neturl.QueryEscape(secretFile))
	if wReadDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 reading arbitrary file via /api/memory/native/read, got %d", wReadDenied.Code)
	}

	// 4. 6-client rehydrate toggle (Antigravity + OpenCode + Cursor)
	for _, tgt := range []string{"antigravity", "opencode", "cursor"} {
		if wOn := postJSON("/api/hooks/toggle", map[string]any{"kind": "rehydrate", "target": tgt, "enabled": true}); wOn.Code != http.StatusOK {
			t.Fatalf("enable rehydrate %s failed: %d %s", tgt, wOn.Code, wOn.Body.String())
		}
	}
	wH := getAPI("/api/hooks/state")
	for _, want := range []string{`"antigravity":true`, `"opencode":true`, `"cursor":true`} {
		if !strings.Contains(wH.Body.String(), want) {
			t.Fatalf("expected %s in /api/hooks/state, got: %s", want, wH.Body.String())
		}
	}
	for _, tgt := range []string{"antigravity", "opencode", "cursor"} {
		if wOff := postJSON("/api/hooks/toggle", map[string]any{"kind": "rehydrate", "target": tgt, "enabled": false}); wOff.Code != http.StatusOK {
			t.Fatalf("disable rehydrate %s failed: %d %s", tgt, wOff.Code, wOff.Body.String())
		}
	}
}
