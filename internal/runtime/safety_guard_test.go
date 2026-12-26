package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuardSixRulesAllowlistToggleDryRunAndCLI(t *testing.T) {
	resetTestState(t)
	tmpHome := t.TempDir()
	tmpAppData := filepath.Join(tmpHome, "AppData")
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, ".codex"))

	// 预置用户配置以验证无损挂卸
	_ = os.MkdirAll(filepath.Join(tmpHome, ".claude"), 0o700)
	_ = os.WriteFile(filepath.Join(tmpHome, ".claude", "settings.json"), []byte(`{"theme":"dark","keepField":true}`), 0o600)
	_ = os.MkdirAll(filepath.Join(tmpHome, ".codex"), 0o700)
	_ = os.WriteFile(filepath.Join(tmpHome, ".codex", "AGENTS.md"), []byte("# Keep Codex User Rule\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(tmpHome, ".gemini"), 0o700)
	_ = os.WriteFile(filepath.Join(tmpHome, ".gemini", "GEMINI.md"), []byte("# Keep Gemini User Rule\n"), 0o600)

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

	// 1. 6 条内置高危规则全部精准拦截
	blockedCases := []struct {
		cmd    string
		ruleID string
	}{
		{"rm -rf /", "rm-root-or-home"},
		{"rm -rf ~", "rm-root-or-home"},
		{"Remove-Item -Recurse -Force C:\\", "rm-root-or-home"},
		{"git push --force origin main", "git-force-push"},
		{"git push -f origin dev", "git-force-push"},
		{"git reset --hard HEAD~1", "git-hard-reset"},
		{"git clean -fdx", "git-hard-reset"},
		{"psql -c 'DROP DATABASE prod;'", "sql-drop-truncate"},
		{"mysql -e 'TRUNCATE TABLE users'", "sql-drop-truncate"},
		{"dd if=/dev/zero of=/dev/sda", "disk-format-wipe"},
		{"mkfs.ext4 /dev/sdb1", "disk-format-wipe"},
		{"chmod -R 777 /", "chmod-root-777"},
	}
	for _, tc := range blockedCases {
		w := postJSON("/api/guard/test", map[string]any{"command": tc.cmd})
		if w.Code != http.StatusOK {
			t.Fatalf("guard test HTTP error: %d %s", w.Code, w.Body.String())
		}
		var out struct {
			OK      bool   `json:"ok"`
			Blocked bool   `json:"blocked"`
			RuleID  string `json:"ruleId"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || !out.OK || !out.Blocked || out.RuleID != tc.ruleID {
			t.Fatalf("expected %q blocked by %s, got err=%v out=%+v", tc.cmd, tc.ruleID, err, out)
		}
	}

	// 2. 正常命令全部放行
	for _, safeCmd := range []string{"git status", "npm run build", "rm -rf ./dist/tmp", "go test ./..."} {
		w := postJSON("/api/guard/test", map[string]any{"command": safeCmd})
		var out struct {
			Blocked bool `json:"blocked"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if out.Blocked {
			t.Fatalf("safe command %q unexpectedly blocked", safeCmd)
		}
	}

	// 3. 白名单放行与规则禁用生效
	if wCfg := postJSON("/api/guard/config", map[string]any{
		"disabledRuleIds": []string{"chmod-root-777"},
		"allowlist":       []string{"git push --force origin feature/sandbox"},
	}); wCfg.Code != http.StatusOK {
		t.Fatalf("guard config failed: %d %s", wCfg.Code, wCfg.Body.String())
	}
	wAllow := postJSON("/api/guard/test", map[string]any{"command": "git push --force origin feature/sandbox"})
	if !strings.Contains(wAllow.Body.String(), `"blocked":false`) {
		t.Fatalf("expected allowlisted command allowed, got %s", wAllow.Body.String())
	}
	wDis := postJSON("/api/guard/test", map[string]any{"command": "chmod -R 777 /"})
	if !strings.Contains(wDis.Body.String(), `"blocked":false`) {
		t.Fatalf("expected disabled rule allowed, got %s", wDis.Body.String())
	}

	// 4. CLI `ohlao guard --check` 拦截返回 exit code 2 并脱敏落盘（绝不落盘明文密钥）
	secretTok := "sk-guard-secret-" + strings.Repeat("8", 14)
	if rc := cliGuard([]string{"--check", "git reset --hard && echo " + secretTok}); rc != 2 {
		t.Fatalf("expected cliGuard exit code 2, got %d", rc)
	}
	evRaw := readFileString(safetyGuardEventsPath())
	if strings.Contains(evRaw, secretTok) || !strings.Contains(evRaw, "git-hard-reset") {
		t.Fatalf("expected redacted guard event log, got:\n%s", evRaw)
	}
	if rcSafe := cliGuard([]string{"--check", "git status"}); rcSafe != 0 {
		t.Fatalf("expected safe cliGuard exit code 0, got %d", rcSafe)
	}

	// 5. 三端无损挂卸（Claude PreToolUse + Codex AGENTS.md + Gemini GEMINI.md）
	if wOn := postJSON("/api/guard/toggle", map[string]any{"target": "all", "enabled": true}); wOn.Code != http.StatusOK {
		t.Fatalf("guard toggle on failed: %d %s", wOn.Code, wOn.Body.String())
	}
	wSt := getAPI("/api/guard/state")
	if wSt.Code != http.StatusOK || !strings.Contains(wSt.Body.String(), `"claude":true`) || !strings.Contains(wSt.Body.String(), `"codex":true`) || !strings.Contains(wSt.Body.String(), `"gemini":true`) {
		t.Fatalf("expected all 3 clients enabled in /api/guard/state, got %d %s", wSt.Code, wSt.Body.String())
	}
	if !strings.Contains(readFileString(filepath.Join(tmpHome, ".claude", "settings.json")), `"keepField": true`) {
		t.Fatalf("claude settings.json lost keepField")
	}
	if !strings.Contains(readFileString(filepath.Join(tmpHome, ".codex", "AGENTS.md")), "# Keep Codex User Rule") {
		t.Fatalf("codex AGENTS.md lost user rule")
	}
	if !strings.Contains(readFileString(filepath.Join(tmpHome, ".gemini", "GEMINI.md")), "# Keep Gemini User Rule") {
		t.Fatalf("gemini GEMINI.md lost user rule")
	}
	if wOff := postJSON("/api/guard/toggle", map[string]any{"target": "all", "enabled": false}); wOff.Code != http.StatusOK {
		t.Fatalf("guard toggle off failed: %d %s", wOff.Code, wOff.Body.String())
	}
	if strings.Contains(readFileString(filepath.Join(tmpHome, ".codex", "AGENTS.md")), safetyGuardMarkerStart) || !strings.Contains(readFileString(filepath.Join(tmpHome, ".codex", "AGENTS.md")), "# Keep Codex User Rule") {
		t.Fatalf("codex AGENTS.md cleanup failed")
	}
}

func TestStatuslineHUDThemesCtxBarAndInsightsExportMarkdownRedaction(t *testing.T) {
	resetTestState(t)
	tmpHome := t.TempDir()
	tmpAppData := filepath.Join(tmpHome, "AppData")
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("AG_APPDATA", tmpAppData)
	t.Setenv("APPDATA", tmpAppData)

	// 1. 测试 4 套 HUD 配色主题、10 格水位进度条与 .git/HEAD 无子进程分支读取
	fakeRepo := filepath.Join(tmpHome, "demo-repo")
	_ = os.MkdirAll(filepath.Join(fakeRepo, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(fakeRepo, ".git", "HEAD"), []byte("ref: refs/heads/feat/hud-v3\n"), 0o644)

	pct := 72.0
	in := claudeStatuslineStdin{Cwd: fakeRepo}
	in.ContextWindow.UsedPercentage = &pct
	in.Model.DisplayName = "Opus 4.6"
	cache := statuslineCacheData{
		KeyLabel: "主力组",
		Billing:  billingSummary{OK: true, Primary: "$12.50", HasCacheStat: true, CacheHitRate: 88},
	}
	for _, theme := range []string{"obsidian", "nord", "amber", "mono"} {
		diy := statuslineDIYPrefs{
			Configured: true,
			Style:      "pill",
			Theme:      theme,
			Modules:    []string{"brand", "model", "ctxbar", "git", "cache"},
		}
		plain := formatStatuslineWithDIY(cache, in, diy, false, false)
		ansi := formatStatuslineWithDIY(cache, in, diy, true, false)
		if !strings.Contains(plain, "feat/hud-v3") || !strings.Contains(plain, "72%") || !strings.Contains(plain, "█") {
			t.Fatalf("theme %s missing git branch or 10-cell ctx bar: %q", theme, plain)
		}
		if !strings.Contains(ansi, "\x1b[") {
			t.Fatalf("theme %s expected ANSI escape codes", theme)
		}
	}

	// 2. 测试会话 Markdown 导出与密钥脱敏
	fakeSecret := "sk-export-secret-" + strings.Repeat("7", 14)
	detail := map[string]any{
		"title":  "修复 SSRF 漏洞 " + fakeSecret,
		"source": "claude",
		"model":  "claude-opus-4-6",
		"cwd":    "/workspace/app",
		"summary": map[string]any{
			"totalTokens":  12500.0,
			"cacheHitRate": 91.5,
		},
		"turns": []any{
			map[string]any{
				"model":            "claude-opus-4-6",
				"cacheHitRate":     91.5,
				"userPrompt":       "请检查密钥 " + fakeSecret,
				"assistantSummary": "已完成安全审计",
				"tools":            []any{"read_file", map[string]any{"name": "edit_file"}},
			},
		},
	}
	filename, md := formatSessionDetailAsMarkdown(detail, "claude", "sess-123")
	if !strings.HasSuffix(filename, ".md") || strings.Contains(md, fakeSecret) || !strings.Contains(md, "sk-***") || !strings.Contains(md, "read_file") {
		t.Fatalf("unexpected markdown export: file=%q md=\n%s", filename, md)
	}

	// 非法路径穿越 ID 必须返回 400
	secured := withSecurity("127.0.0.1:0", buildMux())
	reqBad := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/insights/export-md?source=claude&id=..%2Fetc", nil)
	reqBad.Host = "127.0.0.1:0"
	reqBad.Header.Set("X-AG-Token", sessionToken)
	wBad := httptest.NewRecorder()
	secured.ServeHTTP(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal session id, got %d %s", wBad.Code, wBad.Body.String())
	}
}
