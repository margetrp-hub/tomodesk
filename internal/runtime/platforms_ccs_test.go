package runtime

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func setupCCSPlatformTestEnv(t *testing.T) (tmpRoot, homePath, roamingDir, localDir string) {
	t.Helper()
	tmpRoot, roamingDir, localDir = setupBeginnerPlatformTestEnv(t)
	homePath = filepath.Join(tmpRoot, "home")

	for _, k := range []string{
		"AG_ZED_CONFIG_DIR",
		"AG_ZED_BIN",
		"AG_ROO_PROFILE_PATH",
		"AG_OHLAO_HOME",
		"AG_ROO_CURSOR_SETTINGS",
		"AG_ROO_VSCODE_SETTINGS",
		"AG_ROO_EDITOR_BIN",
		"OPENCLAW_HOME",
		"AG_OPENCLAW_BIN",
		"FACTORY_HOME",
		"AG_DROID_BIN",
		"QWEN_HOME",
		"AG_QWEN_BIN",
		"CODEBUDDY_CONFIG_DIR",
		"AG_CODEBUDDY_BIN",
		"KIMI_HOME",
		"AG_KIMI_BIN",
		"AIDER_CONF_PATH",
		"AG_AIDER_BIN",
	} {
		t.Setenv(k, "")
	}

	setMu.Lock()
	cfg.Keys = []keyEntry{{ID: "kccs", Key: "sk-mockccs-key-0001", Label: "CCS主力"}}
	cfg.CurrentID = "kccs"
	cfg.Endpoint = "https://api.ohlaoai.com"
	cfg.Endpoints = []string{"https://api.ohlaoai.com"}
	setMu.Unlock()

	return tmpRoot, homePath, roamingDir, localDir
}

func assertZeroBOMAnd0600(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
			t.Fatalf("%s must not start with UTF-8 BOM", p)
		}
		if runtime.GOOS != "windows" {
			st, err := os.Stat(p)
			if err != nil {
				t.Fatalf("stat %s: %v", p, err)
			}
			if st.Mode().Perm() != 0o600 {
				t.Fatalf("%s perm = %o, want 0600", p, st.Mode().Perm())
			}
		}
	}
}

func TestZedAdapterJSONCSecretFreeAndUserEnvHook(t *testing.T) {
	tmpRoot, _, _, _ := setupCCSPlatformTestEnv(t)
	zedDir := filepath.Join(tmpRoot, "zed-cfg")
	t.Setenv("AG_ZED_CONFIG_DIR", zedDir)
	if err := os.MkdirAll(zedDir, 0o700); err != nil {
		t.Fatal(err)
	}

	fakeZedExe := filepath.Join(tmpRoot, "bin", "Zed.exe")
	if err := os.MkdirAll(filepath.Dir(fakeZedExe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fakeZedExe, []byte("MZ-zed"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AG_ZED_BIN", fakeZedExe)
	if got := DetectPlatformExecutable("zed"); got != fakeZedExe {
		t.Fatalf("DetectPlatformExecutable(zed) = %q, want %q", got, fakeZedExe)
	}

	// 预置带 BOM + 行注释 + 块注释 + 尾随逗号 + 其他语言模型供应商的 Zed settings.json
	origZedJSONC := "\xEF\xBB\xBF{\n" +
		"  // 用户自定义字体与主题\n" +
		"  \"buffer_font_size\": 15,\n" +
		"  /* 保留已有 Ollama 供应商 */\n" +
		"  \"language_models\": {\n" +
		"    \"openai_compatible\": {\n" +
		"      \"Ollama\": {\n" +
		"        \"api_url\": \"http://127.0.0.1:11434/v1\",\n" +
		"      },\n" +
		"    },\n" +
		"  },\n" +
		"}\n"
	setPath := zedSettingsPath()
	if err := os.WriteFile(setPath, []byte(origZedJSONC), 0o600); err != nil {
		t.Fatal(err)
	}

	var hookSetName, hookSetVal, hookDeletedName string
	origSetHook := zedSetUserEnvHook
	origDelHook := zedDeleteUserEnvHook
	zedSetUserEnvHook = func(name, val string) error {
		hookSetName = name
		hookSetVal = val
		return nil
	}
	zedDeleteUserEnvHook = func(name string) error {
		hookDeletedName = name
		return nil
	}
	t.Cleanup(func() {
		zedSetUserEnvHook = origSetHook
		zedDeleteUserEnvHook = origDelHook
	})

	setMu.Lock()
	cfg.PlatformModels = map[string]string{"zed": "gpt-5.4"}
	setMu.Unlock()

	if err := ConfigureSinglePlatformDefault("zed"); err != nil {
		t.Fatalf("ConfigureSinglePlatformDefault(zed) failed: %v", err)
	}

	envPath := zedEnvFilePath()
	assertZeroBOMAnd0600(t, setPath, envPath)
	if !hasBackup(setPath) {
		t.Fatalf("expected .bak-ohlao for Zed settings.json")
	}

	rawAfter := readFileString(setPath)
	// 核心安全断言：settings.json 绝不写入明文 API Key！
	if strings.Contains(rawAfter, "sk-mockccs-key-0001") {
		t.Fatalf("Zed settings.json must NOT contain plaintext API key:\n%s", rawAfter)
	}
	if !strings.Contains(rawAfter, "// 用户自定义字体与主题") || !strings.Contains(rawAfter, "/* 保留已有 Ollama 供应商 */") {
		t.Fatalf("expected JSONC comments preserved in Zed settings.json:\n%s", rawAfter)
	}

	parsed, err := ccsReadJSONCMap(setPath)
	if err != nil {
		t.Fatalf("parse patched Zed JSONC: %v\n%s", err, rawAfter)
	}
	if parsed["buffer_font_size"] != float64(15) {
		t.Fatalf("expected buffer_font_size=15 preserved: %+v", parsed)
	}
	oc := parsed["language_models"].(map[string]any)["openai_compatible"].(map[string]any)
	if oc["Ollama"] == nil {
		t.Fatalf("expected Ollama provider preserved: %+v", oc)
	}
	ohlao := oc["OHLAO"].(map[string]any)
	if ohlao["api_url"] != "https://api.ohlaoai.com/v1" {
		t.Fatalf("unexpected Zed OHLAO api_url: %+v", ohlao)
	}
	avail := ohlao["available_models"].([]any)
	if len(avail) == 0 {
		t.Fatalf("expected non-empty available_models")
	}
	firstMod := avail[0].(map[string]any)
	caps := firstMod["capabilities"].(map[string]any)
	if firstMod["name"] != "gpt-5.4" || firstMod["display_name"] != "OHLAO · gpt-5.4" ||
		firstMod["max_tokens"] != float64(200000) || firstMod["max_output_tokens"] != float64(16384) ||
		caps["tools"] != true || caps["images"] != true {
		t.Fatalf("unexpected Zed first model entry: %+v", firstMod)
	}

	// 验证 .ohlao.env、PlatformExtraLaunchEnv 与 Windows HKCU 钩子
	if hookSetName != "OHLAO_API_KEY" || hookSetVal != "sk-mockccs-key-0001" {
		t.Fatalf("unexpected zedSetUserEnvHook call: (%q, %q)", hookSetName, hookSetVal)
	}
	launchEnv := strings.Join(PlatformExtraLaunchEnv("zed"), "\n")
	if launchEnv != "OHLAO_API_KEY=sk-mockccs-key-0001" {
		t.Fatalf("PlatformExtraLaunchEnv(zed) = %q", launchEnv)
	}

	conf, hasBak, detail := detectPlatformConfigured("zed")
	if !conf || !hasBak || !strings.Contains(detail, "api.ohlaoai.com/v1") {
		t.Fatalf("detectPlatformConfigured(zed) = (%v, %v, %q)", conf, hasBak, detail)
	}

	// 验证无损还原（保留注释与 Ollama，清理 OHLAO 与 .ohlao.env，调用删除钩子）
	if err := restoreNonAGPlatform("zed"); err != nil {
		t.Fatalf("restoreNonAGPlatform(zed) failed: %v", err)
	}
	if hookDeletedName != "OHLAO_API_KEY" {
		t.Fatalf("expected zedDeleteUserEnvHook(OHLAO_API_KEY), got %q", hookDeletedName)
	}
	if exists(envPath) {
		t.Fatalf("expected .ohlao.env removed after restore")
	}
	restMap, err := ccsReadJSONCMap(setPath)
	if err != nil {
		t.Fatalf("parse restored Zed JSONC: %v", err)
	}
	restOC := restMap["language_models"].(map[string]any)["openai_compatible"].(map[string]any)
	if restOC["OHLAO"] != nil || restOC["Ollama"] == nil {
		t.Fatalf("unexpected restored Zed openai_compatible: %+v", restOC)
	}
	if confAfter, _, _ := detectPlatformConfigured("zed"); confAfter {
		t.Fatalf("expected Zed configured=false after restore")
	}

	// 验证受限沙箱 / 企业组策略拒绝写 HKCU\Environment (Access is denied) 时非致命降级，不阻断批量导入
	zedSetUserEnvHook = func(name, val string) error {
		return errors.New("Access is denied.")
	}
	if err := ConfigureSinglePlatformDefault("zed"); err != nil {
		t.Fatalf("expected non-fatal fallback when HKCU\\Environment returns Access is denied, got: %v", err)
	}
	if confDenied, _, _ := detectPlatformConfigured("zed"); !confDenied {
		t.Fatalf("expected Zed configured=true via .ohlao.env fallback when registry write denied")
	}
	if gotEnv := strings.Join(PlatformExtraLaunchEnv("zed"), "\n"); gotEnv != "OHLAO_API_KEY=sk-mockccs-key-0001" {
		t.Fatalf("expected PlatformExtraLaunchEnv(zed) intact under registry denial, got %q", gotEnv)
	}
	if err := restoreNonAGPlatform("zed"); err != nil {
		t.Fatalf("restoreNonAGPlatform(zed) after denial fallback failed: %v", err)
	}
}

func TestRooCodeDualProtocolProfileAndEditorJSONCSecretFree(t *testing.T) {
	tmpRoot, _, _, _ := setupCCSPlatformTestEnv(t)
	profPath := filepath.Join(tmpRoot, "ohlao-home", "profiles", "roo-code-provider.json")
	cursorSetPath := filepath.Join(tmpRoot, "Cursor", "User", "settings.json")
	vscodeSetPath := filepath.Join(tmpRoot, "Code", "User", "settings.json")
	t.Setenv("AG_ROO_PROFILE_PATH", profPath)
	t.Setenv("AG_ROO_CURSOR_SETTINGS", cursorSetPath)
	t.Setenv("AG_ROO_VSCODE_SETTINGS", vscodeSetPath)

	if err := os.MkdirAll(filepath.Dir(cursorSetPath), 0o700); err != nil {
		t.Fatal(err)
	}
	origCursorJSONC := "{\n  // Cursor 用户原有注释\n  \"editor.fontSize\": 14,\n  \"cline.openAiModelId\": \"user-orig-model\"\n}\n"
	if err := os.WriteFile(cursorSetPath, []byte(origCursorJSONC), 0o600); err != nil {
		t.Fatal(err)
	}

	setMu.Lock()
	cfg.PlatformProtos = map[string]string{"roo-code": "anthropic"}
	cfg.PlatformModels = map[string]string{"roo-code": "claude-opus-4-6"}
	setMu.Unlock()

	if err := ConfigureSinglePlatformDefault("cline"); err != nil {
		t.Fatalf("ConfigureSinglePlatformDefault(cline -> roo-code) failed: %v", err)
	}

	assertZeroBOMAnd0600(t, profPath, cursorSetPath, vscodeSetPath)
	if !hasBackup(cursorSetPath) {
		t.Fatalf("expected .bak-ohlao for Cursor User/settings.json")
	}

	// 1. 校验 0600 导入包同时具备 OpenAI-Compatible 与 Anthropic 双协议配置
	profMap, err := readJSONMap(profPath)
	if err != nil {
		t.Fatal(err)
	}
	pp := profMap["providerProfiles"].(map[string]any)
	if pp["currentApiConfigName"] != "ohlao-anthropic" {
		t.Fatalf("expected currentApiConfigName=ohlao-anthropic, got %v", pp["currentApiConfigName"])
	}
	cfgs := pp["apiConfigs"].(map[string]any)
	oai := cfgs["ohlao-openai"].(map[string]any)
	ant := cfgs["ohlao-anthropic"].(map[string]any)
	if oai["openAiBaseUrl"] != "https://api.ohlaoai.com/v1" || oai["openAiApiKey"] != "sk-mockccs-key-0001" ||
		ant["anthropicBaseUrl"] != "https://api.ohlaoai.com" || ant["apiKey"] != "sk-mockccs-key-0001" ||
		ant["apiModelId"] != "claude-opus-4-6" {
		t.Fatalf("unexpected roo-code providerProfiles: %+v", pp)
	}

	// 2. 校验共享编辑器 User/settings.json 保注释且零明文 API Key
	for _, editorPath := range []string{cursorSetPath, vscodeSetPath} {
		rawEd := readFileString(editorPath)
		if strings.Contains(rawEd, "sk-mockccs-key-0001") {
			t.Fatalf("editor settings %s leaked plaintext API key:\n%s", editorPath, rawEd)
		}
	}
	if !strings.Contains(readFileString(cursorSetPath), "// Cursor 用户原有注释") {
		t.Fatalf("expected comments preserved in Cursor settings.json")
	}

	conf, hasBak, _ := detectPlatformConfigured("roo-code")
	if !conf || !hasBak {
		t.Fatalf("expected roo-code configured=true & hasBak=true, got (%v, %v)", conf, hasBak)
	}

	// 3. 还原：恢复 Cursor 原有 cline.openAiModelId，删除新增键并清理新建空 VS Code settings.json
	if err := restoreNonAGPlatform("roo-code"); err != nil {
		t.Fatalf("restoreNonAGPlatform(roo-code) failed: %v", err)
	}
	if exists(profPath) {
		t.Fatalf("expected roo-code-provider.json removed after restore")
	}
	if exists(vscodeSetPath) {
		t.Fatalf("expected newly-created empty vscode settings.json removed after restore")
	}
	restCursor, err := ccsReadJSONCMap(cursorSetPath)
	if err != nil {
		t.Fatalf("parse restored Cursor settings.json: %v", err)
	}
	if restCursor["editor.fontSize"] != float64(14) ||
		restCursor["cline.openAiModelId"] != "user-orig-model" ||
		restCursor["roo-cline.openAiBaseUrl"] != nil {
		t.Fatalf("unexpected restored Cursor settings.json: %+v", restCursor)
	}
	if confAfter, _, _ := detectPlatformConfigured("roo-code"); confAfter {
		t.Fatalf("expected roo-code configured=false after restore")
	}
}

func TestOpenClawAdapterJSONCMergeAndSurgicalRestore(t *testing.T) {
	tmpRoot, _, _, _ := setupCCSPlatformTestEnv(t)
	ocHome := filepath.Join(tmpRoot, "openclaw-home")
	t.Setenv("OPENCLAW_HOME", ocHome)
	if err := os.MkdirAll(ocHome, 0o700); err != nil {
		t.Fatal(err)
	}

	p := openclawConfigPath()
	origJSONC := `{
  // OpenClaw gateway & custom providers
  "gateway": { "port": 18789 },
  "models": {
    "providers": {
      "deepseek": {
        "baseUrl": "https://api.deepseek.com/v1",
        "api": "openai-completions",
      },
    },
  },
}
`
	if err := os.WriteFile(p, []byte(origJSONC), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := ConfigureSinglePlatformDefault("openclaw"); err != nil {
		t.Fatalf("ConfigureSinglePlatformDefault(openclaw) failed: %v", err)
	}
	assertZeroBOMAnd0600(t, p)

	rawAfter := readFileString(p)
	if !strings.Contains(rawAfter, "// OpenClaw gateway & custom providers") {
		t.Fatalf("expected JSONC comment preserved in openclaw.json:\n%s", rawAfter)
	}
	m, err := ccsReadJSONCMap(p)
	if err != nil {
		t.Fatalf("parse openclaw.json: %v\n%s", err, rawAfter)
	}
	modelsObj := m["models"].(map[string]any)
	if modelsObj["mode"] != "merge" {
		t.Fatalf("expected models.mode = merge, got %v", modelsObj["mode"])
	}
	provs := modelsObj["providers"].(map[string]any)
	if provs["deepseek"] == nil {
		t.Fatalf("expected deepseek provider preserved: %+v", provs)
	}
	ohlao := provs["ohlao"].(map[string]any)
	if ohlao["baseUrl"] != "https://api.ohlaoai.com/v1" ||
		ohlao["apiKey"] != "sk-mockccs-key-0001" ||
		ohlao["api"] != "openai-completions" {
		t.Fatalf("unexpected openclaw ohlao provider: %+v", ohlao)
	}

	conf, hasBak, _ := detectPlatformConfigured("openclaw")
	if !conf || !hasBak {
		t.Fatalf("expected openclaw configured=true & hasBak=true")
	}

	if err := restoreNonAGPlatform("openclaw"); err != nil {
		t.Fatalf("restoreNonAGPlatform(openclaw) failed: %v", err)
	}
	restMap, err := ccsReadJSONCMap(p)
	if err != nil {
		t.Fatalf("parse restored openclaw.json: %v", err)
	}
	restProvs := restMap["models"].(map[string]any)["providers"].(map[string]any)
	if restProvs["ohlao"] != nil || restProvs["deepseek"] == nil {
		t.Fatalf("unexpected restored openclaw providers: %+v", restProvs)
	}
	if confAfter, _, _ := detectPlatformConfigured("openclaw"); confAfter {
		t.Fatalf("expected openclaw configured=false after restore")
	}
}

func TestFactoryDroidAdapterProtocolsAndRestore(t *testing.T) {
	tmpRoot, _, _, _ := setupCCSPlatformTestEnv(t)
	fHome := filepath.Join(tmpRoot, "factory-home")
	t.Setenv("FACTORY_HOME", fHome)
	if err := os.MkdirAll(fHome, 0o700); err != nil {
		t.Fatal(err)
	}

	p := droidSettingsPath()
	origDroid := `{
  "soundEnabled": true,
  "customModels": [
    {
      "model": "local-llama",
      "displayName": "My Local Llama",
      "baseUrl": "http://127.0.0.1:8080/v1",
      "apiKey": "local-token",
      "provider": "generic-chat-completion-api"
    }
  ]
}
`
	if err := os.WriteFile(p, []byte(origDroid), 0o600); err != nil {
		t.Fatal(err)
	}

	// 验证 all 协议自动区分 anthropic (Claude) 与 generic-chat-completion-api (GPT/DeepSeek)
	if err := applyDroidPlatform("https://api.ohlaoai.com", "sk-mockccs-key-0001", "claude-sonnet-4-6", "all", []string{"claude-sonnet-4-6", "gpt-5.4"}); err != nil {
		t.Fatalf("applyDroidPlatform failed: %v", err)
	}
	assertZeroBOMAnd0600(t, p)

	m, err := ccsReadJSONCMap(p)
	if err != nil {
		t.Fatal(err)
	}
	if m["soundEnabled"] != true {
		t.Fatalf("expected soundEnabled preserved: %+v", m)
	}
	arr := m["customModels"].([]any)
	if len(arr) != 3 {
		t.Fatalf("expected 3 customModels (1 user + 2 OHLAO), got %d: %+v", len(arr), arr)
	}
	claudeItem := arr[1].(map[string]any)
	gptItem := arr[2].(map[string]any)
	if claudeItem["displayName"] != "[OHLAO] claude-sonnet-4-6" ||
		claudeItem["provider"] != "anthropic" ||
		claudeItem["baseUrl"] != "https://api.ohlaoai.com" ||
		claudeItem["maxOutputTokens"] != float64(64000) {
		t.Fatalf("unexpected Droid anthropic model item: %+v", claudeItem)
	}
	if gptItem["displayName"] != "[OHLAO] gpt-5.4" ||
		gptItem["provider"] != "generic-chat-completion-api" ||
		gptItem["baseUrl"] != "https://api.ohlaoai.com/v1" {
		t.Fatalf("unexpected Droid openai-compat model item: %+v", gptItem)
	}

	conf, hasBak, _ := detectPlatformConfigured("droid")
	if !conf || !hasBak {
		t.Fatalf("expected droid configured=true & hasBak=true")
	}

	if err := restoreNonAGPlatform("droid"); err != nil {
		t.Fatalf("restoreNonAGPlatform(droid) failed: %v", err)
	}
	restMap, err := ccsReadJSONCMap(p)
	if err != nil {
		t.Fatal(err)
	}
	restArr := restMap["customModels"].([]any)
	if len(restArr) != 1 || restArr[0].(map[string]any)["displayName"] != "My Local Llama" {
		t.Fatalf("expected only user customModel preserved after restore, got: %+v", restArr)
	}
	if confAfter, _, _ := detectPlatformConfigured("droid"); confAfter {
		t.Fatalf("expected droid configured=false after restore")
	}
}

func TestQwenAndCodeBuddyAdaptersLosslessMergeAndRestore(t *testing.T) {
	tmpRoot, _, _, _ := setupCCSPlatformTestEnv(t)
	qHome := filepath.Join(tmpRoot, "qwen-home")
	cbDir := filepath.Join(tmpRoot, "codebuddy-cfg")
	t.Setenv("QWEN_HOME", qHome)
	t.Setenv("CODEBUDDY_CONFIG_DIR", cbDir)
	if err := os.MkdirAll(qHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cbDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// 1. Qwen Code
	qPath := qwenSettingsPath()
	origQwen := `{
  "ui": { "theme": "GitHub" },
  "env": { "HTTP_PROXY": "http://127.0.0.1:7890" },
  "security": { "auth": { "selectedType": "qwen-oauth" } },
  "modelProviders": {
    "openai": [
      { "id": "qwen3-coder", "name": "DashScope", "baseUrl": "https://dashscope.aliyuncs.com/compatible-mode/v1", "envKey": "DASHSCOPE_KEY" }
    ]
  }
}`
	if err := os.WriteFile(qPath, []byte(origQwen), 0o600); err != nil {
		t.Fatal(err)
	}

	setMu.Lock()
	cfg.PlatformModels = map[string]string{
		"qwen":      "gpt-5.4",
		"codebuddy": "claude-sonnet-4-6",
	}
	setMu.Unlock()

	if err := ConfigureSinglePlatformDefault("qwen-code"); err != nil {
		t.Fatalf("ConfigureSinglePlatformDefault(qwen-code) failed: %v", err)
	}
	assertZeroBOMAnd0600(t, qPath)

	qm, err := readJSONMap(qPath)
	if err != nil {
		t.Fatal(err)
	}
	qEnv := qm["env"].(map[string]any)
	if qEnv["HTTP_PROXY"] != "http://127.0.0.1:7890" ||
		qEnv["OPENAI_API_KEY"] != "sk-mockccs-key-0001" ||
		qEnv["OPENAI_BASE_URL"] != "https://api.ohlaoai.com/v1" ||
		qEnv["OPENAI_MODEL"] != "gpt-5.4" {
		t.Fatalf("unexpected Qwen env: %+v", qEnv)
	}
	if qm["security"].(map[string]any)["auth"].(map[string]any)["selectedType"] != "openai" ||
		qm["model"].(map[string]any)["name"] != "gpt-5.4" {
		t.Fatalf("unexpected Qwen auth/model: %+v", qm)
	}
	qOpenAI := qm["modelProviders"].(map[string]any)["openai"].([]any)
	if len(qOpenAI) < 2 {
		t.Fatalf("expected OHLAO + DashScope in Qwen modelProviders.openai, got %+v", qOpenAI)
	}

	if conf, _, _ := detectPlatformConfigured("qwen"); !conf {
		t.Fatalf("expected qwen configured=true")
	}
	if err := restoreNonAGPlatform("qwen"); err != nil {
		t.Fatalf("restoreNonAGPlatform(qwen) failed: %v", err)
	}
	qRest, err := readJSONMap(qPath)
	if err != nil {
		t.Fatal(err)
	}
	if qRest["security"].(map[string]any)["auth"].(map[string]any)["selectedType"] != "qwen-oauth" ||
		qRest["env"].(map[string]any)["HTTP_PROXY"] != "http://127.0.0.1:7890" ||
		qRest["env"].(map[string]any)["OPENAI_API_KEY"] != nil {
		t.Fatalf("unexpected restored Qwen settings: %+v", qRest)
	}
	qRestArr := qRest["modelProviders"].(map[string]any)["openai"].([]any)
	if len(qRestArr) != 1 || qRestArr[0].(map[string]any)["name"] != "DashScope" {
		t.Fatalf("expected only DashScope preserved in Qwen, got: %+v", qRestArr)
	}

	// 2. CodeBuddy CLI
	cbPath := codebuddyModelsPath()
	origCB := `{
  "models": [
    {
      "id": "hunyuan-t1",
      "name": "Tencent Hunyuan",
      "vendor": "Tencent",
      "url": "https://api.hunyuan.cloud.tencent.com/v1/chat/completions"
    }
  ]
}`
	if err := os.WriteFile(cbPath, []byte(origCB), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := ConfigureSinglePlatformDefault("codebuddy"); err != nil {
		t.Fatalf("ConfigureSinglePlatformDefault(codebuddy) failed: %v", err)
	}
	assertZeroBOMAnd0600(t, cbPath)

	cbm, err := ccsReadJSONCMap(cbPath)
	if err != nil {
		t.Fatal(err)
	}
	cbArr := cbm["models"].([]any)
	if len(cbArr) < 2 {
		t.Fatalf("expected Tencent + OHLAO models in CodeBuddy: %+v", cbArr)
	}
	ohlaoCB := cbArr[1].(map[string]any)
	if ohlaoCB["vendor"] != "OHLAO" ||
		ohlaoCB["id"] != "claude-sonnet-4-6" ||
		ohlaoCB["name"] != "OHLAO · claude-sonnet-4-6" ||
		ohlaoCB["apiKey"] != "sk-mockccs-key-0001" ||
		ohlaoCB["url"] != "https://api.ohlaoai.com/v1/chat/completions" {
		t.Fatalf("unexpected CodeBuddy OHLAO entry: %+v", ohlaoCB)
	}

	if conf, _, _ := detectPlatformConfigured("codebuddy"); !conf {
		t.Fatalf("expected codebuddy configured=true")
	}
	if err := restoreNonAGPlatform("codebuddy"); err != nil {
		t.Fatalf("restoreNonAGPlatform(codebuddy) failed: %v", err)
	}
	cbRest, err := ccsReadJSONCMap(cbPath)
	if err != nil {
		t.Fatal(err)
	}
	cbRestArr := cbRest["models"].([]any)
	if len(cbRestArr) != 1 || cbRestArr[0].(map[string]any)["vendor"] != "Tencent" {
		t.Fatalf("expected only Tencent vendor preserved after CodeBuddy restore: %+v", cbRestArr)
	}
	if confAfter, _, _ := detectPlatformConfigured("codebuddy"); confAfter {
		t.Fatalf("expected codebuddy configured=false after restore")
	}
}

func TestKimiAndAiderAdaptersCommentPreservingAndRestore(t *testing.T) {
	tmpRoot, _, _, _ := setupCCSPlatformTestEnv(t)
	kimiHome := filepath.Join(tmpRoot, "kimi-home")
	aiderConf := filepath.Join(tmpRoot, ".aider.conf.yml")
	t.Setenv("KIMI_HOME", kimiHome)
	t.Setenv("AIDER_CONF_PATH", aiderConf)
	if err := os.MkdirAll(kimiHome, 0o700); err != nil {
		t.Fatal(err)
	}

	// 1. Kimi Code config.toml
	kPath := kimiConfigPath()
	origKimi := `# Kimi user config
default_model = "kimi-k2" # user comment

[providers.moonshot]
type = "kimi"
base_url = "https://api.moonshot.cn/v1"
`
	if err := os.WriteFile(kPath, []byte(origKimi), 0o600); err != nil {
		t.Fatal(err)
	}

	setMu.Lock()
	cfg.PlatformModels = map[string]string{
		"kimi":  "claude-sonnet-4-6",
		"aider": "claude-sonnet-4-6",
	}
	cfg.ClaudeSlots = map[string]string{"smallFast": "claude-haiku-4-5-20251001"}
	setMu.Unlock()

	if err := ConfigureSinglePlatformDefault("kimi"); err != nil {
		t.Fatalf("ConfigureSinglePlatformDefault(kimi) failed: %v", err)
	}
	assertZeroBOMAnd0600(t, kPath)

	rawKimi := readFileString(kPath)
	for _, must := range []string{
		"# Kimi user config",
		`default_model = "ohlao-main" # user comment`,
		"[providers.moonshot]",
		"[providers.ohlao]",
		`type = "openai_legacy"`,
		`base_url = "https://api.ohlaoai.com/v1"`,
		`api_key = "sk-mockccs-key-0001"`,
		"[models.ohlao-main]",
		`provider = "ohlao"`,
		`model = "claude-sonnet-4-6"`,
		"max_context_size = 200000",
	} {
		if !strings.Contains(rawKimi, must) {
			t.Fatalf("missing %q in patched Kimi config.toml:\n%s", must, rawKimi)
		}
	}
	if conf, hasBak, _ := detectPlatformConfigured("kimi"); !conf || !hasBak {
		t.Fatalf("expected kimi configured=true & hasBak=true")
	}

	if err := restoreNonAGPlatform("kimi"); err != nil {
		t.Fatalf("restoreNonAGPlatform(kimi) failed: %v", err)
	}
	restKimi := readFileString(kPath)
	if !strings.Contains(restKimi, `default_model = "kimi-k2" # user comment`) ||
		!strings.Contains(restKimi, "[providers.moonshot]") ||
		strings.Contains(restKimi, "[providers.ohlao]") ||
		strings.Contains(restKimi, "[models.ohlao-main]") {
		t.Fatalf("unexpected restored Kimi config.toml:\n%s", restKimi)
	}
	if confAfter, _, _ := detectPlatformConfigured("kimi"); confAfter {
		t.Fatalf("expected kimi configured=false after restore")
	}

	// 2. Aider ~/.aider.conf.yml
	origAider := "# User Aider preferences\nauto-commits: false\ndark-mode: true\n"
	if err := os.WriteFile(aiderConf, []byte(origAider), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := ConfigureSinglePlatformDefault("aider"); err != nil {
		t.Fatalf("ConfigureSinglePlatformDefault(aider) failed: %v", err)
	}
	assertZeroBOMAnd0600(t, aiderConf)

	rawAider := readFileString(aiderConf)
	for _, must := range []string{
		"# User Aider preferences",
		"auto-commits: false",
		"# BEGIN OHLAO MANAGED",
		"openai-api-base: https://api.ohlaoai.com/v1",
		"openai-api-key: sk-mockccs-key-0001",
		"model: openai/claude-sonnet-4-6",
		"weak-model: openai/claude-haiku-4-5-20251001",
		"# END OHLAO MANAGED",
	} {
		if !strings.Contains(rawAider, must) {
			t.Fatalf("missing %q in patched .aider.conf.yml:\n%s", must, rawAider)
		}
	}
	if conf, hasBak, _ := detectPlatformConfigured("aider"); !conf || !hasBak {
		t.Fatalf("expected aider configured=true & hasBak=true")
	}

	if err := restoreNonAGPlatform("aider"); err != nil {
		t.Fatalf("restoreNonAGPlatform(aider) failed: %v", err)
	}
	restAider := readFileString(aiderConf)
	if !strings.Contains(restAider, "# User Aider preferences") ||
		!strings.Contains(restAider, "auto-commits: false") ||
		strings.Contains(restAider, "# BEGIN OHLAO MANAGED") ||
		strings.Contains(restAider, "sk-mockccs-key-0001") {
		t.Fatalf("unexpected restored .aider.conf.yml:\n%s", restAider)
	}
	if confAfter, _, _ := detectPlatformConfigured("aider"); confAfter {
		t.Fatalf("expected aider configured=false after restore")
	}
}

func TestCCSAll18PlatformsConcurrentRace(t *testing.T) {
	tmpRoot, _, _, _ := setupCCSPlatformTestEnv(t)
	t.Setenv("AG_ZED_CONFIG_DIR", filepath.Join(tmpRoot, "race-zed"))
	t.Setenv("AG_ROO_PROFILE_PATH", filepath.Join(tmpRoot, "race-roo", "roo.json"))
	t.Setenv("OPENCLAW_HOME", filepath.Join(tmpRoot, "race-openclaw"))
	t.Setenv("FACTORY_HOME", filepath.Join(tmpRoot, "race-factory"))
	t.Setenv("QWEN_HOME", filepath.Join(tmpRoot, "race-qwen"))
	t.Setenv("CODEBUDDY_CONFIG_DIR", filepath.Join(tmpRoot, "race-codebuddy"))
	t.Setenv("KIMI_HOME", filepath.Join(tmpRoot, "race-kimi"))
	t.Setenv("AIDER_CONF_PATH", filepath.Join(tmpRoot, "race-aider.yml"))

	newIDs := []string{"zed", "roo-code", "openclaw", "droid", "qwen", "codebuddy", "kimi", "aider"}
	var wg sync.WaitGroup
	for i, pid := range newIDs {
		wg.Add(1)
		go func(idx int, id string) {
			defer wg.Done()
			if err := ConfigureSinglePlatformDefault(id); err != nil {
				t.Errorf("concurrent ConfigureSinglePlatformDefault(%s): %v", id, err)
				return
			}
			_ = collectPlatformsState()
			_ = DetectPlatformExecutable(id)
			_ = PlatformExtraLaunchEnv(id)
			if idx%2 == 0 {
				if err := restoreNonAGPlatform(id); err != nil {
					t.Errorf("concurrent restoreNonAGPlatform(%s): %v", id, err)
				}
			}
		}(i, pid)
	}
	wg.Wait()
}
