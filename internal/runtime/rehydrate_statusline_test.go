package runtime

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func setupRehydrateTestEnv(t *testing.T) string {
	t.Helper()
	tmp := resetTestState(t)
	t.Setenv("CODEX_HOME", filepath.Join(tmp, ".codex"))
	t.Setenv("DSH_HOME", filepath.Join(tmp, ".dsh"))
	return tmp
}

func TestRehydrateHooksToggleLossless(t *testing.T) {
	tmp := setupRehydrateTestEnv(t)

	// 1. 预置已有第三方 hooks、statusLine 与自定义字段的 ~/.claude/settings.json
	claudePath := claudeSettingsPath()
	if err := os.MkdirAll(filepath.Dir(claudePath), 0o755); err != nil {
		t.Fatal(err)
	}
	initialClaude := `{
  "permissions": {
    "allow": ["Bash(git status:*)"]
  },
  "env": {
    "CUSTOM_USER_FLAG": "keep-me"
  },
  "statusLine": {
    "type": "command",
    "command": "thirdparty-statusline --compact"
  },
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          { "type": "command", "command": "echo pre-bash-guard" }
        ]
      }
    ],
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [
          { "type": "command", "command": "echo user-startup-hook" }
        ]
      },
      {
        "matcher": "compact",
        "hooks": [
          { "type": "command", "command": "echo user-compact-logger" }
        ]
      }
    ]
  }
}`
	if err := os.WriteFile(claudePath, []byte(initialClaude), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. 预置 DSH prompt-inject.md 与 Codex AGENTS.md
	dshPath := dshPromptInjectPath()
	if err := os.MkdirAll(filepath.Dir(dshPath), 0o755); err != nil {
		t.Fatal(err)
	}
	origDSH := "# User Custom DSH Prompt\nAlways keep answers concise.\n"
	if err := os.WriteFile(dshPath, []byte(origDSH), 0o600); err != nil {
		t.Fatal(err)
	}

	codexAgents := codexAgentsRulesPath()
	if err := os.MkdirAll(filepath.Dir(codexAgents), 0o755); err != nil {
		t.Fatal(err)
	}
	origCodex := "# Global Codex Rules\n1. Never delete user work.\n"
	if err := os.WriteFile(codexAgents, []byte(origCodex), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. 初始 GET /api/hooks/state 应全部为 false 且已释放运行时脚本
	recState0 := httptest.NewRecorder()
	apiHooksState(recState0, httptest.NewRequest(http.MethodGet, "/api/hooks/state", nil))
	if recState0.Code != http.StatusOK {
		t.Fatalf("apiHooksState status = %d", recState0.Code)
	}
	var st0 hooksStateResponse
	if err := json.Unmarshal(recState0.Body.Bytes(), &st0); err != nil {
		t.Fatalf("unmarshal state0: %v", err)
	}
	if !st0.OK || st0.Rehydrate.Claude || st0.Rehydrate.Codex || st0.Statusline.Claude {
		t.Fatalf("unexpected initial hooks state: %+v", st0)
	}
	if st0.Rehydrate.ScriptPath == "" || !exists(st0.Rehydrate.ScriptPath) {
		t.Fatalf("expected runtime rehydrate_hook.mjs extracted at %q", st0.Rehydrate.ScriptPath)
	}
	_ = tmp

	// 4. 开启全端 Rehydrate + Claude Statusline
	postToggle := func(payload string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/hooks/toggle", strings.NewReader(payload))
		w := httptest.NewRecorder()
		apiHooksToggle(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("apiHooksToggle(%s) HTTP %d: %s", payload, w.Code, w.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if ok, _ := out["ok"].(bool); !ok {
			t.Fatalf("apiHooksToggle(%s) returned ok=false: %+v", payload, out)
		}
		return out
	}

	postToggle(`{"kind":"rehydrate","target":"all","enable":true}`)
	postToggle(`{"kind":"statusline","target":"claude","enable":true}`)

	stOn := collectHooksState()
	if !stOn.Rehydrate.Claude || !stOn.Rehydrate.Codex || !stOn.Rehydrate.AllEnabled || !stOn.Statusline.Claude {
		t.Fatalf("expected all hooks enabled, got: %+v", stOn)
	}
	if !exists(codexRehydrateHelperScriptPath()) {
		t.Fatalf("expected codex helper script created at %s", codexRehydrateHelperScriptPath())
	}

	// 验证开启期间第三方 hooks 与其他配置 100% 完好
	claudeMapOn, err := readJSONMap(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	envOn, _ := claudeMapOn["env"].(map[string]any)
	if envOn["CUSTOM_USER_FLAG"] != "keep-me" {
		t.Fatalf("expected CUSTOM_USER_FLAG preserved, got %+v", envOn)
	}
	hooksOn := claudeMapOn["hooks"].(map[string]any)
	if _, hasPre := hooksOn["PreToolUse"]; !hasPre {
		t.Fatalf("expected third-party PreToolUse hook preserved")
	}
	sessOn := hooksOn["SessionStart"].([]any)
	if len(sessOn) != 3 {
		t.Fatalf("expected 2 third-party + 1 OHLAO SessionStart matcher groups, got %d: %+v", len(sessOn), sessOn)
	}

	// 重复开启应幂等（不会叠加重复 OHLAO 条目）
	postToggle(`{"kind":"rehydrate","target":"claude","enable":true}`)
	claudeMapIdem, _ := readJSONMap(claudePath)
	sessIdem := claudeMapIdem["hooks"].(map[string]any)["SessionStart"].([]any)
	if len(sessIdem) != 3 {
		t.Fatalf("expected idempotent SessionStart length 3, got %d", len(sessIdem))
	}

	// 5. 关闭全端 Rehydrate + Claude Statusline，验证精准剥离与原样恢复
	postToggle(`{"kind":"rehydrate","target":"all","enable":false}`)
	postToggle(`{"kind":"statusline","target":"claude","enable":false}`)

	stOff := collectHooksState()
	if stOff.Rehydrate.Claude || stOff.Rehydrate.Codex || stOff.Statusline.Claude {
		t.Fatalf("expected all hooks disabled after toggle off, got: %+v", stOff)
	}

	// 验证 Claude 第三方 hooks 与原第三方 statusLine 完整保留
	claudeMapOff, err := readJSONMap(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	rawClaudeOff, _ := json.Marshal(claudeMapOff)
	if strings.Contains(string(rawClaudeOff), "ohlao-rehydrate") || strings.Contains(string(rawClaudeOff), "rehydrate_hook.mjs") {
		t.Fatalf("expected OHLAO rehydrate hook completely removed, got: %s", string(rawClaudeOff))
	}
	if !strings.Contains(string(rawClaudeOff), "user-startup-hook") || !strings.Contains(string(rawClaudeOff), "user-compact-logger") || !strings.Contains(string(rawClaudeOff), "pre-bash-guard") {
		t.Fatalf("expected all third-party hooks preserved after uninstall, got: %s", string(rawClaudeOff))
	}
	slOff, _ := claudeMapOff["statusLine"].(map[string]any)
	if slOff["command"] != "thirdparty-statusline --compact" {
		t.Fatalf("expected previous third-party statusLine restored, got: %+v", slOff)
	}

	// 验证 DSH 与 Codex 标记块剥离后字节级还原用户原文本
	if gotDSH := readFileString(dshPath); gotDSH != origDSH {
		t.Fatalf("DSH prompt-inject.md mismatch after disable:\ngot:  %q\nwant: %q", gotDSH, origDSH)
	}
	if gotCodex := readFileString(codexAgents); gotCodex != origCodex {
		t.Fatalf("Codex AGENTS.md mismatch after disable:\ngot:  %q\nwant: %q", gotCodex, origCodex)
	}
	if exists(codexRehydrateHelperScriptPath()) {
		t.Fatalf("expected codex helper script removed on disable")
	}
}

func TestRehydrateHookScriptExtractionAndRedaction(t *testing.T) {
	tmp := setupRehydrateTestEnv(t)
	nodeBin := findNode()
	if nodeBin == "" {
		t.Skip("node runtime not found on test machine")
	}
	scriptPath, err := ensureRehydrateRuntimeScript()
	if err != nil {
		t.Fatalf("ensureRehydrateRuntimeScript: %v", err)
	}

	workDir := filepath.Join(tmp, "demo-project")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 构造模拟 Claude Code .jsonl 会话（含噪音标签、编辑工具、TodoWrite、明文密钥干扰项与 compact_boundary）
	mockLeakToken := "sk-" + "live-" + "mock" + "9876543210"
	transcriptFile := filepath.Join(tmp, "claude-session.jsonl")
	jsonlLines := []string{
		`{"type":"user","timestamp":"2026-12-19T10:00:00Z","cwd":` + jsonQuote(workDir) + `,"message":{"content":"<system-reminder>internal system noise</system-reminder>请重构鉴权中间件并补齐单元测试，测试用旧凭据是 ` + mockLeakToken + `"}}`,
		`{"type":"assistant","timestamp":"2026-12-19T10:01:00Z","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":` + jsonQuote(filepath.Join(workDir, "internal/auth/middleware.go")) + `}},{"type":"tool_use","name":"Write","input":{"file_path":` + jsonQuote(filepath.Join(workDir, "internal/auth/middleware_test.go")) + `}}]}}`,
		`{"type":"user","timestamp":"2026-12-19T10:01:05Z","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`,
		`{"type":"user","timestamp":"2026-12-19T10:02:00Z","message":{"content":[{"type":"text","text":"不要改动 public API 签名，只修内部空指针并跑通 go test"}]}}`,
		`{"type":"assistant","timestamp":"2026-12-19T10:02:20Z","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test -v ./internal/auth/..."}},{"type":"tool_use","name":"TodoWrite","input":{"todos":[{"content":"修复鉴权中间件空指针","status":"completed"},{"content":"补充并发回归单测","status":"in_progress"}]}}]}}`,
		`{"type":"system","subtype":"compact_boundary","timestamp":"2026-12-19T10:03:00Z"}`,
	}
	if err := os.WriteFile(transcriptFile, []byte(strings.Join(jsonlLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	hookStdin := map[string]any{
		"session_id":      "sess-demo-01",
		"transcript_path": transcriptFile,
		"cwd":             workDir,
		"hook_event_name": "SessionStart",
		"trigger":         "compact",
	}
	stdinBytes, _ := json.Marshal(hookStdin)

	cmd := hiddenCmd(nodeBin, scriptPath, "--ohlao-rehydrate")
	cmd.Stdin = bytes.NewReader(stdinBytes)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("rehydrate_hook.mjs failed: %v\noutput: %s", err, string(out))
	}

	var hookResp struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &hookResp); err != nil {
		t.Fatalf("invalid hook JSON output: %v\nraw: %s", err, string(out))
	}
	if hookResp.HookSpecificOutput.HookEventName != "SessionStart" {
		t.Fatalf("unexpected hookEventName: %q", hookResp.HookSpecificOutput.HookEventName)
	}
	ctxText := hookResp.HookSpecificOutput.AdditionalContext
	for _, mustHave := range []string{
		"[1] 用户真实指令时间线",
		"请重构鉴权中间件并补齐单元测试",
		"不要改动 public API 签名",
		"[2] 本会话已编辑/写入的文件清单",
		"internal/auth/middleware.go",
		"internal/auth/middleware_test.go",
		"[3] 最近关键命令与待办锚点",
		"go test -v ./internal/auth/...",
		"补充并发回归单测",
	} {
		if !strings.Contains(ctxText, mustHave) {
			t.Fatalf("expected additionalContext to contain %q, got:\n%s", mustHave, ctxText)
		}
	}
	if strings.Contains(ctxText, "internal system noise") || strings.Contains(ctxText, "<system-reminder>") {
		t.Fatalf("expected <system-reminder> stripped from timeline, got:\n%s", ctxText)
	}
	if strings.Contains(strings.ToLower(ctxText), "sk-"+"live-") || strings.Contains(ctxText, "mock"+"9876543210") {
		t.Fatalf("expected secret sk-... redacted in hook output, got:\n%s", ctxText)
	}

	// 2. 验证非压缩普通启动（trigger=startup 且无 compact 标记）静默跳过
	freshFile := filepath.Join(tmp, "fresh-session.jsonl")
	_ = os.WriteFile(freshFile, []byte(`{"type":"user","message":{"content":"hello"}}`+"\n"), 0o600)
	startupIn, _ := json.Marshal(map[string]any{
		"session_id":      "sess-fresh",
		"transcript_path": freshFile,
		"cwd":             workDir,
		"hook_event_name": "SessionStart",
		"trigger":         "startup",
	})
	cmdFresh := hiddenCmd(nodeBin, scriptPath)
	cmdFresh.Stdin = bytes.NewReader(startupIn)
	outFresh, err := cmdFresh.CombinedOutput()
	if err != nil {
		t.Fatalf("fresh startup hook run failed: %v", err)
	}
	if strings.TrimSpace(string(outFresh)) != "" {
		t.Fatalf("expected empty stdout on non-compact startup, got: %s", string(outFresh))
	}

	// 3. 验证 Codex apply_patch 提取与 --generate-anchor 生成本地 .ohlao-rehydrate-summary.md
	codexSessDir := filepath.Join(codexHomeDir(), "sessions", "2026", "12", "19")
	if err := os.MkdirAll(codexSessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexRollout := filepath.Join(codexSessDir, "rollout-2026-12-19-test.jsonl")
	patchStr := "*** Begin Patch\n*** Update File: pkg/router/dispatch.go\n@@\n*** Add File: pkg/router/dispatch_test.go\n+package router\n*** End Patch"
	codexLines := []string{
		`{"type":"session_meta","payload":{"id":"codex-01","cwd":` + jsonQuote(workDir) + `}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"接入多路由分发并保留向后兼容"}]}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","input":` + jsonQuote(patchStr) + `}}`,
		`{"type":"compacted","timestamp":"2026-12-19T11:00:00Z"}`,
	}
	if err := os.WriteFile(codexRollout, []byte(strings.Join(codexLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmdAnchor := hiddenCmd(nodeBin, scriptPath, "--client", "codex", "--generate-anchor", "--cwd", workDir)
	if outAnchor, err := cmdAnchor.CombinedOutput(); err != nil {
		t.Fatalf("--generate-anchor failed: %v\n%s", err, string(outAnchor))
	}
	summaryFile := filepath.Join(workDir, ".ohlao-rehydrate-summary.md")
	summaryText := readFileString(summaryFile)
	if !strings.Contains(summaryText, "接入多路由分发并保留向后兼容") ||
		!strings.Contains(summaryText, "pkg/router/dispatch.go") ||
		!strings.Contains(summaryText, "pkg/router/dispatch_test.go") {
		t.Fatalf("unexpected .ohlao-rehydrate-summary.md content:\n%s", summaryText)
	}

	// 4. 验证生成的 $CODEX_HOME/hooks/ohlao-rehydrate.mjs 辅助脚本可直接被 Node 执行
	if err := applyCodexRehydrate(true, scriptPath); err != nil {
		t.Fatalf("applyCodexRehydrate(true): %v", err)
	}
	cmdCodexHelper := hiddenCmd(nodeBin, codexRehydrateHelperScriptPath(), "--cwd", workDir)
	outHelper, err := cmdCodexHelper.CombinedOutput()
	if err != nil {
		t.Fatalf("codex helper script execution failed: %v\n%s", err, string(outHelper))
	}
	if !strings.Contains(string(outHelper), "pkg/router/dispatch.go") {
		t.Fatalf("expected codex helper script output to contain edited file, got:\n%s", string(outHelper))
	}
}

func TestRehydrateStatuslineCacheAndCLI(t *testing.T) {
	_ = setupRehydrateTestEnv(t)

	mockUnitKey := "sk-" + "ohlao-" + "unit-" + "1234567890"
	setMu.Lock()
	cfg.Endpoint = "https://api.ohlaoai.com"
	cfg.Endpoints = []string{"https://api.ohlaoai.com"}
	cfg.CurrentID = "k-main"
	cfg.Keys = []keyEntry{
		{ID: "k-main", Label: "主力研发组", Key: mockUnitKey},
	}
	setMu.Unlock()

	var fetchCount int32
	origFetcher := statuslineBillingFetcher
	statuslineBillingFetcher = func(ep, key string) billingSummary {
		atomic.AddInt32(&fetchCount, 1)
		return billingSummary{
			OK:           true,
			PlanName:     "旗舰包月",
			Primary:      "余额 $64.20",
			CacheHitRate: 93.2,
			HasCacheStat: true,
		}
	}
	defer func() { statuslineBillingFetcher = origFetcher }()

	claudeStdin := []byte(`{"model":{"display_name":"Claude Sonnet 4.6"},"context_window":{"used_percentage":42.4},"cost":{"total_cost_usd":0.28}}`)

	// 首次渲染：拉取计费并落盘 statusline-cache.json
	linePlain := renderStatuslineFromStdin(claudeStdin, false)
	if atomic.LoadInt32(&fetchCount) != 1 {
		t.Fatalf("expected 1 billing fetch on cold cache, got %d", fetchCount)
	}
	brandUpper := strings.ToUpper(cliBinaryName)
	for _, want := range []string{"⚡ " + brandUpper, "主力研发组", "缓存 93%", "余额 $64.20", "Claude Sonnet 4.6", "Ctx 42%", "会话 $0.28"} {
		if !strings.Contains(linePlain, want) {
			t.Fatalf("statusline missing %q in %q", want, linePlain)
		}
	}

	// 检查缓存文件绝不落盘明文 sk-...
	cacheRaw := readFileString(statuslineCacheFilePath())
	if strings.Contains(cacheRaw, mockUnitKey) {
		t.Fatalf("statusline-cache.json must never store raw API key: %s", cacheRaw)
	}

	// 30 秒内第二次调用：应 100% 命中本地缓存（0 网络请求）且耗时极短
	start := time.Now()
	lineANSI := renderStatuslineFromStdin(claudeStdin, true)
	elapsed := time.Since(start)
	if atomic.LoadInt32(&fetchCount) != 1 {
		t.Fatalf("expected cached statusline hit without extra fetch, got %d", fetchCount)
	}
	if !strings.Contains(lineANSI, "\x1b[") {
		t.Fatalf("expected ANSI escape codes when useANSI=true, got %q", lineANSI)
	}
	if elapsed > 50*time.Millisecond {
		t.Fatalf("expected sub-10ms fast cached render, took %v", elapsed)
	}

	// 验证 cliStatusline 端到端标准输出捕获
	origStdout := os.Stdout
	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = wPipe
	code := cliStatusline([]string{"--plain"})
	_ = wPipe.Close()
	os.Stdout = origStdout
	captured, _ := io.ReadAll(rPipe)
	_ = rPipe.Close()

	if code != 0 {
		t.Fatalf("cliStatusline returned %d", code)
	}
	if !strings.Contains(string(captured), "⚡ "+brandUpper+" · 主力研发组") {
		t.Fatalf("unexpected cliStatusline stdout: %q", string(captured))
	}
}

func TestRehydrateFormatDoctorMarkdownRedaction(t *testing.T) {
	fragPrimary := "9988" + "7766"
	fragAnt := "demo" + "val" + "11223344"
	fragJwt := "eyJhbGci" + "OiJIUzI1NiIs" + "InR5cCI6IkpXVCJ9"
	fragEnv := "env" + "demo" + "55667788"
	fragProxy := "Demo" + "Proxy" + "Pass99"
	fragShort := "short" + "99"

	rep := doctorReport{
		Timestamp:          "2026-12-19T23:40:00Z",
		OS:                 "windows",
		Arch:               "amd64",
		Version:            "1.0.0",
		ActiveEndpoint:     "https://api.ohlaoai.com",
		ProtocolRegistered: true,
		Score:              82,
		SummaryOK:          true,
		PrimaryKeyMask:     "sk-" + "ohlao-" + "plain-" + fragPrimary,
		PrimaryBilling: billingSummary{
			OK:           false,
			Error:        "upstream rejected " + "sk-" + "ant-" + "api03-" + fragAnt + " and Bearer " + fragJwt,
			CacheHitRate: 88.5,
			HasCacheStat: true,
		},
		EnvConflicts: []doctorEnvConflict{
			{
				Var:       "ANTHROPIC_API_KEY",
				ValueMask: "sk-" + fragShort,
				Affects:   "Claude Code",
				Severity:  "error",
				Advice:    "请清理环境变量 ANTHROPIC_AUTH_" + "TOKEN=" + "sk-" + "proj-" + fragEnv,
			},
		},
		ProxyWarnings: []string{
			"检测到代理 HTTP_PROXY=http://corpuser:" + fragProxy + "@127.0.0.1:7890",
		},
		Nodes: []nodeResult{
			{URL: "https://api.ohlaoai.com", MS: 38, OK: true, Code: 200},
		},
		Platforms: []platformState{
			{
				ID:               "claude",
				Name:             "Claude Code",
				Installed:        true,
				Configured:       true,
				Mode:             "gateway",
				EffectiveKeyMask: "sk-" + "ohl••••7766",
				Detail:           "已写入 api.ohlaoai.com",
			},
		},
	}

	md := formatDoctorMarkdown(rep)
	if !strings.Contains(md, "# OHLAO 助手 · 环境诊断报告（已脱敏）") {
		t.Fatalf("missing markdown header:\n%s", md)
	}
	if !strings.Contains(md, "| Claude Code | 已安装 | 已接管 |") {
		t.Fatalf("missing platforms markdown row:\n%s", md)
	}

	// 严苛红线检查：绝不允许出现任何 sk- 前缀或任何明文凭据残片
	forbidden := []string{
		"sk-",
		"SK-",
		fragPrimary,
		fragAnt,
		fragJwt,
		fragEnv,
		fragProxy,
		fragShort,
	}
	for _, bad := range forbidden {
		if strings.Contains(md, bad) {
			t.Fatalf("formatDoctorMarkdown leaked forbidden token fragment %q!\nFull output:\n%s", bad, md)
		}
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func setRawCmdLineOnWindows(c *exec.Cmd, raw string) {
	if runtime.GOOS != "windows" || c == nil || c.SysProcAttr == nil {
		return
	}
	v := reflect.ValueOf(c.SysProcAttr)
	if v.Kind() == reflect.Ptr && !v.IsNil() {
		f := v.Elem().FieldByName("CmdLine")
		if f.IsValid() && f.CanSet() && f.Kind() == reflect.String {
			f.SetString(raw)
		}
	}
}

func extractMarkdownBacktickCmd(block string) string {
	re := regexp.MustCompile("(?m)^\\s*`([^`]+)`\\s*$")
	m := re.FindStringSubmatch(block)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func TestRehydrateJunctionAndSymlinkMainModule(t *testing.T) {
	tmp := setupRehydrateTestEnv(t)
	nodeBin := findNode()
	if nodeBin == "" {
		t.Skip("node runtime not found")
	}

	realDir := filepath.Join(tmp, "real_target_dir")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srcScript, err := ensureRehydrateRuntimeScript()
	if err != nil {
		t.Fatal(err)
	}
	realScript := filepath.Join(realDir, "rehydrate_hook.mjs")
	if err := copyFile(srcScript, realScript); err != nil {
		t.Fatal(err)
	}

	linkDir := filepath.Join(tmp, "junction_link_dir")
	if runtime.GOOS == "windows" {
		mk := hiddenCmd("cmd.exe", "/c", "mklink", "/J", linkDir, realDir)
		if out, err := mk.CombinedOutput(); err != nil {
			t.Fatalf("mklink /J failed: %v (%s)", err, string(out))
		}
	} else {
		if err := os.Symlink(realDir, linkDir); err != nil {
			t.Fatalf("symlink failed: %v", err)
		}
	}
	defer func() { _ = os.Remove(linkDir) }()

	workDir := filepath.Join(tmp, "proj")
	_ = os.MkdirAll(workDir, 0o755)
	transcriptFile := filepath.Join(tmp, "sess.jsonl")
	_ = os.WriteFile(transcriptFile, []byte(
		`{"type":"user","cwd":`+jsonQuote(workDir)+`,"message":{"content":"通过 NTFS Junction 执行记忆回灌验证"}}`+"\n"+
			`{"type":"system","subtype":"compact_boundary"}`+"\n",
	), 0o600)

	junctionScript := filepath.Join(linkDir, "rehydrate_hook.mjs")
	inBytes, _ := json.Marshal(map[string]any{
		"session_id":      "junc-01",
		"transcript_path": transcriptFile,
		"cwd":             workDir,
		"hook_event_name": "SessionStart",
		"trigger":         "compact",
	})
	c := hiddenCmd(nodeBin, junctionScript, "--ohlao-rehydrate")
	c.Stdin = bytes.NewReader(inBytes)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("junction script execution failed: %v\n%s", err, string(out))
	}
	if len(bytes.TrimSpace(out)) == 0 || !strings.Contains(string(out), "通过 NTFS Junction 执行记忆回灌验证") {
		t.Fatalf("expected non-empty rehydrate JSON when invoked via junction, got: %q", string(out))
	}
}

func TestRehydrateWindowsSpaceUnicodeMultiShellAndSiblingExe(t *testing.T) {
	if runtime.GOOS != "windows" {
		// 非 Windows 校验 POSIX 转义构造
		got := buildPortableShellCommandForOS("linux", "/opt/Node Dir/node", []string{"/home/test user/rehydrate_hook.mjs"}, "--ohlao-rehydrate")
		if !strings.Contains(got, `"/opt/Node Dir/node"`) || !strings.Contains(got, `"/home/test user/rehydrate_hook.mjs"`) {
			t.Fatalf("unexpected POSIX command: %s", got)
		}
		return
	}

	nodeBin := findNode()
	if nodeBin == "" {
		t.Skip("node runtime not found")
	}

	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go compiler not in PATH")
	}
	hostGoCache := ""
	if gcOut, gcErr := hiddenCmd(goBin, "env", "GOCACHE").Output(); gcErr == nil {
		hostGoCache = strings.TrimSpace(string(gcOut))
	}

	baseTmp := t.TempDir()
	unicodeRoot := filepath.Join(baseTmp, "Test User 中文用户")
	t.Setenv("USERPROFILE", unicodeRoot)
	t.Setenv("HOME", unicodeRoot)
	t.Setenv("APPDATA", filepath.Join(unicodeRoot, "AppData", "Roaming"))
	t.Setenv("AG_APPDATA", filepath.Join(unicodeRoot, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(unicodeRoot, ".config"))
	t.Setenv("LOCALAPPDATA", filepath.Join(unicodeRoot, "AppData", "Local"))
	t.Setenv("CODEX_HOME", filepath.Join(unicodeRoot, "Codex 配置目录"))
	t.Setenv("DSH_HOME", filepath.Join(unicodeRoot, "DSH 配置目录"))
	if hostGoCache != "" {
		t.Setenv("GOCACHE", hostGoCache)
	}

	// 准备含空格+中文目录的真实编译客户端程序（验证同目录 ohlao.exe 优先，及 GUI 版 -H=windowsgui 在 Git Bash 下管道读取）
	binDir := filepath.Join(unicodeRoot, "OHLAO 客户端目录")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}

	stubSrc := filepath.Join(baseTmp, "statusline_stub.go")
	stubCode := `package main
import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"
)
func main() {
	fi, err := os.Stdin.Stat()
	var raw []byte
	if err == nil && (fi.Mode()&os.ModeCharDevice) == 0 {
		ch := make(chan []byte, 1)
		go func() { b, _ := io.ReadAll(io.LimitReader(os.Stdin, 65536)); ch <- b }()
		select {
		case raw = <-ch:
		case <-time.After(250 * time.Millisecond):
		}
	}
	var in struct {
		Model struct { DisplayName string ` + "`json:\"display_name\"`" + ` } ` + "`json:\"model\"`" + `
		ContextWindow struct { UsedPct *float64 ` + "`json:\"used_percentage\"`" + ` } ` + "`json:\"context_window\"`" + `
		Cost struct { Total *float64 ` + "`json:\"total_cost_usd\"`" + ` } ` + "`json:\"cost\"`" + `
	}
	if t := bytes.TrimSpace(raw); len(t) > 0 && t[0] == '{' {
		_ = json.Unmarshal(t, &in)
	}
	pct := 0.0
	if in.ContextWindow.UsedPct != nil { pct = *in.ContextWindow.UsedPct }
	cost := 0.0
	if in.Cost.Total != nil { cost = *in.Cost.Total }
	fmt.Printf("⚡ OHLAO · 主力组 · %s · Ctx %.0f%% · 会话 $%.2f\n", in.Model.DisplayName, pct, cost)
}
`
	if err := os.WriteFile(stubSrc, []byte(stubCode), 0o600); err != nil {
		t.Fatal(err)
	}

	guiExe := filepath.Join(binDir, "OHLAO 助手.exe")
	cliExe := filepath.Join(binDir, "ohlao.exe")
	buildStub := func(outExe string, extraArgs ...string) {
		t.Helper()
		bArgs := append([]string{"build"}, extraArgs...)
		bArgs = append(bArgs, "-o", outExe, stubSrc)
		bc := hiddenCmd(goBin, bArgs...)
		bc.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := bc.CombinedOutput(); err != nil {
			t.Fatalf("build %s failed: %v\n%s", outExe, err, string(out))
		}
	}
	buildStub(guiExe, "-ldflags", "-H=windowsgui")

	origResolver := statuslineExeResolver
	defer func() { statuslineExeResolver = origResolver }()
	statuslineExeResolver = func() (string, error) { return guiExe, nil }

	// 1. 尚无同目录 ohlao.exe 时（单文件绿色版 OHLAO 助手.exe），先验证 Git Bash / PowerShell / cmd 均可完整拿到 stdin 指标
	t.Setenv("PATH", filepath.Dir(nodeBin)+string(os.PathListSeparator)+`C:\Windows\System32;C:\Windows;C:\Windows\System32\Wbem;C:\Windows\System32\WindowsPowerShell\v1.0`)
	guiStatusCmd := buildClaudeStatuslineCommand()
	if !strings.Contains(guiStatusCmd, "OHLAO 助手.exe") {
		t.Fatalf("expected fallback to GUI exe when ohlao.exe absent, got: %s", guiStatusCmd)
	}

	// 2. 生成同目录 ohlao.exe 后，resolveOhlaoCLIExePath 必须优先命中同目录 ohlao.exe
	buildStub(cliExe)
	preferredStatusCmd := buildClaudeStatuslineCommand()
	if !strings.Contains(preferredStatusCmd, "ohlao.exe") || strings.Contains(preferredStatusCmd, "OHLAO 助手.exe") {
		t.Fatalf("expected sibling ohlao.exe preferred over GUI exe, got: %s", preferredStatusCmd)
	}

	// 准备含空格+中文目录的 Node 副本（软链/拷贝）与脚本，验证 4 种 Shell 下 0 报错执行
	customNodeDir := filepath.Join(unicodeRoot, "Node Runtime 目录")
	if err := os.MkdirAll(customNodeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	spacedNode := filepath.Join(customNodeDir, "node.exe")
	if err := os.Link(nodeBin, spacedNode); err != nil {
		if cerr := copyFile(nodeBin, spacedNode); cerr != nil {
			t.Fatalf("prepare spaced node binary: %v", cerr)
		}
	}
	t.Setenv("AG_NODE_DIR", customNodeDir)

	scriptPath, err := ensureRehydrateRuntimeScript()
	if err != nil {
		t.Fatal(err)
	}
	if err := applyClaudeRehydrateHook(true, scriptPath); err != nil {
		t.Fatal(err)
	}
	if err := applyCodexRehydrate(true, scriptPath); err != nil {
		t.Fatal(err)
	}
	if err := applyDSHRehydrate(true, scriptPath); err != nil {
		t.Fatal(err)
	}

	workDir := filepath.Join(unicodeRoot, "我的项目 Workspace")
	_ = os.MkdirAll(workDir, 0o755)
	transcript := filepath.Join(unicodeRoot, "compact_sess.jsonl")
	_ = os.WriteFile(transcript, []byte(
		`{"type":"user","cwd":`+jsonQuote(workDir)+`,"message":{"content":"测试空格中文路径多 Shell 兼容"}}`+"\n"+
			`{"type":"system","subtype":"compact_boundary"}`+"\n",
	), 0o600)

	hookCmd := buildClaudeRehydrateCommand(spacedNode, scriptPath)
	codexBlockCmd := extractMarkdownBacktickCmd(readFileString(codexAgentsRulesPath()))
	dshBlockCmd := extractMarkdownBacktickCmd(readFileString(dshPromptInjectPath()))
	if codexBlockCmd == "" || dshBlockCmd == "" {
		t.Fatalf("failed to extract backtick command from AGENTS.md (%q) or prompt-inject.md (%q)", codexBlockCmd, dshBlockCmd)
	}

	type shellRunner struct {
		name  string
		build func(cmdStr string) *exec.Cmd
	}
	shells := []shellRunner{
		{
			name: "cmd /c (raw)",
			build: func(cmdStr string) *exec.Cmd {
				c := hiddenCmd("cmd.exe")
				setRawCmdLineOnWindows(c, `cmd.exe /c `+cmdStr)
				return c
			},
		},
		{
			name: "cmd /d /s /c (exec)",
			build: func(cmdStr string) *exec.Cmd {
				c := hiddenCmd("cmd.exe")
				setRawCmdLineOnWindows(c, `cmd.exe /d /s /c "`+cmdStr+`"`)
				return c
			},
		},
		{
			name: "powershell -NoProfile -Command",
			build: func(cmdStr string) *exec.Cmd {
				return hiddenCmd("powershell.exe", "-NoProfile", "-Command", cmdStr)
			},
		},
	}
	if gitBash := `C:\Program Files\Git\bin\bash.exe`; exists(gitBash) {
		shells = append(shells, shellRunner{
			name: "git-bash -c",
			build: func(cmdStr string) *exec.Cmd {
				return hiddenCmd(gitBash, "-c", cmdStr)
			},
		})
	}

	hookStdin, _ := json.Marshal(map[string]any{
		"session_id":      "sp-01",
		"transcript_path": transcript,
		"cwd":             workDir,
		"hook_event_name": "SessionStart",
		"trigger":         "compact",
	})
	statusStdin := []byte(`{"model":{"display_name":"Opus 4.6"},"context_window":{"used_percentage":73},"cost":{"total_cost_usd":2.5}}`)

	for _, sh := range shells {
		// a) Claude Rehydrate Hook 命令
		cHook := sh.build(hookCmd)
		cHook.Dir = workDir
		cHook.Stdin = bytes.NewReader(hookStdin)
		var hOut, hErr bytes.Buffer
		cHook.Stdout = &hOut
		cHook.Stderr = &hErr
		if err := cHook.Run(); err != nil || strings.TrimSpace(hErr.String()) != "" {
			t.Fatalf("[%s] hookCmd failed: err=%v stderr=%q stdout=%q\ncmd=%s", sh.name, err, hErr.String(), hOut.String(), hookCmd)
		}
		if !strings.Contains(hOut.String(), "测试空格中文路径多 Shell 兼容") {
			t.Fatalf("[%s] hookCmd missing expected timeline output: %q", sh.name, hOut.String())
		}

		// b) Statusline 命令（同时验证单文件 GUI 版与优先选用的 ohlao.exe 版在各 Shell 下均不丢 stdin）
		for _, sCmd := range []string{guiStatusCmd, preferredStatusCmd} {
			cSt := sh.build(sCmd)
			cSt.Dir = workDir
			cSt.Stdin = bytes.NewReader(statusStdin)
			var sOut, sErr bytes.Buffer
			cSt.Stdout = &sOut
			cSt.Stderr = &sErr
			if err := cSt.Run(); err != nil || strings.TrimSpace(sErr.String()) != "" {
				t.Fatalf("[%s] statusCmd failed: err=%v stderr=%q out=%q\ncmd=%s", sh.name, err, sErr.String(), sOut.String(), sCmd)
			}
			gotLine := sOut.String()
			if !strings.Contains(gotLine, "Opus 4.6") || !strings.Contains(gotLine, "Ctx 73%") || !strings.Contains(gotLine, "会话 $2.50") {
				t.Fatalf("[%s] statusCmd lost stdin metrics: got %q (cmd=%s)", sh.name, gotLine, sCmd)
			}
		}

		// c) Codex AGENTS.md 与 DSH prompt-inject.md 指引命令在 PowerShell / cmd / bash 下均 0 报错退出
		for _, mdCmd := range []string{codexBlockCmd, dshBlockCmd} {
			cMd := sh.build(mdCmd)
			cMd.Dir = workDir
			var mOut, mErr bytes.Buffer
			cMd.Stdout = &mOut
			cMd.Stderr = &mErr
			if err := cMd.Run(); err != nil || strings.TrimSpace(mErr.String()) != "" {
				t.Fatalf("[%s] markdown rehydrate command failed: err=%v stderr=%q\ncmd=%s", sh.name, err, mErr.String(), mdCmd)
			}
		}
	}
}

func TestRehydrateConcurrentSettingsRace(t *testing.T) {
	_ = setupRehydrateTestEnv(t)

	// 先测试空内存 cfg 冷启动局部磁盘回退（验证不触发对全局 cfg 的无锁写竞态）
	setMu.Lock()
	cfg = settings{}
	setMu.Unlock()

	origFetcher := statuslineBillingFetcher
	statuslineBillingFetcher = func(ep, key string) billingSummary {
		return billingSummary{OK: true, Primary: "余额 $10.00", CacheHitRate: 90, HasCacheStat: true}
	}
	defer func() { statuslineBillingFetcher = origFetcher }()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				setMu.Lock()
				if j%2 == 0 {
					cfg.Endpoint = "https://api.ohlaoai.com"
					cfg.CurrentID = "k1"
					cfg.Keys = []keyEntry{{ID: "k1", Label: "并发组", Key: "sk-" + "race-" + "12345678"}}
				} else {
					cfg = settings{}
				}
				setMu.Unlock()
			}
		}(i)
		go func() {
			defer wg.Done()
			for j := 0; j < 15; j++ {
				_ = peekStatuslinePreviewCache()
				_ = renderStatuslineFromStdin([]byte(`{"context_window":{"used_percentage":35}}`), false)
			}
		}()
	}
	wg.Wait()
}

func TestRehydrateStatuslineDIYStylesModulesAndFastGit(t *testing.T) {
	tmp := setupRehydrateTestEnv(t)

	mockDIYKey := "sk-" + "diy-" + "87654321"
	setMu.Lock()
	cfg.Endpoint = "https://api.ohlaoai.com"
	cfg.Endpoints = []string{"https://api.ohlaoai.com"}
	cfg.CurrentID = "k-diy"
	cfg.Keys = []keyEntry{
		{ID: "k-diy", Label: "极客组", Key: mockDIYKey},
	}
	setMu.Unlock()

	origFetcher := statuslineBillingFetcher
	statuslineBillingFetcher = func(ep, key string) billingSummary {
		return billingSummary{
			OK:           true,
			PlanName:     "旗舰卡",
			Primary:      "余额 $99.00",
			CacheHitRate: 95.0,
			HasCacheStat: true,
		}
	}
	defer func() { statuslineBillingFetcher = origFetcher }()

	// 1. 构造模拟常规 Git 仓库 (.git/HEAD) 与子目录，以及 Git Worktree (.git 文件)
	repoDir := filepath.Join(tmp, "mock-repo")
	subDir := filepath.Join(repoDir, "pkg", "core")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/feat/diy-studio\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if gotBranch := readGitBranchFast(subDir); gotBranch != "feat/diy-studio" {
		t.Fatalf("expected branch feat/diy-studio from subdir, got %q", gotBranch)
	}

	wtGitDir := filepath.Join(tmp, "git-worktrees", "wt1")
	wtWorkDir := filepath.Join(tmp, "wt-checkout")
	_ = os.MkdirAll(wtGitDir, 0o755)
	_ = os.MkdirAll(wtWorkDir, 0o755)
	_ = os.WriteFile(filepath.Join(wtGitDir, "HEAD"), []byte("ref: refs/heads/release/v2.2\n"), 0o600)
	_ = os.WriteFile(filepath.Join(wtWorkDir, ".git"), []byte("gitdir: "+wtGitDir+"\n"), 0o600)
	if gotWT := readGitBranchFast(wtWorkDir); gotWT != "release/v2.2" {
		t.Fatalf("expected worktree branch release/v2.2, got %q", gotWT)
	}

	stdinPayload, _ := json.Marshal(map[string]any{
		"cwd": subDir,
		"model": map[string]any{
			"display_name": "Claude Opus 4.6",
		},
		"context_window": map[string]any{
			"used_percentage": 67.0,
		},
		"cost": map[string]any{
			"total_cost_usd": 1.42,
		},
	})

	// 预热 statusline-cache.json
	_ = renderStatuslineFromStdin(stdinPayload, false)

	// 2. 验证 4 种 DIY 风格（pill / powerline / minimal / neon）及积木模块自由启停
	diyPath := statuslineSkinDIYFilePath()
	writeDIY := func(style string, mods []string, accent string) {
		t.Helper()
		m := map[string]any{
			"statuslineStyle":   style,
			"statuslineModules": mods,
			"accentOverride":    accent,
		}
		b, _ := json.Marshal(m)
		if err := atomicWriteFile(diyPath, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	brandUpper := strings.ToUpper(cliBinaryName)
	brandLower := strings.ToLower(cliBinaryName)

	// (a) powerline + 全模块（验证 ▸ 分隔、 ANSI 块、███████░░░ 67% 进度条、⎇ feat/diy-studio）
	writeDIY("powerline", []string{"brand", "group", "cache", "balance", "model", "ctxbar", "git", "cost"}, "#FF6B6B")
	plPlain := renderStatuslineFromStdin(stdinPayload, false)
	plANSI := renderStatuslineFromStdin(stdinPayload, true)
	for _, want := range []string{"⚡ " + brandUpper, "▸", "极客组", "缓存 95%", "余额 $99.00", "Claude Opus 4.6", "Ctx ███████░░░ 67%", "⎇ feat/diy-studio", "会话 $1.42"} {
		if !strings.Contains(plPlain, want) {
			t.Fatalf("powerline plain missing %q in %q", want, plPlain)
		}
	}
	if !strings.Contains(plANSI, "") || !strings.Contains(plANSI, "48;2;255;107;107") {
		t.Fatalf("powerline ANSI missing glyph or custom accent RGB: %q", plANSI)
	}

	// (b) minimal + 仅保留 [brand, git, ctxbar]（验证未勾选的 group/cache/balance/model/cost 绝不出现）
	writeDIY("minimal", []string{"brand", "git", "ctxbar"}, "")
	minPlain := renderStatuslineFromStdin(stdinPayload, false)
	for _, want := range []string{brandLower + " | git:feat/diy-studio | ctx ███████░░░ 67%"} {
		if minPlain != want {
			t.Fatalf("minimal selective modules mismatch:\ngot:  %q\nwant: %q", minPlain, want)
		}
	}
	for _, unwanted := range []string{"极客组", "缓存", "余额", "Opus", "会话"} {
		if strings.Contains(minPlain, unwanted) {
			t.Fatalf("disabled module %q unexpectedly rendered in %q", unwanted, minPlain)
		}
	}

	// (c) neon 风格 + GET /api/hooks/state 实时预览联动验证
	writeDIY("neon", []string{"brand", "group", "ctxbar", "git"}, "")
	neonANSI := renderStatuslineFromStdin(stdinPayload, true)
	if !strings.Contains(neonANSI, "✦ "+brandUpper) || !strings.Contains(neonANSI, "»") || !strings.Contains(neonANSI, "38;2;0;245;212") {
		t.Fatalf("neon ANSI missing expected styling: %q", neonANSI)
	}

	rec := httptest.NewRecorder()
	apiHooksState(rec, httptest.NewRequest(http.MethodGet, "/api/hooks/state", nil))
	var stateResp hooksStateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &stateResp); err != nil {
		t.Fatal(err)
	}
	if stateResp.Statusline.Style != "neon" {
		t.Fatalf("expected hooks state style=neon, got %q", stateResp.Statusline.Style)
	}
	if !strings.Contains(stateResp.Statusline.Preview, "✦ "+brandUpper+" » 极客组 » Ctx ████░░░░░░ 42% » ⎇ ") {
		t.Fatalf("expected GET /api/hooks/state preview to reflect DIY neon + modules, got %q", stateResp.Statusline.Preview)
	}
	if strings.Contains(stateResp.Statusline.Preview, "缓存") || strings.Contains(strings.ToLower(stateResp.Statusline.Preview), "sk-") {
		t.Fatalf("unexpected disabled module or key leak in preview: %q", stateResp.Statusline.Preview)
	}

	// (d) pill DIY 风格验证
	writeDIY("pill", []string{"brand", "balance", "ctxbar"}, "#3B82F6")
	pillPlain := renderStatuslineFromStdin(stdinPayload, false)
	if !strings.Contains(pillPlain, "[⚡ "+brandUpper+"] · 余额 $99.00 · Ctx ███████░░░ 67%") {
		t.Fatalf("unexpected DIY pill output: %q", pillPlain)
	}

	// 3. 严苛性能校验：命中缓存 + 读取 skin-diy.json + 读取 .git/HEAD 单次平均耗时必须远小于 10ms
	const runs = 40
	t0 := time.Now()
	for i := 0; i < runs; i++ {
		_ = renderStatuslineFromStdin(stdinPayload, true)
	}
	avg := time.Since(t0) / runs
	if avg >= 10*time.Millisecond {
		t.Fatalf("statusline DIY render exceeded 10ms budget: avg=%v", avg)
	}

	// 4. 并发读写 skin-diy.json 与 apiHooksState / renderStatuslineFromStdin (-race 0 泄漏/0 竞态)
	var wg sync.WaitGroup
	styles := []string{"pill", "powerline", "minimal", "neon"}
	for i := 0; i < 6; i++ {
		wg.Add(2)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 15; j++ {
				st := styles[(id+j)%len(styles)]
				b, _ := json.Marshal(map[string]any{
					"statuslineStyle":   st,
					"statuslineModules": []string{"brand", "group", "ctxbar", "git"},
				})
				_ = atomicWriteFile(diyPath, b, 0o600)
			}
		}(i)
		go func() {
			defer wg.Done()
			for j := 0; j < 15; j++ {
				out := renderStatuslineFromStdin(stdinPayload, true)
				if strings.Contains(strings.ToLower(out), "sk-") {
					t.Errorf("key leak in statusline: %s", out)
				}
				w := httptest.NewRecorder()
				apiHooksState(w, httptest.NewRequest(http.MethodGet, "/api/hooks/state", nil))
			}
		}()
	}
	wg.Wait()
}
