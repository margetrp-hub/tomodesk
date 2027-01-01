package runtime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ohlao/tomodesk/internal/features/cockpit"
)

func setupCockpitTestEnv(t *testing.T) string {
	t.Helper()
	ensureCockpitConfigured()
	tmp := resetTestState(t)
	t.Setenv("CODEX_HOME", filepath.Join(tmp, ".codex"))
	t.Setenv("DSH_HOME", filepath.Join(tmp, ".dsh"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(tmp, ".pi", "agent"))
	t.Setenv("AG_PLUGINS_DIR", filepath.Join(tmp, ".gemini", "config", "plugins"))
	t.Setenv("AG_SKILLS_DIR", filepath.Join(tmp, ".gemini", "config", "skills"))
	t.Setenv("AG_INSTALL_DIR", "")
	// Unix 版 AppDataDir 认 AG_APPDATA（Windows 版认 APPDATA，resetTestState 已设），
	// 两边都指向 tmp 下的 Roaming，种子文件路径与快照目标一致。
	t.Setenv("AG_APPDATA", filepath.Join(tmp, "AppData", "Roaming"))
	return tmp
}

// withBundledOhlaoSkill 模拟厂商版经 AddonsFS 注入 ohlao-gateway 技能包。
func withBundledOhlaoSkill(t *testing.T) {
	t.Helper()
	prev := addonsFS
	addonsFS = fstest.MapFS{
		"assets/addons/skills/ohlao-gateway/SKILL.md": &fstest.MapFile{
			Data: []byte("---\nname: ohlao-gateway\ndescription: test skill\n---\n\n# OHLAO Gateway\n"),
		},
	}
	t.Cleanup(func() { addonsFS = prev })
}

func TestCockpitSnapshotsCreateRestoreDeleteAndRetention(t *testing.T) {
	tmp := setupCockpitTestEnv(t)

	secretClaude := "sk-test-secret-claude-999999"
	secretGemini := "sk-test-secret-gemini-888888"
	secretOC := "sk-test-secret-opencode-666666"
	secretPi := "sk-test-secret-pi-555555"

	filesToSeed := map[string]string{
		filepath.Join(tmp, ".claude", "settings.json"):                     fmt.Sprintf(`{"env":{"ANTHROPIC_AUTH_TOKEN":"%s"}}`, secretClaude),
		filepath.Join(tmp, ".codex", "config.toml"):                        "model = \"gpt-5.4\"\nmodel_provider = \"ohlao\"\n",
		filepath.Join(tmp, ".config", "opencode", "opencode.json"):         fmt.Sprintf(`{"provider":{"ohlao":{"options":{"apiKey":"%s"}}}}`, secretOC),
		filepath.Join(tmp, ".gemini", ".env"):                              fmt.Sprintf("GEMINI_API_KEY=\"%s\"\n", secretGemini),
		filepath.Join(tmp, ".gemini", "settings.json"):                     `{"theme":"Default"}`,
		filepath.Join(tmp, ".pi", "agent", "models.json"):                  fmt.Sprintf(`{"providers":{"ohlao":{"apiKey":"%s"}}}`, secretPi),
		filepath.Join(tmp, "AppData", "Roaming", appName, "settings.json"): `{"endpoint":"https://api.ohlaoai.com","currentId":"k1"}`,
	}

	for p, content := range filesToSeed {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// 1. 创建快照并校验绝不泄露任何明文密钥
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/cockpit/snapshot/create", bytes.NewBufferString(`{"note":"切组前备份 Alpha"}`))
	recCreate := httptest.NewRecorder()
	apiCockpitSnapshotCreate(recCreate, reqCreate)
	if recCreate.Code != http.StatusOK {
		t.Fatalf("snapshot create status=%d body=%s", recCreate.Code, recCreate.Body.String())
	}
	rawResp := recCreate.Body.String()
	for _, sec := range []string{secretClaude, secretGemini, secretOC, secretPi} {
		if strings.Contains(rawResp, sec) {
			t.Fatalf("SECURITY VIOLATION: snapshot create response leaked plaintext secret: %s", sec)
		}
	}

	var createOut struct {
		OK       bool                `json:"ok"`
		Snapshot cockpitSnapshotView `json:"snapshot"`
	}
	if err := json.Unmarshal(recCreate.Body.Bytes(), &createOut); err != nil || !createOut.OK {
		t.Fatalf("unexpected create response: err=%v body=%s", err, rawResp)
	}
	if createOut.Snapshot.FileCount != 7 {
		t.Fatalf("expected 7 backed-up files, got %d (%v)", createOut.Snapshot.FileCount, createOut.Snapshot.Files)
	}
	firstSnapID := createOut.Snapshot.ID

	// 2. 篡改原文件并删除其中一个文件，测试 1 秒无损回滚
	if err := os.WriteFile(filepath.Join(tmp, ".claude", "settings.json"), []byte(`{"broken":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(tmp, ".codex", "config.toml")); err != nil {
		t.Fatal(err)
	}

	reqRestore := httptest.NewRequest(http.MethodPost, "/api/cockpit/snapshot/restore", bytes.NewBufferString(fmt.Sprintf(`{"id":"%s"}`, firstSnapID)))
	recRestore := httptest.NewRecorder()
	apiCockpitSnapshotRestore(recRestore, reqRestore)
	if recRestore.Code != http.StatusOK {
		t.Fatalf("snapshot restore failed: %d %s", recRestore.Code, recRestore.Body.String())
	}
	for p, want := range filesToSeed {
		got := readFileString(p)
		if got != want {
			t.Fatalf("restore mismatch for %s:\ngot:  %q\nwant: %q", p, got, want)
		}
	}

	// 3. 路径穿越防护校验
	reqBad := httptest.NewRequest(http.MethodPost, "/api/cockpit/snapshot/delete", bytes.NewBufferString(`{"id":"../outside"}`))
	recBad := httptest.NewRecorder()
	apiCockpitSnapshotDelete(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on path traversal id, got %d", recBad.Code)
	}

	// 4. 连续创建超过 20 份快照，验证最多保留 20 份上限
	var newestID string
	for i := 0; i < 22; i++ {
		snap, list, err := createCockpitSnapshot(fmt.Sprintf("auto-%02d", i))
		if err != nil {
			t.Fatalf("createCockpitSnapshot(%d) failed: %v", i, err)
		}
		newestID = snap.ID
		if len(list) > maxCockpitSnapshots {
			t.Fatalf("expected snapshots capped at %d, got %d", maxCockpitSnapshots, len(list))
		}
	}
	allAfterCap := listCockpitSnapshots()
	if len(allAfterCap) != maxCockpitSnapshots {
		t.Fatalf("expected exactly %d snapshots retained, got %d", maxCockpitSnapshots, len(allAfterCap))
	}
	if allAfterCap[0].ID != newestID {
		t.Fatalf("expected newest snapshot %s first, got %s", newestID, allAfterCap[0].ID)
	}
	for _, s := range allAfterCap {
		if s.ID == firstSnapID {
			t.Fatalf("expected oldest snapshot %s pruned after 23 total creations", firstSnapID)
		}
	}

	// 5. 删除最新一份快照，验证剩余 19 份
	reqDel := httptest.NewRequest(http.MethodPost, "/api/cockpit/snapshot/delete", bytes.NewBufferString(fmt.Sprintf(`{"id":"%s"}`, newestID)))
	recDel := httptest.NewRecorder()
	apiCockpitSnapshotDelete(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("snapshot delete failed: %d %s", recDel.Code, recDel.Body.String())
	}
	if got := len(listCockpitSnapshots()); got != maxCockpitSnapshots-1 {
		t.Fatalf("expected %d snapshots after delete, got %d", maxCockpitSnapshots-1, got)
	}
}

func TestCockpitCodexTunePreservesCommentsAndSections(t *testing.T) {
	tmp := setupCockpitTestEnv(t)
	codexDir := filepath.Join(tmp, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tomlPath := filepath.Join(codexDir, "config.toml")
	initial := strings.Join([]string{
		"# Top header comment - DO NOT LOSE",
		`model = "gpt-5.4" # inline model note`,
		`model_provider = "ohlao"`,
		`model_reasoning_effort = "medium" # keepeffortcomment`,
		"",
		`[mcp_servers.node_repl]`,
		`command = "node"`,
		"",
		`[mcp_servers.node_repl.env]`,
		`NODE_NO_WARNINGS = "1"`,
		"",
		`[model_providers.ohlao]`,
		`name = "OHLAO"`,
		`base_url = "https://api.ohlaoai.com/v1"`,
		`wire_api = "responses"`,
		"",
	}, "\n")
	if err := os.WriteFile(tomlPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. 调高至 xhigh 并开启 fast 服务档位
	req1 := httptest.NewRequest(http.MethodPost, "/api/cockpit/codex-tune", bytes.NewBufferString(`{"reasoningEffort":"xhigh","serviceTier":"fast"}`))
	rec1 := httptest.NewRecorder()
	apiCockpitCodexTune(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("codex-tune failed: %d %s", rec1.Code, rec1.Body.String())
	}

	after1 := readFileString(tomlPath)
	for _, mustHave := range []string{
		"# Top header comment - DO NOT LOSE",
		`model = "gpt-5.4" # inline model note`,
		`model_reasoning_effort = "xhigh" # keepeffortcomment`,
		`service_tier = "fast"`,
		`[mcp_servers.node_repl]`,
		`[mcp_servers.node_repl.env]`,
		`[model_providers.ohlao]`,
		`base_url = "https://api.ohlaoai.com/v1"`,
	} {
		if !strings.Contains(after1, mustHave) {
			t.Fatalf("expected %q preserved/written in config.toml, got:\n%s", mustHave, after1)
		}
	}

	st1 := readCodexTuneState()
	if st1.ReasoningEffort != "xhigh" || st1.ServiceTier != "fast" || !st1.FastEnabled {
		t.Fatalf("unexpected codexTune state after fast+xhigh: %+v", st1)
	}

	// 2. 切回 low 并关闭 fast（serviceTier="default" 应无损移除 service_tier 行）
	req2 := httptest.NewRequest(http.MethodPost, "/api/cockpit/codex-tune", bytes.NewBufferString(`{"reasoningEffort":"low","serviceTier":"default"}`))
	rec2 := httptest.NewRecorder()
	apiCockpitCodexTune(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("codex-tune step 2 failed: %d %s", rec2.Code, rec2.Body.String())
	}
	after2 := readFileString(tomlPath)
	if strings.Contains(after2, "service_tier") {
		t.Fatalf("expected service_tier removed when set to default, got:\n%s", after2)
	}
	if !strings.Contains(after2, `model_reasoning_effort = "low" # keepeffortcomment`) {
		t.Fatalf("expected effort updated to low with inline comment preserved, got:\n%s", after2)
	}

	// 3. 非法档位应返回 400
	reqInvalid := httptest.NewRequest(http.MethodPost, "/api/cockpit/codex-tune", bytes.NewBufferString(`{"reasoningEffort":"super-ultra"}`))
	recInvalid := httptest.NewRecorder()
	apiCockpitCodexTune(recInvalid, reqInvalid)
	if recInvalid.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid reasoningEffort, got %d", recInvalid.Code)
	}
}

func TestCockpitClientMatrixOverviewAndSyncSkill(t *testing.T) {
	tmp := setupCockpitTestEnv(t)
	withBundledOhlaoSkill(t)

	// 准备 5 端 MCP 配置与全局规则文件
	mustWrite := func(p, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Antigravity: mcp_config.json + plugin mcp + GEMINI.md (3 lines)
	mustWrite(filepath.Join(tmp, ".gemini", "antigravity", "mcp_config.json"), `{"mcpServers":{"chrome-devtools":{"command":"npx"}}}`)
	mustWrite(filepath.Join(tmp, ".gemini", "config", "plugins", "agy-fast", "mcp_config.json"), `{"mcpServers":{"fast":{"command":"node"}}}`)
	mustWrite(filepath.Join(tmp, ".gemini", "GEMINI.md"), "# Rule 1\nRule 2\nRule 3\n")

	// Claude Code: .claude.json (2 active + 1 disabled) + CLAUDE.md (4 lines)
	mustWrite(filepath.Join(tmp, ".claude.json"), `{"mcpServers":{"pencil":{"command":"pencil"},"github":{"command":"gh"},"old":{"disabled":true}}}`)
	mustWrite(filepath.Join(tmp, ".claude", "CLAUDE.md"), "line1\nline2\nline3\nline4\n")

	// Codex: config.toml with subtable [mcp_servers.node_repl.env] & disabled server + AGENTS.md (2 lines)
	mustWrite(filepath.Join(tmp, ".codex", "config.toml"), `
model = "gpt-5.4"
[mcp_servers.node_repl]
command = "node"
[mcp_servers.node_repl.env]
FOO = "1"
[mcp_servers."chrome-devtools"]
command = "npx"
[mcp_servers.disabled_one]
command = "noop"
enabled = false
`)
	mustWrite(filepath.Join(tmp, ".codex", "AGENTS.md"), "# Codex Rules\nFollow guidelines.\n")

	// OpenCode: JSONC opencode.json with comments & trailing comma + AGENTS.md (5 lines)
	mustWrite(filepath.Join(tmp, ".config", "opencode", "opencode.json"), `{
  // OpenCode JSONC comment
  "mcp": {
    "pencil": { "enabled": true },
    "playwright": { "enabled": true },
    "muted": { "enabled": false },
  },
}`)
	mustWrite(filepath.Join(tmp, ".config", "opencode", "AGENTS.md"), "a\nb\nc\nd\ne\n")

	// DSH: mcp.json + prompt-inject.md (3 lines)
	mustWrite(filepath.Join(tmp, ".dsh", "mcp.json"), `{"mcpServers":{"dsh-browser":{"command":"node"}}}`)
	mustWrite(filepath.Join(tmp, ".dsh", "prompt-inject.md"), "dsh1\ndsh2\ndsh3\n")

	// 创建模拟 CLI 可执行文件并注入 PATH，确保在未预装客户端的干净 CI 机器上
	// sync-skill 的 targets:["all"] 稳定识别 claude / codex / opencode 为已安装。
	fakeBinDir := filepath.Join(tmp, "fake-cli-bin")
	if err := os.MkdirAll(fakeBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"claude", "codex", "opencode"} {
		name := tool
		body := "#!/bin/sh\nexit 0\n"
		if goruntime.GOOS == "windows" {
			name = tool + ".cmd"
			body = "@echo off\r\nexit /b 0\r\n"
		}
		if err := os.WriteFile(filepath.Join(fakeBinDir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// 启动模拟计费网关验证多分组 KEY 并发全景矩阵
	secretK1 := "sk-live-budget-secret-111111"
	secretK2 := "sk-live-ultrafast-secret-222222"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(auth, secretK1) {
			w.Write([]byte(`{"mode":"wallet","planName":"省流日常","balance":12.50,"usage":{"today":{"input_tokens":1000,"cache_read_tokens":9000,"actual_cost":0.85}}}`))
			return
		}
		w.Write([]byte(`{"mode":"wallet","planName":"UltraFast 专线","balance":0.45,"usage":{"today":{"input_tokens":2000,"cache_read_tokens":6000,"actual_cost":2.15}}}`))
	}))
	defer srv.Close()

	setMu.Lock()
	cfg.Endpoint = srv.URL
	cfg.Endpoints = []string{srv.URL}
	cfg.Keys = []keyEntry{
		{ID: "k1", Key: secretK1, Label: "0.06x 省流主力"},
		{ID: "k2", Key: secretK2, Label: "0.19x UltraFast 冲刺"},
	}
	cfg.CurrentID = "k1"
	setMu.Unlock()

	// 校验 Overview 全景返回
	reqOv := httptest.NewRequest(http.MethodGet, "/api/cockpit/overview", nil)
	recOv := httptest.NewRecorder()
	apiCockpitOverview(recOv, reqOv)
	if recOv.Code != http.StatusOK {
		t.Fatalf("overview status=%d body=%s", recOv.Code, recOv.Body.String())
	}
	ovRaw := recOv.Body.String()
	if strings.Contains(ovRaw, secretK1) || strings.Contains(ovRaw, secretK2) {
		t.Fatalf("SECURITY VIOLATION: overview leaked plaintext key!")
	}

	var ov struct {
		OK           bool                      `json:"ok"`
		Summary      cockpitKeySummary         `json:"summary"`
		Keys         []cockpitKeyMatrixItem    `json:"keys"`
		ClientMatrix []cockpitClientMatrixItem `json:"clientMatrix"`
	}
	if err := json.Unmarshal(recOv.Body.Bytes(), &ov); err != nil || !ov.OK {
		t.Fatalf("overview decode failed: %v", err)
	}
	if len(ov.Keys) != 2 || ov.Keys[0].IsHighRate || !ov.Keys[1].IsHighRate {
		t.Fatalf("unexpected key high-rate classification: %+v", ov.Keys)
	}
	if ov.Summary.TotalKeys != 2 || ov.Summary.LowKeys != 1 || ov.Summary.TotalTodayCost < 2.99 {
		t.Fatalf("unexpected key summary: %+v", ov.Summary)
	}

	byClient := map[string]cockpitClientMatrixItem{}
	for _, c := range ov.ClientMatrix {
		byClient[c.ID] = c
	}
	if byClient["antigravity"].MCPCount != 2 || byClient["antigravity"].RulesLines != 3 {
		t.Fatalf("unexpected antigravity scan: %+v", byClient["antigravity"])
	}
	if byClient["claude"].MCPCount != 2 || byClient["claude"].RulesLines != 4 {
		t.Fatalf("unexpected claude scan: %+v", byClient["claude"])
	}
	if byClient["codex"].MCPCount != 2 || byClient["codex"].RulesLines != 2 {
		t.Fatalf("unexpected codex scan (subtable/disabled handling): %+v", byClient["codex"])
	}
	if byClient["opencode"].MCPCount != 2 || byClient["opencode"].RulesLines != 5 {
		t.Fatalf("unexpected opencode JSONC scan: %+v", byClient["opencode"])
	}
	if byClient["dsh"].MCPCount != 1 || byClient["dsh"].RulesLines != 3 {
		t.Fatalf("unexpected dsh scan: %+v", byClient["dsh"])
	}

	// 一键全端分发 ohlao-gateway Skill
	reqSync := httptest.NewRequest(http.MethodPost, "/api/cockpit/sync-skill", bytes.NewBufferString(`{"targets":["all"]}`))
	recSync := httptest.NewRecorder()
	apiCockpitSyncSkill(recSync, reqSync)
	if recSync.Code != http.StatusOK {
		t.Fatalf("sync-skill failed: %d %s", recSync.Code, recSync.Body.String())
	}

	expectedSkillPaths := []string{
		filepath.Join(tmp, ".gemini", "antigravity", "skills", "ohlao-gateway", "SKILL.md"),
		filepath.Join(tmp, ".claude", "skills", "ohlao-gateway", "SKILL.md"),
		filepath.Join(tmp, ".codex", "skills", "ohlao-gateway", "SKILL.md"),
		filepath.Join(tmp, ".config", "opencode", "skills", "ohlao-gateway", "SKILL.md"),
	}
	for _, sp := range expectedSkillPaths {
		body := readFileString(sp)
		if !strings.Contains(body, "name: ohlao-gateway") {
			t.Fatalf("expected ohlao-gateway SKILL.md synced to %s", sp)
		}
	}

	for _, item := range scanCockpitClientMatrix() {
		// 无技能目标的端（如 DSH，SkillFile 为空）不参与一键分发，不断言。
		if item.SkillFile != "" && !item.SkillInstalled {
			t.Fatalf("expected SkillInstalled=true for %s after sync", item.ID)
		}
	}
}

// 开源版未内置 ohlao-gateway 技能包（AddonsFS=nil）时，sync-skill 应降级为
// 409 + 可行动说明而不是 500，overview 也不应推送必然失败的一键分发提示。
func TestCockpitSyncSkillNotBundledDegrades(t *testing.T) {
	setupCockpitTestEnv(t)
	prev := addonsFS
	addonsFS = nil
	t.Cleanup(func() { addonsFS = prev })

	reqSync := httptest.NewRequest(http.MethodPost, "/api/cockpit/sync-skill", bytes.NewBufferString(`{"targets":["all"]}`))
	recSync := httptest.NewRecorder()
	apiCockpitSyncSkill(recSync, reqSync)
	if recSync.Code != http.StatusConflict {
		t.Fatalf("expected 409 degradation, got %d %s", recSync.Code, recSync.Body.String())
	}
	var body struct {
		OK    bool   `json:"ok"`
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(recSync.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode sync-skill body: %v", err)
	}
	if body.OK || body.Code != "skill_not_bundled" || !strings.Contains(body.Error, "手动安装") {
		t.Fatalf("unexpected degradation body: %+v", body)
	}

	reqOv := httptest.NewRequest(http.MethodGet, "/api/cockpit/overview?skipBilling=1", nil)
	recOv := httptest.NewRecorder()
	apiCockpitOverview(recOv, reqOv)
	if recOv.Code != http.StatusOK {
		t.Fatalf("overview status=%d body=%s", recOv.Code, recOv.Body.String())
	}
	if strings.Contains(recOv.Body.String(), "sync-ohlao-skill") {
		t.Fatalf("overview must not push sync-skill hint when skill is not bundled: %s", recOv.Body.String())
	}
}

func TestTrayBillingAlertDeduplicationAndCostSpike(t *testing.T) {
	var tracker trayAlertTracker

	// 1. 首次健康巡检：建立基线，不弹窗
	if notify, _, _ := evaluateTrayBillingAlert("k1", "主力组", billingSummary{OK: true, Status: "active", TodayCost: 1.20}, &tracker); notify {
		t.Fatalf("expected no alert on healthy initial check")
	}

	// 2. 短时消耗突增 >= $5.0：触发温和提醒一次
	notify, title, info := evaluateTrayBillingAlert("k1", "主力组", billingSummary{OK: true, Status: "active", TodayCost: 6.50, HasCacheStat: true, CacheHitRate: 91}, &tracker)
	if !notify || !strings.Contains(title, "短时消耗") || !strings.Contains(info, "$5.30") {
		t.Fatalf("expected cost spike alert, got notify=%v title=%q info=%q", notify, title, info)
	}

	// 3. 下一轮消耗未继续激增：静默不重复打扰
	if notify, _, _ := evaluateTrayBillingAlert("k1", "主力组", billingSummary{OK: true, Status: "active", TodayCost: 7.10}, &tracker); notify {
		t.Fatalf("expected no alert for +$0.60 delta")
	}

	// 4. 低余额状态：首次触发提醒，后续同状态去重
	notify, title, _ = evaluateTrayBillingAlert("k1", "主力组", billingSummary{OK: true, Status: "low", Primary: "$0.65", TodayCost: 7.20}, &tracker)
	if !notify || !strings.Contains(title, "低余额") {
		t.Fatalf("expected low balance alert, got notify=%v title=%q", notify, title)
	}
	if notify, _, _ := evaluateTrayBillingAlert("k1", "主力组", billingSummary{OK: true, Status: "low", Primary: "$0.50", TodayCost: 7.35}, &tracker); notify {
		t.Fatalf("expected duplicate low balance alert suppressed")
	}

	// 5. 切换至新 KEY（即使新 KEY 今日已消费 $20）：重置基线不误报短时激增
	if notify, _, _ := evaluateTrayBillingAlert("k2", "备用组", billingSummary{OK: true, Status: "active", TodayCost: 20.00}, &tracker); notify {
		t.Fatalf("expected no false cost spike when switching primary key")
	}
}

func TestCockpitSnapshotRestoreClearsAddedMapsConcurrent(t *testing.T) {
	setupCockpitTestEnv(t)

	// T0：仅有主 KEY k1，无任何 PlatformKeys / PlatformModels / ClaudeSlots / PlatformModes / PlatformProtos 绑定
	setMu.Lock()
	cfg = settings{
		Endpoint:  "https://api.ohlaoai.com",
		Endpoints: []string{"https://api.ohlaoai.com"},
		Keys:      []keyEntry{{ID: "k1", Key: "sk-t0-clean-111111", Label: "T0 主力组"}},
		CurrentID: "k1",
		Mode:      "gateway",
	}
	setMu.Unlock()
	saveSettings()

	t0Snap, _, err := createCockpitSnapshot("T0-empty-maps")
	if err != nil {
		t.Fatalf("create T0 snapshot failed: %v", err)
	}

	stopReaders := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stopReaders:
					return
				default:
					_ = activeEndpoint()
					_ = currentKey()
					_, _ = resolvePlatformKeyEntry("claude")
					_, _ = resolvePlatformKeyEntry("codex")
					_ = platformDefaultModel("claude")
					_ = claudeSlotsSnapshot()
					_ = collectPlatformsState()
					_, _, _, _ = collectCockpitKeyMatrix(true)
				}
			}
		}()
	}

	for iter := 0; iter < 12; iter++ {
		// T1：快照后新增多端绑定 Map 键并落盘
		setMu.Lock()
		cfg.PlatformKeys = map[string]string{"claude": "k1", "codex": "k1"}
		cfg.PlatformModes = map[string]string{"claude": "official"}
		cfg.PlatformProtos = map[string]string{"opencode": "anthropic"}
		cfg.PlatformModels = map[string]string{"claude": "gpt-5.4"}
		cfg.ClaudeSlots = map[string]string{"opus": "gpt-5.4", "haiku": "gpt-5.4-mini"}
		setMu.Unlock()
		saveSettings()

		// T2：并发回滚至 T0 快照，必须原子清空 T1 新增的全部 Map 键且零竞态
		req := httptest.NewRequest(http.MethodPost, "/api/cockpit/snapshot/restore", bytes.NewBufferString(fmt.Sprintf(`{"id":"%s"}`, t0Snap.ID)))
		rec := httptest.NewRecorder()
		apiCockpitSnapshotRestore(rec, req)
		if rec.Code != http.StatusOK {
			close(stopReaders)
			wg.Wait()
			t.Fatalf("iter %d: snapshot restore status=%d body=%s", iter, rec.Code, rec.Body.String())
		}

		setMu.Lock()
		pkLen := len(cfg.PlatformKeys)
		pmodeLen := len(cfg.PlatformModes)
		pprotoLen := len(cfg.PlatformProtos)
		pmodelLen := len(cfg.PlatformModels)
		slotsLen := len(cfg.ClaudeSlots)
		pkCopy := fmt.Sprintf("%v", cfg.PlatformKeys)
		setMu.Unlock()

		if pkLen != 0 || pmodeLen != 0 || pprotoLen != 0 || pmodelLen != 0 || slotsLen != 0 {
			close(stopReaders)
			wg.Wait()
			t.Fatalf("iter %d: expected empty maps from T0 snapshot, got PlatformKeys=%s ModesLen=%d ProtosLen=%d ModelsLen=%d ClaudeSlotsLen=%d",
				iter, pkCopy, pmodeLen, pprotoLen, pmodelLen, slotsLen)
		}
	}

	close(stopReaders)
	wg.Wait()
}

func TestCockpitSnapshotDeleteUndoLosslessAndExpiry(t *testing.T) {
	tmp := setupCockpitTestEnv(t)
	cockpitSnapMu.Lock()
	cockpit.CockpitUndoStash = nil
	origTTL := cockpit.SnapshotUndoTTL
	cockpit.SnapshotUndoTTL = 45 * time.Second
	cockpitSnapMu.Unlock()
	defer func() {
		cockpitSnapMu.Lock()
		cockpit.SnapshotUndoTTL = origTTL
		cockpit.CockpitUndoStash = nil
		cockpitSnapMu.Unlock()
	}()

	claudeFile := filepath.Join(tmp, ".claude", "settings.json")
	codexFile := filepath.Join(tmp, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(claudeFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(codexFile), 0o755); err != nil {
		t.Fatal(err)
	}
	wantClaude := `{"env":{"ANTHROPIC_BASE_URL":"https://api.ohlaoai.com","ANTHROPIC_AUTH_TOKEN":"sk-undo-check-123"}}`
	wantCodex := "# keep comment\nmodel = \"gpt-5.4\"\n"
	if err := os.WriteFile(claudeFile, []byte(wantClaude), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexFile, []byte(wantCodex), 0o600); err != nil {
		t.Fatal(err)
	}

	snap, _, err := createCockpitSnapshot("undo-target")
	if err != nil {
		t.Fatal(err)
	}

	// 1. 删除快照：返回 undoId 且磁盘目录已移除
	reqDel := httptest.NewRequest(http.MethodPost, "/api/cockpit/snapshot/delete", bytes.NewBufferString(fmt.Sprintf(`{"id":"%s"}`, snap.ID)))
	recDel := httptest.NewRecorder()
	apiCockpitSnapshotDelete(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("delete failed: %d %s", recDel.Code, recDel.Body.String())
	}
	var delOut struct {
		OK        bool                  `json:"ok"`
		UndoID    string                `json:"undoId"`
		Snapshots []cockpitSnapshotView `json:"snapshots"`
	}
	if err := json.Unmarshal(recDel.Body.Bytes(), &delOut); err != nil || !delOut.OK || delOut.UndoID == "" {
		t.Fatalf("expected valid undoId in delete response, got: %s", recDel.Body.String())
	}
	if len(delOut.Snapshots) != 0 {
		t.Fatalf("expected 0 snapshots immediately after delete, got %d", len(delOut.Snapshots))
	}

	// 2. 撤销删除：完整恢复快照目录与全部备份文件，并支持再次回滚原配置
	if err := os.WriteFile(claudeFile, []byte(`{"tampered":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reqUndo := httptest.NewRequest(http.MethodPost, "/api/cockpit/snapshot/undo", bytes.NewBufferString(fmt.Sprintf(`{"undoId":"%s"}`, delOut.UndoID)))
	recUndo := httptest.NewRecorder()
	apiCockpitSnapshotUndo(recUndo, reqUndo)
	if recUndo.Code != http.StatusOK {
		t.Fatalf("snapshot undo failed: %d %s", recUndo.Code, recUndo.Body.String())
	}
	var undoOut struct {
		OK        bool                  `json:"ok"`
		ID        string                `json:"id"`
		Snapshots []cockpitSnapshotView `json:"snapshots"`
	}
	if err := json.Unmarshal(recUndo.Body.Bytes(), &undoOut); err != nil || !undoOut.OK || len(undoOut.Snapshots) != 1 {
		t.Fatalf("unexpected undo response: %s", recUndo.Body.String())
	}

	// 使用撤销恢复回来的快照做一次真回滚校验字节级一致
	reqRestore := httptest.NewRequest(http.MethodPost, "/api/cockpit/snapshot/restore", bytes.NewBufferString(fmt.Sprintf(`{"id":"%s"}`, undoOut.ID)))
	recRestore := httptest.NewRecorder()
	apiCockpitSnapshotRestore(recRestore, reqRestore)
	if recRestore.Code != http.StatusOK || readFileString(claudeFile) != wantClaude || readFileString(codexFile) != wantCodex {
		t.Fatalf("expected restored snapshot to roll back files losslessly, code=%d claude=%q", recRestore.Code, readFileString(claudeFile))
	}

	// 3. 过期撤销记录自动失效拦截
	cockpitSnapMu.Lock()
	cockpit.SnapshotUndoTTL = -1 * time.Second
	cockpitSnapMu.Unlock()
	_, _, _, _ = deleteCockpitSnapshotWithUndo(undoOut.ID)

	reqExpired := httptest.NewRequest(http.MethodPost, "/api/cockpit/snapshot/undo", bytes.NewBufferString(`{}`))
	recExpired := httptest.NewRecorder()
	apiCockpitSnapshotUndo(recExpired, reqExpired)
	if recExpired.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when undo stash expired, got %d", recExpired.Code)
	}
}

func TestCockpitContextHintsEngine(t *testing.T) {
	tmp := setupCockpitTestEnv(t)

	codexToml := filepath.Join(tmp, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexToml), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexToml, []byte("model = \"gpt-5.4\"\nservice_tier = \"fast\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.Header.Get("Authorization"), "sk-k1-exhausted") {
			w.Write([]byte(`{"mode":"wallet","planName":"主力组","balance":0,"usage":{"today":{"input_tokens":8000,"cache_read_tokens":2000,"actual_cost":1.20}}}`))
			return
		}
		w.Write([]byte(`{"mode":"wallet","planName":"备用省流","balance":25.00,"usage":{"today":{"input_tokens":1000,"cache_read_tokens":9000,"actual_cost":0.30}}}`))
	}))
	defer srv.Close()

	setMu.Lock()
	cfg.Endpoint = srv.URL
	cfg.Endpoints = []string{srv.URL}
	cfg.Keys = []keyEntry{
		{ID: "k1", Key: "sk-k1-exhausted", Label: "主力日用"},
		{ID: "k2", Key: "sk-k2-healthy", Label: "备用省流"},
	}
	cfg.CurrentID = "k1"
	setMu.Unlock()

	req := httptest.NewRequest(http.MethodGet, "/api/cockpit/overview", nil)
	rec := httptest.NewRecorder()
	apiCockpitOverview(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview failed: %d %s", rec.Code, rec.Body.String())
	}

	var out struct {
		ContextHints []cockpitContextHint `json:"contextHints"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.ContextHints) < 2 {
		t.Fatalf("expected rich contextHints, got: %+v", out.ContextHints)
	}
	// 最高优先级第 1 条必须是 err 级主力耗尽建议，且指向备用 k2
	first := out.ContextHints[0]
	if first.Severity != "err" || first.ActionKind != "switch-key" || first.ActionTarget != "k2" {
		t.Fatalf("expected top hint to be err switch-key->k2, got: %+v", first)
	}

	hasLowCache := false
	for _, h := range out.ContextHints {
		if h.ID == "codex-fast-tier-active" {
			t.Fatalf("codex-fast-tier-active hint must be removed in v2.10.1, got: %+v", h)
		}
		if h.ID == "unconnected-installed-clients" {
			t.Fatalf("unconnected-installed-clients hint must be removed in v2.10.1, got: %+v", h)
		}
		if h.ID == "primary-low-cache" {
			hasLowCache = true
		}
	}
	if !hasLowCache {
		t.Fatalf("expected low-cache hint present, got: %+v", out.ContextHints)
	}
}

func TestHotkeyStateTogglePersistenceAndConflictDegrade(t *testing.T) {
	setupCockpitTestEnv(t)
	defer stopGlobalHotkey()

	// 1. 默认状态校验（Ctrl+Shift+O 默认开启）
	reqGet := httptest.NewRequest(http.MethodGet, "/api/hotkey", nil)
	recGet := httptest.NewRecorder()
	apiHotkeyState(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /api/hotkey failed: %d", recGet.Code)
	}
	var st0 hotkeyStatePayload
	if err := json.Unmarshal(recGet.Body.Bytes(), &st0); err != nil || !st0.OK || !st0.Enabled || st0.Combo != "Ctrl+Shift+O" {
		t.Fatalf("unexpected default hotkey state: %+v", st0)
	}

	// 2. 启动真实平台热键循环并测试关闭持久化
	startGlobalHotkey()
	reqOff := httptest.NewRequest(http.MethodPost, "/api/hotkey", bytes.NewBufferString(`{"enabled":false}`))
	recOff := httptest.NewRecorder()
	apiHotkeyToggle(recOff, reqOff)
	if recOff.Code != http.StatusOK {
		t.Fatalf("POST /api/hotkey off failed: %d %s", recOff.Code, recOff.Body.String())
	}
	var stOff hotkeyStatePayload
	_ = json.Unmarshal(recOff.Body.Bytes(), &stOff)
	if stOff.Enabled || stOff.Registered {
		t.Fatalf("expected hotkey disabled & unregistered, got: %+v", stOff)
	}
	if !strings.Contains(readFileString(hotkeyPrefsFilePath()), `"enabled": false`) {
		t.Fatalf("expected hotkey-prefs.json persisted enabled=false, got: %s", readFileString(hotkeyPrefsFilePath()))
	}

	// 3. 模拟系统热键被其他软件占用冲突：必须静默降级返回 ok=true, registered=false
	cockpit.HotkeyPrefMu.Lock()
	origApply := cockpit.HotkeyApplyBackend
	origStat := cockpit.HotkeyStatBackend
	cockpit.HotkeyApplyBackend = func(enable bool) (bool, bool, string) {
		if enable {
			return true, false, "Ctrl+Shift+O 当前已被其他程序占用，已自动静默降级"
		}
		return true, false, "已关闭"
	}
	cockpit.HotkeyStatBackend = func() (bool, bool) { return true, false }
	cockpit.HotkeyPrefMu.Unlock()
	defer func() {
		cockpit.HotkeyPrefMu.Lock()
		cockpit.HotkeyApplyBackend = origApply
		cockpit.HotkeyStatBackend = origStat
		cockpit.HotkeyLastNote = ""
		cockpit.HotkeyPrefMu.Unlock()
	}()

	reqConflict := httptest.NewRequest(http.MethodPost, "/api/hotkey", bytes.NewBufferString(`{"enabled":true}`))
	recConflict := httptest.NewRecorder()
	apiHotkeyToggle(recConflict, reqConflict)
	if recConflict.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on conflict silent degradation, got %d", recConflict.Code)
	}
	var stConflict hotkeyStatePayload
	_ = json.Unmarshal(recConflict.Body.Bytes(), &stConflict)
	if !stConflict.OK || !stConflict.Enabled || stConflict.Registered || !strings.Contains(stConflict.Note, "降级") {
		t.Fatalf("unexpected conflict degrade payload: %+v", stConflict)
	}
}
