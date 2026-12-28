package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAPIPlatformApplyInstalledSub2APIGroupIsolationAndMatching(t *testing.T) {
	tmp := resetTestState(t)
	t.Setenv("PATH", filepath.Join(tmp, "empty-bin"))
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "AppData", "Local"))
	t.Setenv("ProgramFiles", filepath.Join(tmp, "EmptyPF"))
	t.Setenv("CODEX_HOME", filepath.Join(tmp, ".codex"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(tmp, ".pi", "agent"))
	t.Setenv("AG_MAGPIE_BIN", "")
	t.Setenv("AG_NO_KILL", "1")

	// 构造模拟 Antigravity 安装目录以便验证 antigravity 跨组拦截
	agDir := filepath.Join(tmp, "MockAntigravity")
	if runtime.GOOS == "darwin" {
		agDir = filepath.Join(tmp, "Antigravity.app")
	}
	_, lsPath, _ := antigravityLSPaths(agDir)
	_ = os.MkdirAll(filepath.Dir(lsPath), 0o755)
	_ = os.WriteFile(lsPath, []byte("stub"), 0o755)
	if runtime.GOOS == "windows" {
		_ = os.WriteFile(filepath.Join(agDir, "Antigravity.exe"), []byte("MZ"), 0o755)
	}
	setMu.Lock()
	cfg.InstallDir = agDir
	setMu.Unlock()

	// 模拟已安装端：codex, claude, gemini, cherry, magpie(无CLI)；pi 保持未安装
	mockBinDir := filepath.Join(tmp, "mock-bin")
	if err := os.MkdirAll(mockBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", mockBinDir)
	cliSuffix := ""
	if runtime.GOOS == "windows" {
		cliSuffix = ".cmd"
	}
	for _, cli := range []string{"codex", "claude", "gemini"} {
		if err := os.WriteFile(filepath.Join(mockBinDir, cli+cliSuffix), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, exePath := range []string{
		filepath.Join(tmp, "AppData", "Local", "Programs", "cherry-studio", "Cherry Studio.exe"),
		filepath.Join(tmp, "AppData", "Local", "Programs", "Magpie Desktop", "Magpie.exe"),
	} {
		if err := os.MkdirAll(filepath.Dir(exePath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exePath, []byte("MZ-mock"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{
		filepath.Join(tmp, ".codex"),
		filepath.Join(tmp, ".claude"),
		filepath.Join(tmp, ".gemini"),
		cherryUserDataDir(),
		filepath.Join(tmp, ".config", "magpie"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Gemini CLI 探测依赖 ~/.gemini/settings.json（避免把 Antigravity 共用的 ~/.gemini 误判为 Gemini CLI）
	if err := os.WriteFile(filepath.Join(tmp, ".gemini", "settings.json"), []byte(`{"theme":"Default"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. 无 KEY 时返回 400
	wNoKey := httptest.NewRecorder()
	apiPlatformApplyInstalled(wNoKey, httptest.NewRequest(http.MethodPost, "/api/platform/apply-installed", strings.NewReader(`{}`)))
	if wNoKey.Code != http.StatusBadRequest || !strings.Contains(wNoKey.Body.String(), "KEY") {
		t.Fatalf("expected 400 when no key exists, got code=%d body=%s", wNoKey.Code, wNoKey.Body.String())
	}

	type applyResp struct {
		OK           bool                    `json:"ok"`
		Endpoint     string                  `json:"endpoint"`
		Applied      []applyInstalledItem    `json:"applied"`
		MissingGroup []applyMissingGroupItem `json:"missingGroup"`
		ManualNeeded []applyInstalledItem    `json:"manualNeeded"`
		Failed       []applyInstalledItem    `json:"failed"`
		Skipped      []applyInstalledItem    `json:"skipped"`
	}
	callApply := func(body any) applyResp {
		t.Helper()
		raw, _ := json.Marshal(body)
		secured := withSecurity("127.0.0.1:0", buildMux())
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/platform/apply-installed", bytes.NewReader(raw))
		req.Host = "127.0.0.1:0"
		req.Header.Set("X-AG-Token", sessionToken)
		w := httptest.NewRecorder()
		secured.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("apply-installed failed: code=%d body=%s", w.Code, w.Body.String())
		}
		var out applyResp
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode failed: %v body=%s", err, w.Body.String())
		}
		return out
	}

	// 2. 跨组隔离保护：凭证池中仅有 openai 分组 KEY 时，仅 codex 写入，claude 与 antigravity 绝不写入并归入 missingGroup
	keyOAI := "sk-oai-" + strings.Repeat("1", 12)
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "k-oai", Label: "OpenAI 组", Key: keyOAI, GroupPlatform: "openai", GroupName: "OpenAI 极速"}}
	cfg.CurrentID = "k-oai"
	cfg.Endpoint = "https://api.ohlaoai.com"
	cfg.PlatformModes = map[string]string{"gemini": "official"}
	cfg.PlatformKeys = map[string]string{"claude": "k-oai"} // 故意把 openai KEY 错绑到 claude，验证拦截！
	setMu.Unlock()

	r1 := callApply(map[string]any{})
	if !r1.OK {
		t.Fatalf("expected ok=true, got %+v", r1)
	}
	applied1 := map[string]bool{}
	for _, it := range r1.Applied {
		applied1[it.ID] = true
	}
	missing1 := map[string]applyMissingGroupItem{}
	for _, it := range r1.MissingGroup {
		missing1[it.Platform] = it
	}
	manual1 := map[string]bool{}
	for _, it := range r1.ManualNeeded {
		manual1[it.ID] = true
	}
	skipped1 := map[string]bool{}
	for _, it := range r1.Skipped {
		skipped1[it.ID] = true
	}

	if !applied1["codex"] {
		t.Fatalf("expected codex in applied, got %+v", r1.Applied)
	}
	if applied1["claude"] || applied1["antigravity"] {
		t.Fatalf("SECURITY/GROUP VIOLATION: claude or antigravity must NEVER be written with openai key! applied=%+v", r1.Applied)
	}
	if mg, ok := missing1["claude"]; !ok || mg.RequiredGroup != "anthropic" {
		t.Fatalf("expected claude in missingGroup(anthropic), got %+v", r1.MissingGroup)
	}
	if mg, ok := missing1["antigravity"]; !ok || mg.RequiredGroup != "antigravity" {
		t.Fatalf("expected antigravity in missingGroup(antigravity), got %+v", r1.MissingGroup)
	}
	if !skipped1["gemini"] {
		t.Fatalf("expected official-mode gemini in skipped, got %+v", r1.Skipped)
	}
	if !manual1["cherry"] || !manual1["magpie"] {
		t.Fatalf("expected cherry & cli-less magpie in manualNeeded, got %+v", r1.ManualNeeded)
	}
	if exists(filepath.Join(tmp, ".claude", "settings.json")) {
		t.Fatalf("claude settings.json must NOT be created when only openai key exists")
	}
	if exists(filepath.Join(tmp, ".pi", "agent", "models.json")) {
		t.Fatalf("uninstalled pi must NOT be touched")
	}

	// 3. 验证无分组标签手动 KEY 在批量模式下绝不盲目广播跨端写入
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "k-untagged", Label: "手动贴入", Key: "sk-untagged-9999"}}
	cfg.CurrentID = "k-untagged"
	cfg.PlatformKeys = map[string]string{}
	setMu.Unlock()

	rUntagged := callApply(map[string]any{"targets": []string{"codex", "claude"}})
	if len(rUntagged.Applied) != 0 || len(rUntagged.MissingGroup) != 2 {
		t.Fatalf("untagged key must NOT broadcast across multiple platforms: applied=%+v missing=%+v", rUntagged.Applied, rUntagged.MissingGroup)
	}

	// 4. 多分组精准匹配：池里同时有 openai + anthropic + gemini 分组 KEY，一次调用精准各写各的、互不串组！
	keyAnt := "sk-ant-" + strings.Repeat("2", 12)
	keyGem := "sk-gem-" + strings.Repeat("3", 12)
	setMu.Lock()
	cfg.Keys = []keyEntry{
		{ID: "k-oai", Label: "OpenAI 组", Key: keyOAI, GroupPlatform: "openai", GroupName: "OpenAI"},
		{ID: "k-ant", Label: "Anthropic 组", Key: keyAnt, GroupPlatform: "anthropic", GroupName: "Anthropic"},
		{ID: "k-gem", Label: "Gemini 组", Key: keyGem, GroupPlatform: "gemini", GroupName: "Gemini"},
	}
	cfg.CurrentID = "k-oai"
	cfg.PlatformKeys = map[string]string{}
	setMu.Unlock()

	r2 := callApply(map[string]any{
		"targets":      []string{"codex", "claude", "gemini"},
		"forceGateway": true,
	})
	if !r2.OK || len(r2.Applied) != 3 || len(r2.MissingGroup) != 0 {
		t.Fatalf("expected all 3 matched groups applied cleanly, got %+v", r2)
	}
	if !strings.Contains(readFileString(filepath.Join(tmp, ".codex", "auth.json")), keyOAI) &&
		!strings.Contains(readFileString(filepath.Join(tmp, ".codex", "config.toml")), keyOAI) {
		t.Fatalf("expected codex configured with openai key")
	}
	claudeCfg := readFileString(filepath.Join(tmp, ".claude", "settings.json"))
	if !strings.Contains(claudeCfg, keyAnt) || strings.Contains(claudeCfg, keyOAI) {
		t.Fatalf("expected claude configured strictly with anthropic key, got:\n%s", claudeCfg)
	}
	geminiEnv := readFileString(filepath.Join(tmp, ".gemini", ".env"))
	if !strings.Contains(geminiEnv, keyGem) || strings.Contains(geminiEnv, keyOAI) {
		t.Fatalf("expected gemini configured strictly with gemini key, got:\n%s", geminiEnv)
	}

	// 5. 验证 /api/state 完整透出 keys[*].groupPlatform / groupName 与 platforms[*].requiredGroup / requiredGroupLabel
	wState := httptest.NewRecorder()
	apiState(wState, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	if wState.Code != http.StatusOK {
		t.Fatalf("GET /api/state failed: %d", wState.Code)
	}
	var st struct {
		Version string `json:"version"`
		Keys    []struct {
			ID            string `json:"id"`
			GroupPlatform string `json:"groupPlatform"`
			GroupName     string `json:"groupName"`
		} `json:"keys"`
		Platforms []struct {
			ID                 string `json:"id"`
			RequiredGroup      string `json:"requiredGroup"`
			RequiredGroupLabel string `json:"requiredGroupLabel"`
		} `json:"platforms"`
	}
	if err := json.Unmarshal(wState.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Version != version {
		t.Fatalf("expected version=%s, got %q", version, st.Version)
	}
	gotKeyGrps := map[string]string{}
	for _, k := range st.Keys {
		gotKeyGrps[k.ID] = k.GroupPlatform
	}
	if gotKeyGrps["k-oai"] != "openai" || gotKeyGrps["k-ant"] != "anthropic" || gotKeyGrps["k-gem"] != "gemini" {
		t.Fatalf("unexpected keys groupPlatform in /api/state: %+v", st.Keys)
	}
	gotPlatGrps := map[string]string{}
	for _, p := range st.Platforms {
		gotPlatGrps[p.ID] = p.RequiredGroup
	}
	if gotPlatGrps["antigravity"] != "antigravity" || gotPlatGrps["claude"] != "anthropic" || gotPlatGrps["codex"] != "openai" || gotPlatGrps["gemini"] != "gemini" || gotPlatGrps["opencode"] != "multi" {
		t.Fatalf("unexpected platforms requiredGroup in /api/state: %+v", gotPlatGrps)
	}
}
