package runtime

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/features/cockpit"
)

func TestDoctorHealAllFiveCategoriesPreviewApplyAndUndo(t *testing.T) {
	tmp := setupCockpitTestEnv(t)

	// 1. 构造沙箱用户级环境变量存储（绝不触碰真实 Windows HKCU\Environment）
	var envMu sync.Mutex
	fakeUserEnv := map[string]string{}
	doctorHealMu.Lock()
	origEnvOverride := cockpit.DoctorEnvOverride
	cockpit.DoctorEnvOverride = &doctorUserEnvProvider{
		Get: func(name string) (string, bool) {
			envMu.Lock()
			defer envMu.Unlock()
			for k, v := range fakeUserEnv {
				if strings.EqualFold(k, name) {
					return v, true
				}
			}
			return "", false
		},
		Delete: func(name string) error {
			envMu.Lock()
			defer envMu.Unlock()
			for k := range fakeUserEnv {
				if strings.EqualFold(k, name) {
					delete(fakeUserEnv, k)
				}
			}
			return nil
		},
		Set: func(name, val string) error {
			envMu.Lock()
			defer envMu.Unlock()
			fakeUserEnv[name] = val
			return nil
		},
	}
	doctorHealMu.Unlock()
	defer func() {
		doctorHealMu.Lock()
		cockpit.DoctorEnvOverride = origEnvOverride
		doctorHealMu.Unlock()
	}()

	// 分配一个立即关闭的本地端口模拟「本机死代理」，同时保留一个真实监听端口验证不会误杀活代理
	deadLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := deadLn.Addr().String()
	_ = deadLn.Close()

	liveLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer liveLn.Close()
	liveAddr := liveLn.Addr().String()

	secretAntKey := "sk-ant-conflict-secret-99999999"
	envMu.Lock()
	fakeUserEnv["OPENAI_BASE_URL"] = "https://legacy-relay.invalid/v1"
	fakeUserEnv["ANTHROPIC_API_KEY"] = secretAntKey
	fakeUserEnv["HTTPS_PROXY"] = "http://" + deadAddr
	fakeUserEnv["ALL_PROXY"] = "http://" + liveAddr // 存活代理不应被误报
	envMu.Unlock()

	// 3. 构造带 UTF-8 BOM 与尾随逗号的客户端 JSON 配置文件
	geminiSetPath := filepath.Join(tmp, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(geminiSetPath), 0o755); err != nil {
		t.Fatal(err)
	}
	brokenJSONWithBOM := append([]byte{0xEF, 0xBB, 0xBF}, []byte("{\n  \"theme\": \"Default\",\n  \"security\": {\n    \"selectedType\": \"gemini-api-key\",\n  },\n}\n")...)
	if err := os.WriteFile(geminiSetPath, brokenJSONWithBOM, 0o600); err != nil {
		t.Fatal(err)
	}

	// 4. 构造缺少 UTF-8 保护的 PowerShell Profile
	psProfilePath := filepath.Join(tmp, "Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1")
	t.Setenv("AG_PS_PROFILE_PATH", psProfilePath)
	origPSContent := "Set-Alias ll Get-ChildItem\r\n"
	if err := os.MkdirAll(filepath.Dir(psProfilePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(psProfilePath, []byte(origPSContent), 0o600); err != nil {
		t.Fatal(err)
	}

	// 5. 构造指向已删除旧路径的 Claude / Codex Rehydrate Hook 与 StatusLine（并保留第三方 Hook）
	claudePath := filepath.Join(tmp, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(claudePath), 0o755); err != nil {
		t.Fatal(err)
	}
	origClaudeJSON := `{
  "statusLine": {
    "type": "command",
    "command": "powershell.exe -NoProfile -NonInteractive -Command \"& 'C:/NonExistentOldDir/ohlao.exe' statusline\""
  },
  "hooks": {
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [{ "type": "command", "command": "echo keep-third-party" }]
      },
      {
        "matcher": "compact",
        "hooks": [{ "type": "command", "command": "powershell.exe -NoProfile -NonInteractive -Command \"& 'C:/NonExistentOldDir/node.exe' 'C:/NonExistentOldDir/rehydrate_hook.mjs' --ohlao-rehydrate\"" }]
      }
    ]
  }
}`
	if err := os.WriteFile(claudePath, []byte(origClaudeJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	codexAgentsPath := filepath.Join(tmp, ".codex", "AGENTS.md")
	if err := os.MkdirAll(filepath.Dir(codexAgentsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	origCodexAgents := "# User Codex note\n\n" + rehydrateMarkerStart + "\nrun `'C:/NonExistentOldDir/node.exe' 'C:/NonExistentOldDir/rehydrate_hook.mjs'`\n" + rehydrateMarkerEnd + "\n"
	if err := os.WriteFile(codexAgentsPath, []byte(origCodexAgents), 0o600); err != nil {
		t.Fatal(err)
	}

	// --- Step 1: 预览检查（5 大类别全检出 + 0 明文密钥泄露 + 活代理零误伤） ---
	reqPrev := httptest.NewRequest(http.MethodGet, "/api/doctor/heal/preview", nil)
	recPrev := httptest.NewRecorder()
	apiDoctorHealPreview(recPrev, reqPrev)
	if recPrev.Code != http.StatusOK {
		t.Fatalf("preview failed: %d %s", recPrev.Code, recPrev.Body.String())
	}
	prevBody := recPrev.Body.String()
	if strings.Contains(prevBody, secretAntKey) {
		t.Fatalf("SECURITY VIOLATION: preview leaked plaintext secret!")
	}
	if strings.Contains(prevBody, "ALL_PROXY") {
		t.Fatalf("live proxy ALL_PROXY must not be flagged as dead proxy: %s", prevBody)
	}

	var prevOut struct {
		OK     bool              `json:"ok"`
		Count  int               `json:"count"`
		Issues []doctorHealIssue `json:"issues"`
	}
	if err := json.Unmarshal(recPrev.Body.Bytes(), &prevOut); err != nil || !prevOut.OK {
		t.Fatalf("decode preview failed: %v", err)
	}
	seenCats := map[doctorHealCategory]bool{}
	for _, iss := range prevOut.Issues {
		seenCats[iss.Category] = true
	}
	for _, wantCat := range []doctorHealCategory{
		healCatEnvConflict, healCatDeadProxy, healCatJSONSyntaxBOM, healCatPSUTF8Guard, healCatStaleHook,
	} {
		if !seenCats[wantCat] {
			t.Fatalf("expected category %s detected, got issues: %+v", wantCat, prevOut.Issues)
		}
	}

	// CLI --dry-run --json 入口同样返回 0 且无副作用
	if code := runDoctorFixCLI(true, true); code != 0 {
		t.Fatalf("expected runDoctorFixCLI(dryRun=true) exit 0, got %d", code)
	}

	// --- Step 2: 一键应用自愈（全部修复 + 磁盘备份零明文密钥 + PowerShell 幂等） ---
	reqApply := httptest.NewRequest(http.MethodPost, "/api/doctor/heal/apply", bytes.NewBufferString(`{}`))
	recApply := httptest.NewRecorder()
	apiDoctorHealApply(recApply, reqApply)
	if recApply.Code != http.StatusOK {
		t.Fatalf("apply heal failed: %d %s", recApply.Code, recApply.Body.String())
	}
	var applyOut struct {
		OK         bool              `json:"ok"`
		FixedCount int               `json:"fixedCount"`
		UndoToken  string            `json:"undoToken"`
		Remaining  []doctorHealIssue `json:"remaining"`
	}
	if err := json.Unmarshal(recApply.Body.Bytes(), &applyOut); err != nil || !applyOut.OK || applyOut.UndoToken == "" {
		t.Fatalf("unexpected apply response: %s", recApply.Body.String())
	}
	if len(applyOut.Remaining) != 0 {
		t.Fatalf("expected 0 remaining issues after apply, got: %+v", applyOut.Remaining)
	}

	// 核查磁盘上的自愈备份 manifest 绝不含明文 ANTHROPIC_API_KEY
	manifestDisk := readFileString(filepath.Join(doctorHealRootDir(), applyOut.UndoToken, "manifest.json"))
	if strings.Contains(manifestDisk, secretAntKey) {
		t.Fatalf("SECURITY VIOLATION: on-disk undo journal stored plaintext secret!")
	}

	// 验证环境变量冲突与死代理已清理，且存活代理仍完好保留
	envMu.Lock()
	_, hasOAI := fakeUserEnv["OPENAI_BASE_URL"]
	_, hasAnt := fakeUserEnv["ANTHROPIC_API_KEY"]
	_, hasDead := fakeUserEnv["HTTPS_PROXY"]
	_, hasLive := fakeUserEnv["ALL_PROXY"]
	envMu.Unlock()
	if hasOAI || hasAnt || hasDead || !hasLive {
		t.Fatalf("unexpected env state after heal: oai=%v ant=%v dead=%v live=%v", hasOAI, hasAnt, hasDead, hasLive)
	}

	// 验证 Gemini settings.json 已去除 BOM 与尾逗号且可通过严格 JSON 解析
	fixedGeminiRaw, _ := os.ReadFile(geminiSetPath)
	if bytes.HasPrefix(fixedGeminiRaw, []byte{0xEF, 0xBB, 0xBF}) || !json.Valid(fixedGeminiRaw) {
		t.Fatalf("expected clean valid JSON without BOM, got: %q", string(fixedGeminiRaw))
	}

	// 验证 PowerShell Profile 保留了用户原有别名并追加了幂等 UTF-8 守护块
	psAfter := readFileString(psProfilePath)
	if !strings.Contains(psAfter, "Set-Alias ll Get-ChildItem") || !hasPowerShellUTF8Protection(psAfter) {
		t.Fatalf("unexpected PowerShell profile after heal:\n%s", psAfter)
	}
	// 再次执行 mergePowerShellUTF8Content 验证幂等不重复追加
	if _, changedAgain := mergePowerShellUTF8Content(psAfter, true); changedAgain {
		t.Fatalf("expected PowerShell UTF-8 block to be idempotent")
	}

	// 验证 Claude 第三方 Hook 完整保留且失效旧路径已清除
	claudeAfter := readFileString(claudePath)
	if !strings.Contains(claudeAfter, "keep-third-party") || strings.Contains(claudeAfter, "NonExistentOldDir") {
		t.Fatalf("expected third-party hook preserved and stale path replaced, got:\n%s", claudeAfter)
	}

	// --- Step 3: 一键撤销（Undo）100% 还原全部 5 类原始状态 ---
	reqUndo := httptest.NewRequest(http.MethodPost, "/api/doctor/heal/undo", bytes.NewBufferString(`{"undoToken":"`+applyOut.UndoToken+`"}`))
	recUndo := httptest.NewRecorder()
	apiDoctorHealUndo(recUndo, reqUndo)
	if recUndo.Code != http.StatusOK {
		t.Fatalf("undo heal failed: %d %s", recUndo.Code, recUndo.Body.String())
	}

	envMu.Lock()
	restOAI := fakeUserEnv["OPENAI_BASE_URL"]
	restAnt := fakeUserEnv["ANTHROPIC_API_KEY"]
	restDead := fakeUserEnv["HTTPS_PROXY"]
	envMu.Unlock()
	if restOAI != "https://legacy-relay.invalid/v1" || restAnt != secretAntKey || restDead != "http://"+deadAddr {
		t.Fatalf("expected all backed-up env vars restored after undo, got oai=%q ant=%q dead=%q", restOAI, restAnt, restDead)
	}

	restGeminiRaw, _ := os.ReadFile(geminiSetPath)
	if !bytes.Equal(restGeminiRaw, brokenJSONWithBOM) {
		t.Fatalf("expected gemini settings.json byte-restored (including BOM) after undo")
	}
	if readFileString(psProfilePath) != origPSContent {
		t.Fatalf("expected PowerShell profile restored to original, got: %q", readFileString(psProfilePath))
	}
	if readFileString(claudePath) != origClaudeJSON || readFileString(codexAgentsPath) != origCodexAgents {
		t.Fatalf("expected Claude & Codex hook files restored byte-for-byte after undo")
	}
}

func TestDoctorHealClaudeStopHookAndWindowsHKCUIsolation(t *testing.T) {
	tmp := setupCockpitTestEnv(t)

	// 1. 验证 Windows HKCU 严格隔离：仅存在于父进程/HKLM (os.Getenv) 而不在 HKCU\Environment 的变量绝不误报、绝不写回 HKCU
	t.Setenv("OPENAI_BASE_URL", "https://parent-shell-or-hklm.invalid/v1")

	var hkcuMu sync.Mutex
	hkcuReg := map[string]string{}
	hkcuWriteCount := 0

	winScopedProv := newWindowsHKCUEnvProvider(
		func(name string) (string, bool) {
			hkcuMu.Lock()
			defer hkcuMu.Unlock()
			v, ok := hkcuReg[name]
			return v, ok
		},
		func(name string) error {
			hkcuMu.Lock()
			delete(hkcuReg, name)
			hkcuMu.Unlock()
			return nil
		},
		func(name, val string) error {
			hkcuMu.Lock()
			hkcuWriteCount++
			hkcuReg[name] = val
			hkcuMu.Unlock()
			return nil
		},
	)

	doctorHealMu.Lock()
	prevOv := cockpit.DoctorEnvOverride
	cockpit.DoctorEnvOverride = &winScopedProv
	doctorHealMu.Unlock()
	defer func() {
		doctorHealMu.Lock()
		cockpit.DoctorEnvOverride = prevOv
		doctorHealMu.Unlock()
	}()

	// 父进程有 OPENAI_BASE_URL 但 HKCU 为空：必须检出 0 项冲突环境变量
	if got := scanEnvConflictHealIssues(winScopedProv); len(got) != 0 {
		t.Fatalf("expected 0 HKCU heal issues when var is only in parent process/HKLM, got: %+v", got)
	}

	// 2. 构造 Claude hooks.Stop (ohlao notify) 指向失效路径 + 保留第三方 Stop Hook，同时在 HKCU 写入一条真实残留变量
	hkcuMu.Lock()
	hkcuReg["GEMINI_API_BASE"] = "https://stale-hkcu-gemini.invalid"
	hkcuMu.Unlock()

	t.Setenv("AG_PS_PROFILE_PATH", filepath.Join(tmp, "ps_ok.ps1"))
	if err := os.WriteFile(filepath.Join(tmp, "ps_ok.ps1"), []byte(buildPowerShellUTF8Block()+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	claudePath := filepath.Join(tmp, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(claudePath), 0o755); err != nil {
		t.Fatal(err)
	}
	origClaudeStop := `{
  "hooks": {
    "Stop": [
      {
        "hooks": [{ "type": "command", "command": "echo third-party-stop-keep" }]
      },
      {
        "hooks": [{ "type": "command", "command": "powershell.exe -NoProfile -NonInteractive -Command \"& 'C:/NonExistentOldDir/ohlao.exe' notify task_done\"" }]
      }
    ]
  }
}`
	if err := os.WriteFile(claudePath, []byte(origClaudeStop), 0o600); err != nil {
		t.Fatal(err)
	}

	issues := scanDoctorHealIssues()
	hasClaudeNotify := false
	hasHKCUGemini := false
	for _, iss := range issues {
		if iss.ID == "stale_rehydrate_hook:claude_notify" {
			hasClaudeNotify = true
		}
		if iss.ID == "env_conflict:GEMINI_API_BASE" {
			hasHKCUGemini = true
		}
		if iss.ID == "env_conflict:OPENAI_BASE_URL" {
			t.Fatalf("non-HKCU OPENAI_BASE_URL must NOT be scanned!")
		}
	}
	if !hasClaudeNotify || !hasHKCUGemini {
		t.Fatalf("expected claude_notify and HKCU GEMINI_API_BASE detected, got: %+v", issues)
	}

	fixed, errs, undoTok, rem := applyDoctorHealIssues(nil, nil)
	if len(errs) != 0 || len(rem) != 0 || len(fixed) != 2 || undoTok == "" {
		t.Fatalf("unexpected apply result: fixed=%d errs=%v rem=%+v", len(fixed), errs, rem)
	}
	afterStop := readFileString(claudePath)
	if !strings.Contains(afterStop, "third-party-stop-keep") || strings.Contains(afterStop, "NonExistentOldDir") {
		t.Fatalf("expected stale Stop hook replaced while preserving third-party Stop hook, got:\n%s", afterStop)
	}

	// Undo 还原：仅把原本就在 HKCU 的 GEMINI_API_BASE 写回 HKCU，绝不把父进程 OPENAI_BASE_URL 写入 HKCU，且还原 Claude settings.json
	if _, uerrs, uerr := undoDoctorHealJournal(undoTok); uerr != nil || len(uerrs) != 0 {
		t.Fatalf("undo failed: err=%v errs=%v", uerr, uerrs)
	}
	hkcuMu.Lock()
	_, pollutedOAI := hkcuReg["OPENAI_BASE_URL"]
	restGem := hkcuReg["GEMINI_API_BASE"]
	writes := hkcuWriteCount
	hkcuMu.Unlock()
	if pollutedOAI || writes != 1 || restGem != "https://stale-hkcu-gemini.invalid" {
		t.Fatalf("unexpected HKCU state after undo: pollutedOAI=%v writes=%d restGem=%q", pollutedOAI, writes, restGem)
	}
	if readFileString(claudePath) != origClaudeStop {
		t.Fatalf("expected Claude Stop JSON restored byte-for-byte")
	}
}
