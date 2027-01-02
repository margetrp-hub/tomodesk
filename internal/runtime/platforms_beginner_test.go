package runtime

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func setupBeginnerPlatformTestEnv(t *testing.T) (tmpRoot, roamingDir, localDir string) {
	t.Helper()
	tmpRoot = t.TempDir()
	homePath := filepath.Join(tmpRoot, "home")
	roamingDir = filepath.Join(tmpRoot, "AppData", "Roaming")
	localDir = filepath.Join(tmpRoot, "AppData", "Local")
	for _, d := range []string{homePath, roamingDir, localDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", homePath)
	t.Setenv("USERPROFILE", homePath)
	t.Setenv("APPDATA", roamingDir)
	t.Setenv("AG_APPDATA", roamingDir)
	t.Setenv("XDG_CONFIG_HOME", roamingDir)
	t.Setenv("XDG_DATA_HOME", localDir)
	t.Setenv("LOCALAPPDATA", localDir)
	t.Setenv("NISOO_DATA_DIR", "")
	t.Setenv("ERDAI_DATA_DIR", "")
	t.Setenv("AG_NISOO_BIN", "")
	t.Setenv("NISOO_BIN", "")
	t.Setenv("AG_CHERRY_BIN", "")
	t.Setenv("AG_CHATBOX_BIN", "")
	t.Setenv("AG_CHATBOX_CONFIG", "")

	setMu.Lock()
	origCfg := cfg
	cfg = settings{
		Endpoint:  "https://api.ohlaoai.com",
		Endpoints: []string{"https://api.ohlaoai.com"},
		Mode:      "gateway",
	}
	setMu.Unlock()

	t.Cleanup(func() {
		setMu.Lock()
		cfg = origCfg
		setMu.Unlock()
	})
	return tmpRoot, roamingDir, localDir
}

func TestBeginnerAll11PlatformsMetadataAndGroups(t *testing.T) {
	setupBeginnerPlatformTestEnv(t)

	wantIDs := []string{
		"nisoo", "cherry", "chatbox",
		"antigravity", "codex", "opencode", "zed", "roo-code", "grok-build",
		"claude", "gemini", "openclaw", "droid", "qwen", "codebuddy", "kimi", "aider", "dsh", "magpie", "pi",
	}
	if len(platformRegistry) != len(wantIDs) {
		t.Fatalf("len(platformRegistry) = %d, want %d", len(platformRegistry), len(wantIDs))
	}

	bannedMarketingWords := []string{
		"新手首选", "装完即聊", "开箱即聊", "天花板", "克星", "超好用",
		"人气", "全能", "极速", "秒开", "秒级", "王牌", "风靡", "百万长文本", "神器",
	}
	mustHaveDesktopURL := map[string]bool{
		"nisoo": true, "cherry": true, "chatbox": true,
		"antigravity": true, "opencode": true, "zed": true, "roo-code": true,
		"claude": true, "codex": true, "magpie": true,
	}

	groupCount := map[string]int{}
	seen := map[string]bool{}
	for _, m := range platformRegistry {
		seen[m.ID] = true
		groupCount[m.Group]++
		if strings.TrimSpace(m.CategoryLabel) == "" ||
			strings.TrimSpace(m.BeginnerBadge) == "" ||
			strings.TrimSpace(m.PlainIntro) == "" ||
			strings.TrimSpace(m.ShortDesc) == "" ||
			strings.TrimSpace(m.InstallHint) == "" {
			t.Fatalf("platform %q missing beginner metadata: %+v", m.ID, m)
		}
		if !strings.HasPrefix(m.OfficialURL, "https://") || strings.Contains(strings.ToLower(m.OfficialURL), "npmjs.com") {
			t.Fatalf("platform %q invalid OfficialURL %q (must be real https website/github, never npmjs.com)", m.ID, m.OfficialURL)
		}
		if mustHaveDesktopURL[m.ID] {
			if !strings.HasPrefix(m.DesktopURL, "https://") || strings.Contains(strings.ToLower(m.DesktopURL), "npmjs.com") {
				t.Fatalf("platform %q expected valid https DesktopURL, got %q", m.ID, m.DesktopURL)
			}
		}
		allCopy := strings.Join([]string{m.CategoryLabel, m.BeginnerBadge, m.PlainIntro, m.ShortDesc, m.InstallHint}, " | ")
		for _, w := range bannedMarketingWords {
			if strings.Contains(allCopy, w) {
				t.Fatalf("platform %q contains banned exaggerated copy %q in %q", m.ID, w, allCopy)
			}
		}
		if !m.CanAutoInstall || !m.CanDirectLaunch {
			t.Fatalf("platform %q expected CanAutoInstall & CanDirectLaunch = true, got %+v", m.ID, m)
		}
		switch m.Group {
		case "chat":
			if m.CategoryLabel != "桌面对话" {
				t.Fatalf("chat platform %q CategoryLabel = %q, want 桌面对话", m.ID, m.CategoryLabel)
			}
		case "desktop":
			if m.CategoryLabel != "图形编程" {
				t.Fatalf("desktop platform %q CategoryLabel = %q, want 图形编程", m.ID, m.CategoryLabel)
			}
		case "cli":
			if m.CategoryLabel != "终端工具" {
				t.Fatalf("cli platform %q CategoryLabel = %q, want 终端工具", m.ID, m.CategoryLabel)
			}
		default:
			t.Fatalf("unexpected group %q on platform %q", m.Group, m.ID)
		}
	}
	for _, id := range wantIDs {
		if !seen[id] {
			t.Fatalf("missing required platform ID %q", id)
		}
	}
	if groupCount["chat"] != 3 || groupCount["desktop"] != 6 || groupCount["cli"] != 11 {
		t.Fatalf("unexpected group distribution: %+v", groupCount)
	}
	if !seen["dsh"] {
		t.Fatalf("dsh (DSH NEXT) must appear in active platformRegistry")
	}
	var codexFound bool
	for _, m := range platformRegistry {
		if m.ID == "codex" {
			codexFound = true
			if m.Group != "desktop" || m.CategoryLabel != "图形编程" {
				t.Fatalf("expected codex in desktop/图形编程, got %+v", m)
			}
		}
	}
	if !codexFound {
		t.Fatalf("expected codex in platformRegistry")
	}

	// 验证 GET /api/platforms JSON 字段完整透出（含 officialUrl / desktopUrl / 克制分组名）
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/platforms", nil)
	apiPlatforms(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("apiPlatforms HTTP %d", rec.Code)
	}
	var resp struct {
		Platforms []map[string]any `json:"platforms"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode apiPlatforms: %v", err)
	}
	if len(resp.Platforms) != len(wantIDs) {
		t.Fatalf("expected %d platforms in /api/platforms, got %d", len(wantIDs), len(resp.Platforms))
	}
	byID := map[string]map[string]any{}
	for _, p := range resp.Platforms {
		if id, ok := p["id"].(string); ok {
			byID[id] = p
		}
	}
	first := resp.Platforms[0]
	if first["id"] != "nisoo" || first["group"] != "chat" || first["categoryLabel"] != "桌面对话" ||
		first["plainIntro"] == "" || first["officialUrl"] == "" || first["desktopUrl"] == "" ||
		first["canAutoInstall"] != true || first["canDirectLaunch"] != true {
		t.Fatalf("unexpected JSON fields on nisoo state: %+v", first)
	}
	claudeJSON := byID["claude"]
	if claudeJSON["categoryLabel"] != "终端工具" ||
		claudeJSON["officialUrl"] != "https://claude.com/product/claude-code" ||
		claudeJSON["desktopUrl"] != "https://claude.ai/download" {
		t.Fatalf("unexpected JSON fields on claude state: %+v", claudeJSON)
	}
}

func TestNisooAdapterApplyDetectBackupAndRestore(t *testing.T) {
	_, _, localDir := setupBeginnerPlatformTestEnv(t)

	// 1. 验证托管安装路径 %LOCALAPPDATA%\OHLAO\apps\nisoo\Nisoo.exe 探测
	nisooExe := filepath.Join(localDir, "OHLAO", "apps", "nisoo", "Nisoo.exe")
	if err := os.MkdirAll(filepath.Dir(nisooExe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nisooExe, []byte("MZ-mock-nisoo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if gotExe := DetectPlatformExecutable("nisoo"); gotExe != nisooExe {
		t.Fatalf("DetectPlatformExecutable(nisoo) = %q, want %q", gotExe, nisooExe)
	}
	if !detectPlatformInstalled("nisoo") {
		t.Fatalf("expected detectPlatformInstalled(nisoo) == true")
	}

	// 2. 验证旧版 ErDai 数据目录兼容回退（当 Nisoo 目录尚不存在而 ErDai 存在时）
	var legacyDir string
	switch runtime.GOOS {
	case "windows":
		legacyDir = filepath.Join(localDir, "ErDai")
	case "darwin":
		legacyDir = filepath.Join(homeDir(), "Library", "Application Support", "ErDai")
	default:
		legacyDir = filepath.Join(localDir, "erdai")
	}
	if err := os.MkdirAll(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if gotDir := nisooDataDir(); gotDir != legacyDir {
		t.Fatalf("nisooDataDir() legacy fallback = %q, want %q", gotDir, legacyDir)
	}

	// 预置用户原有托管凭据（含注释与其他平台凭据）
	credPath := nisooManagedCredentialsPath()
	origCred := "# Managed credentials\nERDAI_DISCORD_BOT_TOKEN=discord-keep-001\nERDAI_MODEL_API_KEY=old-upstream-key\n"
	if err := os.WriteFile(credPath, []byte(origCred), 0o600); err != nil {
		t.Fatal(err)
	}

	const nisooSecret = "sk-mocknisoo-key-0001"
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "k1", Key: nisooSecret, Label: "主力"}}
	cfg.CurrentID = "k1"
	cfg.PlatformModels = map[string]string{"nisoo": "gpt-5.4"}
	setMu.Unlock()

	if err := ConfigureSinglePlatformDefault("nisoo"); err != nil {
		t.Fatalf("ConfigureSinglePlatformDefault(nisoo) failed: %v", err)
	}

	// 3. 验证 .bak-ohlao 备份、0600 权限、真实字段及 ohlao-provider.json 零密钥落盘
	provPath := nisooProviderConfigPath()
	if !hasBackup(credPath) {
		t.Fatalf("expected .bak-ohlao backup for managed-credentials.env")
	}
	if runtime.GOOS != "windows" {
		for _, p := range []string{credPath, backupPath(credPath), provPath} {
			if st, err := os.Stat(p); err == nil && st.Mode().Perm() != 0o600 {
				t.Fatalf("%s perm = %o, want 0600", p, st.Mode().Perm())
			}
		}
	}

	credRaw := readFileString(credPath)
	if !strings.Contains(credRaw, "# Managed credentials") || !strings.Contains(credRaw, "ERDAI_DISCORD_BOT_TOKEN=discord-keep-001") {
		t.Fatalf("expected comments and discord token preserved in managed-credentials.env:\n%s", credRaw)
	}
	parsedEnv := parseNisooManagedEnv(credRaw)
	if parsedEnv["ERDAI_MODEL_API_KEY"] != nisooSecret ||
		parsedEnv["ERDAI_QUICK_API_KEY"] != nisooSecret ||
		parsedEnv["OPENAI_API_KEY"] != nisooSecret ||
		parsedEnv["OPENAI_BASE_URL"] != "https://api.ohlaoai.com/v1" {
		t.Fatalf("unexpected Nisoo managed credentials: %+v", parsedEnv)
	}

	provRaw := readFileString(provPath)
	if strings.Contains(provRaw, nisooSecret) {
		t.Fatalf("ohlao-provider.json must store credentialRef only and never leak plaintext key:\n%s", provRaw)
	}
	provMap, err := readJSONMap(provPath)
	if err != nil {
		t.Fatal(err)
	}
	if provMap["providerPreset"] != "custom" ||
		provMap["protocol"] != "openai_chat_completion" ||
		provMap["apiBase"] != "https://api.ohlaoai.com/v1" ||
		provMap["credentialRef"] != "ERDAI_MODEL_API_KEY" ||
		provMap["model"] != "gpt-5.4" {
		t.Fatalf("unexpected Nisoo ohlao-provider.json: %+v", provMap)
	}

	conf, hasBak, detail := detectPlatformConfigured("nisoo")
	if !conf || !hasBak || !strings.Contains(detail, "api.ohlaoai.com/v1") {
		t.Fatalf("detectPlatformConfigured(nisoo) = (%v, %v, %q)", conf, hasBak, detail)
	}

	extraEnv := strings.Join(PlatformExtraLaunchEnv("nisoo"), "\n")
	if !strings.Contains(extraEnv, "ERDAI_QUICK_PROVIDER=custom") ||
		!strings.Contains(extraEnv, "ERDAI_QUICK_API_BASE=https://api.ohlaoai.com/v1") ||
		!strings.Contains(extraEnv, "ERDAI_QUICK_MODEL=gpt-5.4") {
		t.Fatalf("unexpected PlatformExtraLaunchEnv(nisoo): %s", extraEnv)
	}

	// 4. 验证一键无损还原
	if err := restoreNonAGPlatform("nisoo"); err != nil {
		t.Fatalf("restoreNonAGPlatform(nisoo) failed: %v", err)
	}
	if gotRestored := readFileString(credPath); gotRestored != origCred {
		t.Fatalf("managed-credentials.env not losslessly restored:\ngot:  %q\nwant: %q", gotRestored, origCred)
	}
	if exists(provPath) {
		t.Fatalf("expected ohlao-provider.json removed after restore")
	}
	if confAfter, _, _ := detectPlatformConfigured("nisoo"); confAfter {
		t.Fatalf("expected nisoo configured=false after restore")
	}
}

func TestCherryStudioDeeplinkMarkerAndZeroPlaintextSecret(t *testing.T) {
	_, _, localDir := setupBeginnerPlatformTestEnv(t)

	// 未安装 Cherry Studio 时必须拒绝写入已配置标记
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "k0", Key: "sk-precheck-0000", Label: "Pre"}}
	cfg.CurrentID = "k0"
	setMu.Unlock()
	if err := ConfigureSinglePlatformDefault("cherry"); err == nil {
		t.Fatalf("expected ConfigureSinglePlatformDefault(cherry) to fail when Cherry Studio is not installed")
	}
	if exists(cherryMarkerPath()) {
		t.Fatalf("cherry-studio.json marker must NOT be written when Cherry Studio is uninstalled")
	}

	cherryExe := filepath.Join(localDir, "Programs", "cherry-studio", "Cherry Studio.exe")
	if err := os.MkdirAll(filepath.Dir(cherryExe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cherryExe, []byte("MZ-mock-cherry"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := DetectPlatformExecutable("cherry"); got != cherryExe {
		t.Fatalf("DetectPlatformExecutable(cherry) = %q, want %q", got, cherryExe)
	}
	if !detectPlatformInstalled("cherry") {
		t.Fatalf("expected detectPlatformInstalled(cherry) == true")
	}

	// 拦截非法协议防注入
	for _, badURI := range []string{
		"https://evil.com",
		"cmd://calc.exe",
		"cherrystudio://providers/api-keys?v=1&data=abc\ninjected",
	} {
		if err := defaultOpenCherryURI(badURI); err == nil {
			t.Fatalf("expected defaultOpenCherryURI(%q) to fail", badURI)
		}
	}

	var capturedURI string
	prevOpen := openCherryURIFunc
	openCherryURIFunc = func(uri string) error {
		capturedURI = uri
		return nil
	}
	t.Cleanup(func() { openCherryURIFunc = prevOpen })

	const cherrySecret = "sk-mockcherry-key-0002"
	setMu.Lock()
	cfg.Endpoint = "https://cn.ohlaoai.com/v1/"
	cfg.Endpoints = []string{"https://cn.ohlaoai.com"}
	cfg.Keys = []keyEntry{{ID: "kc", Key: cherrySecret, Label: "CherryKey"}}
	cfg.CurrentID = "kc"
	setMu.Unlock()

	if err := ConfigureSinglePlatformDefault("cherry-studio"); err != nil {
		t.Fatalf("ConfigureSinglePlatformDefault(cherry-studio) failed: %v", err)
	}
	if capturedURI == "" {
		t.Fatalf("expected openCherryURIFunc to be invoked")
	}

	u, err := neturl.Parse(capturedURI)
	if err != nil {
		t.Fatalf("parse captured cherry URI: %v", err)
	}
	if u.Scheme != "cherrystudio" || u.Host != "providers" || u.Path != "/api-keys" || u.Query().Get("v") != "1" {
		t.Fatalf("unexpected cherry deeplink structure: %q", capturedURI)
	}
	decodedJSON, err := base64.StdEncoding.DecodeString(u.Query().Get("data"))
	if err != nil {
		t.Fatalf("base64 decode cherry data param: %v", err)
	}
	var payload map[string]string
	if err := json.Unmarshal(decodedJSON, &payload); err != nil {
		t.Fatalf("unmarshal cherry data JSON: %v", err)
	}
	if payload["id"] != "ohlao" ||
		payload["name"] != "OHLAO" ||
		payload["type"] != "openai" ||
		payload["baseUrl"] != "https://cn.ohlaoai.com/v1" ||
		payload["apiKey"] != cherrySecret {
		t.Fatalf("unexpected cherry deeplink payload: %+v", payload)
	}

	// 验证落盘标记文件绝不包含明文密钥
	markerRaw, err := os.ReadFile(cherryMarkerPath())
	if err != nil {
		t.Fatalf("cherry marker missing: %v", err)
	}
	if bytes.Contains(markerRaw, []byte(cherrySecret)) {
		t.Fatalf("cherry marker leaked plaintext secret:\n%s", string(markerRaw))
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(cherryMarkerPath()); err == nil && st.Mode().Perm() != 0o600 {
			t.Fatalf("cherry marker perm = %o, want 0600", st.Mode().Perm())
		}
	}

	conf, _, detail := detectPlatformConfigured("cherry")
	if !conf || !strings.Contains(detail, "cn.ohlaoai.com/v1") {
		t.Fatalf("detectPlatformConfigured(cherry) = (%v, %q)", conf, detail)
	}

	// 清除标记还原
	if err := restoreNonAGPlatform("cherry"); err != nil {
		t.Fatalf("restoreNonAGPlatform(cherry) failed: %v", err)
	}
	if exists(cherryMarkerPath()) {
		t.Fatalf("expected cherry marker deleted on restore")
	}
	if confAfter, _, _ := detectPlatformConfigured("cherry"); confAfter {
		t.Fatalf("expected cherry configured=false after restore")
	}
}

func TestChatboxAdapterLosslessMergeAndRestore(t *testing.T) {
	_, roamingDir, localDir := setupBeginnerPlatformTestEnv(t)

	chatboxExe := filepath.Join(localDir, "Programs", "Chatbox", "Chatbox.exe")
	if err := os.MkdirAll(filepath.Dir(chatboxExe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chatboxExe, []byte("MZ-mock-chatbox"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := DetectPlatformExecutable("chatbox"); got != chatboxExe {
		t.Fatalf("DetectPlatformExecutable(chatbox) = %q, want %q", got, chatboxExe)
	}

	cbPath := filepath.Join(roamingDir, "xyz.chatboxapp.app", "config.json")
	if gotPath := chatboxConfigPath(); gotPath != cbPath {
		t.Fatalf("chatboxConfigPath() = %q, want %q", gotPath, cbPath)
	}
	if err := os.MkdirAll(filepath.Dir(cbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	origCfgJSON := `{
  "deviceId": "dev-keep-999",
  "chat-sessions": [{"id": "s1", "name": "保留历史对话"}],
  "settings": {
    "theme": "dark",
    "aiProvider": "openai",
    "customProviders": [
      {
        "id": "custom-ollama",
        "name": "Local Ollama",
        "api": "openai",
        "apiHost": "http://127.0.0.1:11434/v1"
      }
    ]
  }
}`
	if err := os.WriteFile(cbPath, []byte(origCfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	const cbSecret = "sk-mockchatbox-key-0003"
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "kcb", Key: cbSecret, Label: "ChatboxKey"}}
	cfg.CurrentID = "kcb"
	cfg.PlatformModels = map[string]string{"chatbox": "claude-sonnet-4-6"}
	setMu.Unlock()

	if err := ConfigureSinglePlatformDefault("chatbox"); err != nil {
		t.Fatalf("ConfigureSinglePlatformDefault(chatbox) failed: %v", err)
	}
	if !hasBackup(cbPath) {
		t.Fatalf("expected .bak-ohlao backup for chatbox config.json")
	}
	if runtime.GOOS != "windows" {
		for _, p := range []string{cbPath, backupPath(cbPath)} {
			if st, err := os.Stat(p); err == nil && st.Mode().Perm() != 0o600 {
				t.Fatalf("%s perm = %o, want 0600", p, st.Mode().Perm())
			}
		}
	}

	m, err := readJSONMap(cbPath)
	if err != nil {
		t.Fatal(err)
	}
	if m["deviceId"] != "dev-keep-999" || m["chat-sessions"] == nil {
		t.Fatalf("expected deviceId and chat-sessions preserved: %+v", m)
	}
	settingsMap := m["settings"].(map[string]any)
	if settingsMap["theme"] != "dark" || settingsMap["aiProvider"] != chatboxOhlaoProviderID {
		t.Fatalf("unexpected chatbox settings: %+v", settingsMap)
	}
	customArr := settingsMap["customProviders"].([]any)
	if len(customArr) != 2 {
		t.Fatalf("expected 2 customProviders (existing + OHLAO), got %d: %+v", len(customArr), customArr)
	}
	ohlaoEntry := customArr[1].(map[string]any)
	if ohlaoEntry["id"] != chatboxOhlaoProviderID ||
		ohlaoEntry["name"] != "OHLAO" ||
		ohlaoEntry["apiHost"] != "https://api.ohlaoai.com/v1" ||
		ohlaoEntry["apiKey"] != cbSecret ||
		ohlaoEntry["model"] != "claude-sonnet-4-6" {
		t.Fatalf("unexpected chatbox OHLAO entry: %+v", ohlaoEntry)
	}

	conf, hasBak, detail := detectPlatformConfigured("chatbox")
	if !conf || !hasBak || !strings.Contains(detail, "api.ohlaoai.com/v1") {
		t.Fatalf("detectPlatformConfigured(chatbox) = (%v, %v, %q)", conf, hasBak, detail)
	}

	// 还原：清除 OHLAO 但保留原有对话记录、Local Ollama 与原 aiProvider="openai"
	if err := restoreNonAGPlatform("chatbox"); err != nil {
		t.Fatalf("restoreNonAGPlatform(chatbox) failed: %v", err)
	}
	restMap, err := readJSONMap(cbPath)
	if err != nil {
		t.Fatal(err)
	}
	restSettings := restMap["settings"].(map[string]any)
	if restSettings["aiProvider"] != "openai" || restSettings["theme"] != "dark" {
		t.Fatalf("expected aiProvider restored to openai & theme kept: %+v", restSettings)
	}
	restCustom := restSettings["customProviders"].([]any)
	if len(restCustom) != 1 || restCustom[0].(map[string]any)["id"] != "custom-ollama" {
		t.Fatalf("expected only custom-ollama kept after restore, got: %+v", restCustom)
	}
	if confAfter, _, _ := detectPlatformConfigured("chatbox"); confAfter {
		t.Fatalf("expected chatbox configured=false after restore")
	}
}

func TestPlatformConfigureSingleAndPortableCLIDetectionRace(t *testing.T) {
	_, _, localDir := setupBeginnerPlatformTestEnv(t)
	// 隔离 PATH，验证即使系统 PATH 为空也能探测便携托管目录 %LOCALAPPDATA%\OHLAO\runtime\npm-global
	t.Setenv("PATH", filepath.Join(localDir, "empty-path"))

	npmBinDir := filepath.Join(localDir, "OHLAO", "runtime", "npm-global")
	if runtime.GOOS != "windows" {
		npmBinDir = filepath.Join(homeDir(), ".local", "share", "ohlao", "runtime", "npm-global", "bin")
	}
	if err := os.MkdirAll(npmBinDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cliName := "claude"
	if runtime.GOOS == "windows" {
		cliName = "claude.cmd"
	}
	cliPath := filepath.Join(npmBinDir, cliName)
	if err := os.WriteFile(cliPath, []byte("@echo off\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	if got := DetectPlatformExecutable("claude-code"); got != cliPath {
		t.Fatalf("DetectPlatformExecutable(claude-code) = %q, want %q", got, cliPath)
	}
	if !detectPlatformInstalled("claude") {
		t.Fatalf("expected detectPlatformInstalled(claude) == true via portable npm-global")
	}

	// 未配置 Key 时调用 ConfigureSinglePlatformDefault 应返回清晰提示错误
	if err := ConfigureSinglePlatformDefault("chatbox"); err == nil || !strings.Contains(err.Error(), "API Key") {
		t.Fatalf("expected missing key error, got: %v", err)
	}
	if err := ConfigureSinglePlatformDefault("nonexistent-app"); err == nil {
		t.Fatalf("expected unknown platform error")
	}

	// 并发读写与探测 -race 验证
	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "kr", Key: "sk-mockrace-key-0009", Label: "Race"}}
	cfg.CurrentID = "kr"
	setMu.Unlock()

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = collectPlatformsState()
			_ = DetectPlatformExecutable("nisoo")
			_ = DetectPlatformExecutable("cherry")
			_ = DetectPlatformExecutable("chatbox")
			_ = DetectPlatformExecutable("claude")
			if idx%2 == 0 {
				_ = ConfigureSinglePlatformDefault("nisoo")
			}
		}(i)
	}
	wg.Wait()
}
