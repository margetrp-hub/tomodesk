package cockpit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ohlao/tomodesk/internal/core/appctx"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
	"github.com/ohlao/tomodesk/internal/features/platforms"
)

const wizardFakeKey = "sk-wizardfake1234567890abcd"

// setupWizardTestEnv 把 HOME 与各端配置目录指向临时目录，并注入 fake host，
// 使 platforms 真实检测/apply 在沙箱内运行（不触碰真实用户配置）。
func setupWizardTestEnv(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "AppData", "Local"))
	t.Setenv("APPDATA", filepath.Join(tmp, "AppData", "Roaming"))
	t.Setenv("ProgramFiles", filepath.Join(tmp, "ProgramFiles"))
	t.Setenv("ProgramFiles(x86)", filepath.Join(tmp, "ProgramFilesX86"))
	t.Setenv("PATH", filepath.Join(tmp, "mock-bin"))
	t.Setenv("DSH_HOME", filepath.Join(tmp, ".dsh"))
	t.Setenv("CODEX_HOME", filepath.Join(tmp, ".codex"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(tmp, ".pi", "agent"))
	t.Setenv("AG_ZED_CONFIG_DIR", filepath.Join(tmp, ".config", "zed"))
	t.Setenv("NISOO_DATA_DIR", filepath.Join(tmp, "nisoo-data"))
	t.Setenv("AG_CHATBOX_CONFIG", filepath.Join(tmp, "chatbox", "config.json"))
	t.Setenv("AG_ROO_PROFILE_PATH", filepath.Join(tmp, ".ohlao", "profiles", "roo-code-provider.json"))
	t.Setenv("OPENCLAW_HOME", filepath.Join(tmp, ".openclaw"))
	t.Setenv("FACTORY_HOME", filepath.Join(tmp, ".factory"))
	t.Setenv("QWEN_HOME", filepath.Join(tmp, ".qwen"))
	t.Setenv("CODEBUDDY_CONFIG_DIR", filepath.Join(tmp, ".codebuddy"))
	t.Setenv("KIMI_HOME", filepath.Join(tmp, ".kimi"))
	t.Setenv("AIDER_CONF_PATH", filepath.Join(tmp, ".aider.conf.yml"))

	settings := coresettings.Settings{
		Endpoint:  "https://api.ohlaoai.com",
		Endpoints: []string{"https://api.ohlaoai.com"},
		CurrentID: "k1",
		Keys:      []coresettings.KeyEntry{{ID: "k1", Key: wizardFakeKey, Label: "test"}},
		Mode:      "gateway",
	}
	fakeHost := &appctx.Host{
		AppName:         func() string { return "OHLAO" },
		Version:         func() string { return "9.9.9-test" },
		DefaultEndpoint: func() string { return "https://api.ohlaoai.com" },
		ActiveEndpoint:  func() string { return "https://api.ohlaoai.com" },
		ActiveRegister:  func() string { return "https://api.ohlaoai.com" },
		ActiveMode:      func() string { return "gateway" },
		SettingsSnapshot: func() coresettings.Settings {
			return settings
		},
		UpdateSettings: func(fn func(*coresettings.Settings)) { fn(&settings) },
		SaveSettings:   func() {},
		EndpointForKey: func(k coresettings.KeyEntry) string { return "https://api.ohlaoai.com" },
		AppDataDir:     func() string { return filepath.Join(tmp, "AppData", "Roaming") },
		HomeDir:        func() string { return tmp },
		EmitLog:        func(string, string) {},
		EmitDone:       func() {},
		ResolveAGDir:   func() string { return "" },
		PlatformLocalAppDir: func(string) string {
			return ""
		},
		ExtraMagpieCandidates: func() []string { return nil },
		Protect:               func(b []byte) (string, error) { return "enc:" + string(b), nil },
		Unprotect: func(s string) ([]byte, error) {
			return []byte(strings.TrimPrefix(s, "enc:")), nil
		},
		QueryUserEnv:  func(string) (string, bool) { return "", false },
		SetUserEnv:    func(string, string, bool) error { return nil },
		DeleteUserEnv: func(string) error { return nil },
	}
	prevHost := host
	host = fakeHost
	platforms.Configure(fakeHost, platforms.Deps{})
	t.Cleanup(func() {
		host = prevHost
		platforms.Configure(&appctx.Host{}, platforms.Deps{})
	})
	return tmp
}

func installMockWizardCLI(t *testing.T, tmp string, names ...string) {
	t.Helper()
	binDir := filepath.Join(tmp, "mock-bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".cmd"
	}
	for _, name := range names {
		p := filepath.Join(binDir, name+suffix)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// wizardTestEnv 在 fake host 之上注入探活/版本 mock，避免真实网络与 CLI 执行。
func wizardTestEnv(tmp string) *DoctorWizardEnv {
	return &DoctorWizardEnv{
		Probe: func(string, string, string) DoctorProbeResult {
			return DoctorProbeResult{StatusCode: 200, LatencyMs: 12, ModelCount: 3}
		},
		VersionProbe: func(string, string) (string, error) {
			return "", fmt.Errorf("测试环境无版本探针")
		},
		FetchModels: func(string, string, string) []string { return []string{"gpt-5.3-codex"} },
		HealScan:    func() []DoctorHealIssue { return []DoctorHealIssue{} },
		BackupRoot:  filepath.Join(tmp, "wizard-backups"),
		HomeDir:     tmp,
	}
}

func writeWizardFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustWizardItem(t *testing.T, res DoctorWizardResult, id string) DoctorWizardItem {
	t.Helper()
	if item := findWizardItem(res, id); item != nil {
		return *item
	}
	t.Fatalf("诊断结果缺少项 %s（共 %d 项）", id, len(res.Items))
	return DoctorWizardItem{}
}

func assertBackupExists(t *testing.T, root, backupID, wantContentSubstr string) {
	t.Helper()
	if backupID == "" {
		t.Fatalf("修复结果缺少 backupId")
	}
	dir := filepath.Join(root, backupID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("备份目录不存在 %s: %v", dir, err)
	}
	found := false
	for _, e := range entries {
		if e.Name() == "manifest.json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err == nil && strings.Contains(string(raw), wantContentSubstr) {
			found = true
		}
	}
	if !found {
		t.Fatalf("备份目录 %s 中未找到含 %q 的原文件备份", dir, wantContentSubstr)
	}
}

// 全量覆盖：全部已注册端 × 7 类 + 全局 3 项，未安装端其余项 unknown。
func TestDoctorWizardCoversAllPlatformsAndKinds(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	env := wizardTestEnv(tmp)
	res := DiagnoseDoctorWizard(env)
	wantPlats := platforms.ClientCount()

	if len(res.Platforms) != wantPlats {
		t.Fatalf("platforms = %d, want %d", len(res.Platforms), wantPlats)
	}
	kinds := []string{WizardKindInstalled, WizardKindConfigured, WizardKindConfigLocation,
		WizardKindConfigSyntax, WizardKindEndpoint, WizardKindKey, WizardKindVersion}
	for _, meta := range platforms.PlatformRegistry {
		for _, kind := range kinds {
			mustWizardItem(t, res, meta.ID+":"+kind)
		}
	}
	mustWizardItem(t, res, "global:key")
	mustWizardItem(t, res, "global:endpoint")
	mustWizardItem(t, res, "global:heal")
	if res.Summary.Total != wantPlats*7+3 {
		t.Fatalf("summary.total = %d, want %d", res.Summary.Total, wantPlats*7+3)
	}
	// 沙箱里没有任何客户端：installed 应为 warn，其余 unknown，且不可自动修复。
	claudeInstalled := mustWizardItem(t, res, "claude:installed")
	if claudeInstalled.Status != WizardWarn || claudeInstalled.AutoFixable {
		t.Fatalf("claude:installed = %+v, want warn + not auto-fixable", claudeInstalled)
	}
	if got := mustWizardItem(t, res, "claude:configured"); got.Status != WizardUnknown {
		t.Fatalf("未安装端 configured = %s, want unknown", got.Status)
	}
	if got := mustWizardItem(t, res, "global:key"); got.Status != WizardOK {
		t.Fatalf("global:key = %s, want ok", got.Status)
	}
}

// DSH 旧落点：settings.yaml 残留命中 location error -> 修复迁移 -> 复检 ok + 备份存在。
func TestDoctorWizardDSHLegacyLocationFix(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	env := wizardTestEnv(tmp)
	legacy := "llm-pi-ai:\n  providers:\n    ohlao:\n      api: openai-completions\n      baseURL: https://api.ohlaoai.com/v1\n      apiKeyEnv: OHLAO_API_KEY\nui:\n  theme: dark\n"
	writeWizardFixture(t, filepath.Join(tmp, ".dsh", "settings.yaml"), legacy)

	res := DiagnoseDoctorWizard(env)
	loc := mustWizardItem(t, res, "dsh:config_location")
	if loc.Status != WizardError || !loc.AutoFixable || loc.FixActionID != WizardFixApplyPlatform {
		t.Fatalf("dsh:config_location = %+v, want error + auto-fixable apply", loc)
	}
	if got := mustWizardItem(t, res, "dsh:configured"); got.Status != WizardWarn {
		t.Fatalf("dsh:configured = %s (%s), want warn", got.Status, got.Detail)
	}

	fix := FixDoctorWizardItems(env, []string{"dsh:config_location"})
	if len(fix.Results) != 1 || !fix.Results[0].Success {
		t.Fatalf("fix result = %+v", fix.Results)
	}
	r := fix.Results[0]
	if r.BeforeStatus != WizardError || r.AfterStatus != WizardOK {
		t.Fatalf("before/after = %s -> %s, want error -> ok", r.BeforeStatus, r.AfterStatus)
	}
	assertBackupExists(t, env.BackupRoot, r.BackupID, "llm-pi-ai")

	// 真实落点已写入、旧段已清理、用户其他内容保留。
	patch, err := os.ReadFile(filepath.Join(tmp, ".dsh", "cordis.patch.yml"))
	if err != nil || !strings.Contains(string(patch), "llm-pi-ai-ohlao") {
		t.Fatalf("cordis.patch.yml 未正确写入: %v\n%s", err, patch)
	}
	legacyAfter, _ := os.ReadFile(filepath.Join(tmp, ".dsh", "settings.yaml"))
	if strings.Contains(string(legacyAfter), "ohlao") || !strings.Contains(string(legacyAfter), "theme: dark") {
		t.Fatalf("旧落点未无损清理:\n%s", legacyAfter)
	}
	if got := mustWizardItem(t, DiagnoseDoctorWizard(env), "dsh:configured"); got.Status != WizardOK {
		t.Fatalf("修复后 dsh:configured = %s (%s), want ok", got.Status, got.Detail)
	}
}

// JSON 真损坏：命中 syntax error -> 备份后重置并重新接入 -> 复检 ok + 备份含原文。
func TestDoctorWizardBrokenJSONFix(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	installMockWizardCLI(t, tmp, "claude")
	env := wizardTestEnv(tmp)
	broken := "{\n  \"env\": {\"ANTHROPIC_AUTH_TOKEN\": \"" + wizardFakeKey + "\",\n  \"permissions\": \n}\n"
	writeWizardFixture(t, filepath.Join(tmp, ".claude", "settings.json"), broken)

	res := DiagnoseDoctorWizard(env)
	syn := mustWizardItem(t, res, "claude:config_syntax")
	if syn.Status != WizardError || !syn.AutoFixable || syn.FixActionID != WizardFixRepairSyntax {
		t.Fatalf("claude:config_syntax = %+v, want error + auto-fixable repair", syn)
	}
	if strings.Contains(syn.Detail, wizardFakeKey) {
		t.Fatalf("syntax detail 泄露 Key 明文: %s", syn.Detail)
	}

	fix := FixDoctorWizardItems(env, []string{"claude:config_syntax"})
	r := fix.Results[0]
	if !r.Success || r.AfterStatus != WizardOK {
		t.Fatalf("fix result = %+v", r)
	}
	assertBackupExists(t, env.BackupRoot, r.BackupID, "permissions")

	raw, err := os.ReadFile(filepath.Join(tmp, ".claude", "settings.json"))
	if err != nil || !json.Valid(raw) || !strings.Contains(string(raw), "ANTHROPIC_BASE_URL") {
		t.Fatalf("修复后 settings.json 应为合法 JSON 且已接入:\n%s", raw)
	}
	if got := mustWizardItem(t, DiagnoseDoctorWizard(env), "claude:configured"); got.Status != WizardOK {
		t.Fatalf("修复后 claude:configured = %s (%s), want ok", got.Status, got.Detail)
	}
}

// JSON BOM/尾逗号：精准修复保留原内容，不重置。
func TestDoctorWizardJSONBOMTrailingCommaFix(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	installMockWizardCLI(t, tmp, "gemini")
	env := wizardTestEnv(tmp)
	content := append([]byte{0xEF, 0xBB, 0xBF},
		[]byte("{\n  \"theme\": \"Default\",\n  \"security\": {\"auth\": {\"selectedType\": \"gemini-api-key\",},},\n}\n")...)
	path := filepath.Join(tmp, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	// gemini 已安装判定依赖 settings.json/.env 存在。
	syn := mustWizardItem(t, DiagnoseDoctorWizard(env), "gemini:config_syntax")
	if syn.Status != WizardError || !syn.AutoFixable {
		t.Fatalf("gemini:config_syntax = %+v, want error + auto-fixable", syn)
	}
	fix := FixDoctorWizardItems(env, []string{"gemini:config_syntax"})
	if !fix.Results[0].Success {
		t.Fatalf("fix result = %+v", fix.Results[0])
	}
	raw, _ := os.ReadFile(path)
	if !json.Valid(raw) || !strings.Contains(string(raw), `"theme": "Default"`) {
		t.Fatalf("精准修复应保留原内容且 JSON 合法:\n%s", raw)
	}
}

// endpoint mock 不通 / Key mock 401 / 403：判定与手动指引，不可自动修复。
func TestDoctorWizardProbeEndpointAndKey(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	installMockWizardCLI(t, tmp, "claude")
	writeWizardFixture(t, filepath.Join(tmp, ".claude", "settings.json"), "{}\n")

	env := wizardTestEnv(tmp)
	env.Probe = func(string, string, string) DoctorProbeResult {
		return DoctorProbeResult{LatencyMs: 6000, Err: "连接超时或节点不可达"}
	}
	res := DiagnoseDoctorWizard(env)
	if got := mustWizardItem(t, res, "claude:endpoint"); got.Status != WizardError || got.AutoFixable || got.ManualGuide == "" {
		t.Fatalf("endpoint 不通判定错误: %+v", got)
	}
	if got := mustWizardItem(t, res, "claude:key"); got.Status != WizardUnknown {
		t.Fatalf("节点不通时 key = %s, want unknown", got.Status)
	}

	env.Probe = func(string, string, string) DoctorProbeResult {
		return DoctorProbeResult{StatusCode: 401, LatencyMs: 30}
	}
	res = DiagnoseDoctorWizard(env)
	if got := mustWizardItem(t, res, "claude:endpoint"); got.Status != WizardOK {
		t.Fatalf("401 时 endpoint = %s, want ok（节点可达）", got.Status)
	}
	keyItem := mustWizardItem(t, res, "claude:key")
	if keyItem.Status != WizardError || keyItem.AutoFixable || keyItem.ManualGuide == "" {
		t.Fatalf("401 时 key 判定错误: %+v", keyItem)
	}
	if keyItem.KeyMask == "" || strings.Contains(keyItem.KeyMask, wizardFakeKey) {
		t.Fatalf("keyMask 应为掩码: %q", keyItem.KeyMask)
	}
	// 不可自动修复项走 fix 接口应 attempted=false 并回手动指引。
	fix := FixDoctorWizardItems(env, []string{"claude:key"})
	if fix.Results[0].Attempted || fix.Results[0].Success || fix.Results[0].ManualGuide == "" {
		t.Fatalf("不可自动修复项 fix 结果错误: %+v", fix.Results[0])
	}

	env.Probe = func(string, string, string) DoctorProbeResult {
		return DoctorProbeResult{StatusCode: 403, LatencyMs: 30}
	}
	if got := mustWizardItem(t, DiagnoseDoctorWizard(env), "claude:key"); got.Status != WizardWarn {
		t.Fatalf("403 时 key = %s, want warn", got.Status)
	}

	env.SkipProbe = true
	res = DiagnoseDoctorWizard(env)
	if got := mustWizardItem(t, res, "claude:endpoint"); got.Status != WizardUnknown {
		t.Fatalf("probe=0 时 endpoint = %s, want unknown", got.Status)
	}
}

// 版本太旧：注入基线 + 版本探针 mock。
func TestDoctorWizardVersionTooOld(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	installMockWizardCLI(t, tmp, "claude")
	writeWizardFixture(t, filepath.Join(tmp, ".claude", "settings.json"), "{}\n")
	env := wizardTestEnv(tmp)
	env.MinVersions = map[string]string{"claude": "2.0.0"}
	env.VersionProbe = func(id, _ string) (string, error) {
		if id == "claude" {
			return "1.9.9", nil
		}
		return "", fmt.Errorf("无探针")
	}
	item := mustWizardItem(t, DiagnoseDoctorWizard(env), "claude:version")
	if item.Status != WizardWarn || item.AutoFixable || item.Version != "1.9.9" || item.MinVersion != "2.0.0" || item.ManualGuide == "" {
		t.Fatalf("版本太旧判定错误: %+v", item)
	}
	env.VersionProbe = func(string, string) (string, error) { return "2.1.0", nil }
	if got := mustWizardItem(t, DiagnoseDoctorWizard(env), "claude:version"); got.Status != WizardOK {
		t.Fatalf("版本达标 = %s, want ok", got.Status)
	}
	// 无基线记 unknown，不臆测。
	env.MinVersions = nil
	if got := mustWizardItem(t, DiagnoseDoctorWizard(env), "claude:version"); got.Status != WizardUnknown {
		t.Fatalf("无基线 version = %s, want unknown", got.Status)
	}
	// 版本比较含预发布。
	if cmp, ok := wizardCompareVersions("2.0.29-next", "2.0.29"); !ok || cmp >= 0 {
		t.Fatalf("预发布应小于正式版: cmp=%d ok=%v", cmp, ok)
	}
}

// 脱敏报告：构造含假 Key 的配置与带凭据的 detail，断言 JSON/Markdown
// 不含 Key 明文、不含完整 home 路径，endpoint 仅保留 host。
func TestDoctorReportRedaction(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	installMockWizardCLI(t, tmp, "claude")
	env := wizardTestEnv(tmp)
	// 配置里埋假 Key（claude 已接入形态 + dsh 凭据）。
	writeWizardFixture(t, filepath.Join(tmp, ".claude", "settings.json"),
		`{"env":{"ANTHROPIC_BASE_URL":"https://api.ohlaoai.com","ANTHROPIC_AUTH_TOKEN":"`+wizardFakeKey+`"}}`)
	writeWizardFixture(t, filepath.Join(tmp, ".dsh", ".credentials.yaml"),
		"version: 1\nrefs:\n  OHLAO_API_KEY: "+wizardFakeKey+"\n")
	// heal 项 detail 故意带明文 Key 与 home 路径，验证统一脱敏。
	env.HealScan = func() []DoctorHealIssue {
		return []DoctorHealIssue{{
			ID: "env_conflict:ANTHROPIC_API_KEY", Category: HealCatEnvConflict, Severity: "error",
			Title:      "冲突环境变量 ANTHROPIC_API_KEY",
			Target:     "ANTHROPIC_API_KEY",
			Detail:     "当前值 " + wizardFakeKey + "，配置文件在 " + filepath.Join(tmp, ".claude", "settings.json") + "，password=hunter2secret",
			ActionDesc: "清理该变量",
		}}
	}

	report := BuildDoctorReport(env)
	rawJSON, err := report.JSON()
	if err != nil {
		t.Fatalf("report.JSON() 失败: %v", err)
	}
	md := report.Markdown()
	for name, text := range map[string]string{"json": string(rawJSON), "md": md} {
		if strings.Contains(text, wizardFakeKey) {
			t.Fatalf("%s 报告泄露 Key 明文", name)
		}
		if strings.Contains(text, tmp) {
			t.Fatalf("%s 报告泄露完整 home 路径 %s", name, tmp)
		}
		if strings.Contains(text, "hunter2secret") {
			t.Fatalf("%s 报告泄露密码明文", name)
		}
		if !strings.Contains(text, "api.ohlaoai.com") {
			t.Fatalf("%s 报告应保留 endpoint host", name)
		}
		if !strings.Contains(text, "~/") && !strings.Contains(text, "~\\") {
			t.Fatalf("%s 报告应以 ~ 表示主目录", name)
		}
	}
	if err := VerifyZeroSecretsGate(rawJSON); err != nil {
		t.Fatalf("报告 JSON 未过零密钥门禁: %v", err)
	}
	// endpointHost 仅 host，无路径/查询。
	for _, item := range report.Items {
		if item.EndpointHost != "" && strings.Count(item.EndpointHost, "/") != 2 {
			t.Fatalf("endpointHost 应仅 scheme://host，得到 %q", item.EndpointHost)
		}
	}
}

// HTTP handlers 契约：wizard / fix / report(md|json) + 参数校验。
func TestDoctorWizardHandlers(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	env := wizardTestEnv(tmp)
	legacy := "llm-pi-ai:\n  providers:\n    ohlao:\n      baseURL: https://api.ohlaoai.com/v1\n"
	writeWizardFixture(t, filepath.Join(tmp, ".dsh", "settings.yaml"), legacy)
	DoctorWizardEnvOverride = env
	t.Cleanup(func() { DoctorWizardEnvOverride = nil })

	rec := httptest.NewRecorder()
	HandleDoctorWizard(rec, httptest.NewRequest(http.MethodGet, "/api/doctor/wizard", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET wizard = %d %s", rec.Code, rec.Body.String())
	}
	var wizardOut struct {
		OK     bool               `json:"ok"`
		Wizard DoctorWizardResult `json:"wizard"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wizardOut); err != nil || !wizardOut.OK || len(wizardOut.Wizard.Platforms) != platforms.ClientCount() {
		t.Fatalf("wizard 响应解码失败: %v %s", err, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), wizardFakeKey) || strings.Contains(rec.Body.String(), tmp) {
		t.Fatalf("wizard 响应泄露明文 Key 或 home 路径")
	}

	rec = httptest.NewRecorder()
	HandleDoctorWizardFix(rec, httptest.NewRequest(http.MethodPost, "/api/doctor/wizard/fix",
		strings.NewReader(`{"itemIds":["dsh:config_location","nope:missing"]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST fix = %d %s", rec.Code, rec.Body.String())
	}
	var fixOut DoctorWizardFixResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &fixOut); err != nil {
		t.Fatalf("fix 响应解码失败: %v", err)
	}
	if len(fixOut.Results) != 2 || !fixOut.Results[0].Success || fixOut.Results[1].Success {
		t.Fatalf("fix 结果错误: %+v", fixOut.Results)
	}

	for _, format := range []string{"md", "json"} {
		rec = httptest.NewRecorder()
		HandleDoctorReport(rec, httptest.NewRequest(http.MethodGet, "/api/doctor/report?format="+format, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET report?format=%s = %d %s", format, rec.Code, rec.Body.String())
		}
		if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
			t.Fatalf("report 应为下载，Content-Disposition=%q", cd)
		}
		if strings.Contains(rec.Body.String(), wizardFakeKey) || strings.Contains(rec.Body.String(), tmp) {
			t.Fatalf("report format=%s 泄露明文", format)
		}
	}

	rec = httptest.NewRecorder()
	HandleDoctorWizardFix(rec, httptest.NewRequest(http.MethodPost, "/api/doctor/wizard/fix", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("空 itemIds 应 400，得到 %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	HandleDoctorReport(rec, httptest.NewRequest(http.MethodGet, "/api/doctor/report?format=xml", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 format 应 400，得到 %d", rec.Code)
	}
}

// YAML 损坏（Tab 缩进）：命中 syntax error -> 备份后重置并重新接入 -> 复检 ok。
func TestDoctorWizardBrokenYAMLFix(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	installMockWizardCLI(t, tmp, "aider")
	env := wizardTestEnv(tmp)
	writeWizardFixture(t, filepath.Join(tmp, ".aider.conf.yml"),
		"model: openai/gpt-5\nopenai-api-base:\n\t- broken-tab-indent\n")
	syn := mustWizardItem(t, DiagnoseDoctorWizard(env), "aider:config_syntax")
	if syn.Status != WizardError || !syn.AutoFixable {
		t.Fatalf("aider:config_syntax = %+v, want error + auto-fixable", syn)
	}
	fix := FixDoctorWizardItems(env, []string{"aider:config_syntax"})
	r := fix.Results[0]
	if !r.Success || r.AfterStatus != WizardOK {
		t.Fatalf("fix result = %+v", r)
	}
	assertBackupExists(t, env.BackupRoot, r.BackupID, "broken-tab-indent")
	if got := mustWizardItem(t, DiagnoseDoctorWizard(env), "aider:configured"); got.Status != WizardOK {
		t.Fatalf("修复后 aider:configured = %s (%s), want ok", got.Status, got.Detail)
	}
}

// 全局 heal 项：复用 doctor_heal 修复，返回 undoToken，复检消失即通过。
func TestDoctorWizardGlobalHealFix(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	env := wizardTestEnv(tmp)
	healed := false
	env.HealScan = func() []DoctorHealIssue {
		if healed {
			return []DoctorHealIssue{}
		}
		return []DoctorHealIssue{{
			ID: "dead_local_proxy:HTTPS_PROXY", Category: HealCatDeadProxy, Severity: "error",
			Title: "失效本机死代理 HTTPS_PROXY", Target: "HTTPS_PROXY",
			Detail: "指向本机未监听端口 127.0.0.1:9", ActionDesc: "备份并清理该代理变量",
		}}
	}
	env.HealApply = func(ids []string) ([]DoctorHealIssue, []string, string, []DoctorHealIssue) {
		if len(ids) != 1 || ids[0] != "dead_local_proxy:HTTPS_PROXY" {
			t.Fatalf("HealApply ids = %v", ids)
		}
		healed = true
		return []DoctorHealIssue{{ID: ids[0]}}, nil, "heal-test-undo", []DoctorHealIssue{}
	}
	item := mustWizardItem(t, DiagnoseDoctorWizard(env), "global:heal:dead_local_proxy:HTTPS_PROXY")
	if item.Status != WizardError || !item.AutoFixable || item.FixActionID != WizardFixHeal {
		t.Fatalf("global heal 项判定错误: %+v", item)
	}
	fix := FixDoctorWizardItems(env, []string{item.ID})
	r := fix.Results[0]
	if !r.Success || r.AfterStatus != WizardOK || r.UndoToken != "heal-test-undo" {
		t.Fatalf("heal fix result = %+v", r)
	}
}

// 批量修复：未配置端 apply + 已正常项跳过，逐项前后状态齐全。
func TestDoctorWizardBatchFixConfigured(t *testing.T) {
	tmp := setupWizardTestEnv(t)
	installMockWizardCLI(t, tmp, "claude")
	env := wizardTestEnv(tmp)
	writeWizardFixture(t, filepath.Join(tmp, ".claude", "settings.json"), `{"permissions":{"allow":["Read"]}}`)
	res := DiagnoseDoctorWizard(env)
	if got := mustWizardItem(t, res, "claude:configured"); got.Status != WizardWarn || !got.AutoFixable {
		t.Fatalf("claude:configured = %+v, want warn + auto-fixable", got)
	}
	fix := FixDoctorWizardItems(env, []string{"claude:configured", "global:key"})
	if len(fix.Results) != 2 {
		t.Fatalf("results = %+v", fix.Results)
	}
	if !fix.Results[0].Success || fix.Results[0].BeforeStatus != WizardWarn || fix.Results[0].AfterStatus != WizardOK {
		t.Fatalf("configured fix = %+v", fix.Results[0])
	}
	assertBackupExists(t, env.BackupRoot, fix.Results[0].BackupID, "permissions")
	if !fix.Results[1].Success || fix.Results[1].Attempted {
		t.Fatalf("已正常项应跳过写入: %+v", fix.Results[1])
	}
	raw, _ := os.ReadFile(filepath.Join(tmp, ".claude", "settings.json"))
	if !strings.Contains(string(raw), "permissions") || !strings.Contains(string(raw), "ANTHROPIC_AUTH_TOKEN") {
		t.Fatalf("apply 应保留原配置并写入接入:\n%s", raw)
	}
}
