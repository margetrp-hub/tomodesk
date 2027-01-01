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
)

func resetTestState(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	roaming := filepath.Join(tmp, "AppData", "Roaming")
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("HOME", tmp)
	t.Setenv("APPDATA", roaming)
	t.Setenv("AG_APPDATA", roaming)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, ".config"))
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "AppData", "Local"))
	setMu.Lock()
	cfg = settings{
		Endpoint:  defaultEndpoint,
		Endpoints: []string{defaultEndpoint},
		Mode:      "gateway",
	}
	setMu.Unlock()
	return tmp
}

func TestClaudeAdapterApplyAndRestore(t *testing.T) {
	tmp := resetTestState(t)
	claudeFile := filepath.Join(tmp, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(claudeFile), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := `{
  "permissions": { "allow": ["Read"] },
  "env": {
    "ANTHROPIC_BASE_URL": "https://api.anthropic.com",
    "ANTHROPIC_API_KEY": "sk-ant-legacy-1234",
    "CUSTOM_KEEP": "yes"
  }
}`
	if err := os.WriteFile(claudeFile, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := applyNonAGPlatform("claude", "https://api.ohlaoai.com/", "sk-ohlao-claude-123", "claude", "anthropic", nil); err != nil {
		t.Fatalf("applyNonAGPlatform(claude) failed: %v", err)
	}
	if !hasBackup(claudeFile) {
		t.Fatalf("expected .bak-ohlao backup for claude settings.json")
	}

	m, err := readJSONMap(claudeFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m["permissions"]; !ok {
		t.Fatalf("expected existing permissions preserved")
	}
	envMap := m["env"].(map[string]any)
	if envMap["ANTHROPIC_BASE_URL"] != "https://api.ohlaoai.com" {
		t.Fatalf("unexpected ANTHROPIC_BASE_URL: %v", envMap["ANTHROPIC_BASE_URL"])
	}
	if envMap["ANTHROPIC_AUTH_TOKEN"] != "sk-ohlao-claude-123" {
		t.Fatalf("unexpected ANTHROPIC_AUTH_TOKEN: %v", envMap["ANTHROPIC_AUTH_TOKEN"])
	}
	if _, hasOld := envMap["ANTHROPIC_API_KEY"]; hasOld {
		t.Fatalf("expected conflicting ANTHROPIC_API_KEY removed")
	}
	if envMap["CUSTOM_KEEP"] != "yes" {
		t.Fatalf("expected CUSTOM_KEEP preserved")
	}

	// 再次写入：模拟 Claude Code 跑 GPT，配置主模型与 4 个槽位变量
	setMu.Lock()
	cfg.PlatformModels = map[string]string{"claude": "gpt-5.4"}
	cfg.ClaudeSlots = map[string]string{
		"opus":      "gpt-5.4",
		"sonnet":    "gpt-5.4",
		"haiku":     "gpt-5.4-mini",
		"smallFast": "gpt-5.4-mini",
	}
	setMu.Unlock()
	if err := applyNonAGPlatform("claude", "https://cn.ohlaoai.com", "sk-ohlao-claude-999", "claude", "anthropic", nil); err != nil {
		t.Fatal(err)
	}
	mGPT, _ := readJSONMap(claudeFile)
	gEnv := mGPT["env"].(map[string]any)
	if gEnv["ANTHROPIC_MODEL"] != "gpt-5.4" ||
		gEnv["ANTHROPIC_DEFAULT_OPUS_MODEL"] != "gpt-5.4" ||
		gEnv["ANTHROPIC_DEFAULT_SONNET_MODEL"] != "gpt-5.4" ||
		gEnv["ANTHROPIC_DEFAULT_HAIKU_MODEL"] != "gpt-5.4-mini" ||
		gEnv["ANTHROPIC_SMALL_FAST_MODEL"] != "gpt-5.4-mini" {
		t.Fatalf("expected Claude GPT model slot env vars written, got: %+v", gEnv)
	}
	bakRaw := readFileString(backupPath(claudeFile))
	if !strings.Contains(bakRaw, "sk-ant-legacy-1234") {
		t.Fatalf("expected initial backup preserved, got: %s", bakRaw)
	}

	// 还原官方配置：应清除全部 OHLAO 模型槽位并还原原值
	if err := restoreNonAGPlatform("claude"); err != nil {
		t.Fatalf("restoreNonAGPlatform(claude) failed: %v", err)
	}
	restored, err := readJSONMap(claudeFile)
	if err != nil {
		t.Fatal(err)
	}
	rEnv := restored["env"].(map[string]any)
	if rEnv["ANTHROPIC_BASE_URL"] != "https://api.anthropic.com" || rEnv["ANTHROPIC_API_KEY"] != "sk-ant-legacy-1234" {
		t.Fatalf("expected original claude env restored, got: %+v", rEnv)
	}
	for _, removedKey := range []string{"ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_SMALL_FAST_MODEL"} {
		if _, has := rEnv[removedKey]; has {
			t.Fatalf("expected %s removed after restore, got: %+v", removedKey, rEnv)
		}
	}
}

func TestCodexAdapterApplyAndRestore(t *testing.T) {
	tmp := resetTestState(t)
	codexDir := filepath.Join(tmp, "custom-codex")
	t.Setenv("CODEX_HOME", codexDir)
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}

	origToml := "# keep my comment\nmodel = \"gpt-5.4\"\nmodel_provider = \"openai\"\n\n[mcp_servers.fast]\ncommand = \"node.exe\"\n"
	origAuth := `{"tokens":{"access_token":"oauth-abc"}}`
	tomlPath := filepath.Join(codexDir, "config.toml")
	authPath := filepath.Join(codexDir, "auth.json")
	if err := os.WriteFile(tomlPath, []byte(origToml), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, []byte(origAuth), 0o600); err != nil {
		t.Fatal(err)
	}

	setMu.Lock()
	cfg.PlatformModels = map[string]string{"codex": "gpt-5.4-codex"}
	setMu.Unlock()
	if err := applyNonAGPlatform("codex", "https://api.ohlaoai.com", "sk-codex-123", "codex", "openai", nil); err != nil {
		t.Fatalf("applyNonAGPlatform(codex) failed: %v", err)
	}
	gotToml := readFileString(tomlPath)
	if !strings.Contains(gotToml, "# keep my comment") || !strings.Contains(gotToml, `model = "gpt-5.4-codex"`) || !strings.Contains(gotToml, `[mcp_servers.fast]`) {
		t.Fatalf("expected codex comments/custom model/mcp preserved, got:\n%s", gotToml)
	}
	if !hasTopLevelModelProvider(gotToml, "ohlao") || !strings.Contains(gotToml, `disable_response_storage = true`) || !strings.Contains(gotToml, `base_url = "https://api.ohlaoai.com/v1"`) || !strings.Contains(gotToml, `model_catalog_url = "https://api.ohlaoai.com/v1/models"`) || !strings.Contains(gotToml, `wire_api = "responses"`) || !strings.Contains(gotToml, "[features]") || !strings.Contains(gotToml, "api_key_model_discovery = true") || !strings.Contains(gotToml, "goals = true") {
		t.Fatalf("expected ohlao provider, catalog & [features] persistent flags injected in codex config.toml, got:\n%s", gotToml)
	}
	gotAuth, err := readJSONMap(authPath)
	if err != nil || gotAuth["OPENAI_API_KEY"] != "sk-codex-123" || gotAuth["auth_mode"] != "apikey" {
		t.Fatalf("unexpected codex auth.json: %+v err=%v", gotAuth, err)
	}

	if err := restoreNonAGPlatform("codex"); err != nil {
		t.Fatalf("restoreNonAGPlatform(codex) failed: %v", err)
	}
	restToml := readFileString(tomlPath)
	if strings.Contains(restToml, "[model_providers.ohlao]") || !hasTopLevelModelProvider(restToml, "openai") || !strings.Contains(restToml, `model = "gpt-5.4"`) {
		t.Fatalf("expected codex config.toml restored, got:\n%s", restToml)
	}
	if readFileString(authPath) != origAuth {
		t.Fatalf("expected codex auth.json restored to original OAuth, got: %s", readFileString(authPath))
	}
}

func TestPatchCodexTOML_MergesExistingFeaturesSection(t *testing.T) {
	orig := strings.Join([]string{
		`model = "gpt-6.3-astra"`,
		`model_provider = "openai"`,
		``,
		`[features]`,
		`# user feature comment`,
		`image_generation = true`,
		`api_key_model_discovery = false # old value`,
		``,
		`[mcp_servers.fast]`,
		`command = "node"`,
		``,
	}, "\n")
	got := patchCodexTOML(orig, "https://api.ohlaoai.com", "gpt-6.3-astra", "", "", false)
	for _, want := range []string{
		`# user feature comment`,
		`image_generation = true`,
		`api_key_model_discovery = true # old value`,
		`goals = true`,
		`[mcp_servers.fast]`,
		`model_catalog_url = "https://api.ohlaoai.com/v1/models"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in patched codex config.toml, got:\n%s", want, got)
		}
	}
	if strings.Count(got, "[features]") != 1 {
		t.Fatalf("expected exactly one [features] section, got:\n%s", got)
	}
}

func TestGeminiAdapterApplyAndRestore(t *testing.T) {
	tmp := resetTestState(t)
	gDir := filepath.Join(tmp, ".gemini")
	if err := os.MkdirAll(gDir, 0o755); err != nil {
		t.Fatal(err)
	}
	envPath := filepath.Join(gDir, ".env")
	setPath := filepath.Join(gDir, "settings.json")
	if err := os.WriteFile(envPath, []byte("# user comment\nKEEP_VAR=\"hello\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(setPath, []byte(`{"security":{"auth":{"selectedType":"oauth-personal"}},"theme":"Default"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := applyNonAGPlatform("gemini", "https://cn.ohlaoai.com", "sk-gemini-123", "gemini", "gemini", nil); err != nil {
		t.Fatalf("applyNonAGPlatform(gemini) failed: %v", err)
	}
	envMap := parseEnvLines(readFileString(envPath))
	if envMap["GOOGLE_GEMINI_BASE_URL"] != "https://cn.ohlaoai.com" || envMap["GEMINI_API_KEY"] != "sk-gemini-123" || envMap["KEEP_VAR"] != "hello" {
		t.Fatalf("unexpected gemini .env: %+v", envMap)
	}
	if !strings.Contains(readFileString(envPath), "# user comment") {
		t.Fatalf("expected comment kept in .env")
	}
	sm, _ := readJSONMap(setPath)
	if sm["security"].(map[string]any)["auth"].(map[string]any)["selectedType"] != "gemini-api-key" {
		t.Fatalf("expected selectedType=gemini-api-key")
	}

	if err := restoreNonAGPlatform("gemini"); err != nil {
		t.Fatal(err)
	}
	envAfter := parseEnvLines(readFileString(envPath))
	if envAfter["GOOGLE_GEMINI_BASE_URL"] != "" || envAfter["GEMINI_API_KEY"] != "" || envAfter["KEEP_VAR"] != "hello" {
		t.Fatalf("unexpected gemini .env after restore: %+v", envAfter)
	}
	smAfter, _ := readJSONMap(setPath)
	if smAfter["security"].(map[string]any)["auth"].(map[string]any)["selectedType"] != "oauth-personal" {
		t.Fatalf("expected selectedType restored to oauth-personal, got %+v", smAfter)
	}
}

func TestOpenCodeAdapterApplyAndRestore(t *testing.T) {
	resetTestState(t)
	ocPath := opencodeConfigPath()
	if err := os.MkdirAll(filepath.Dir(ocPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ocPath, []byte(`{"provider":{"anthropic":{"name":"Official"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. 全协议分流（all）：4 个家族分别按原生协议写入
	setMu.Lock()
	cfg.PlatformModels = map[string]string{"opencode": "gpt-5.4"}
	setMu.Unlock()
	mixed := []string{"claude-opus-4-6", "gpt-5.4", "gemini-2.5-pro", "deepseek-v3"}
	if err := applyNonAGPlatform("opencode", "https://api.ohlaoai.com", "sk-oc-123", "oc", "all", mixed); err != nil {
		t.Fatal(err)
	}
	m, _ := readJSONMap(ocPath)
	provs := m["provider"].(map[string]any)
	if _, ok := provs["anthropic"]; !ok {
		t.Fatalf("expected existing anthropic provider kept")
	}
	for _, reqKey := range []string{"ohlao-anthropic", "ohlao-openai", "ohlao-gemini", "ohlao-compat"} {
		if _, ok := provs[reqKey]; !ok {
			t.Fatalf("expected split provider %s in opencode.json, got keys=%+v", reqKey, provs)
		}
	}
	if provs["ohlao-anthropic"].(map[string]any)["npm"] != "@ai-sdk/anthropic" ||
		provs["ohlao-gemini"].(map[string]any)["options"].(map[string]any)["baseURL"] != "https://api.ohlaoai.com/v1beta" ||
		m["model"] != "ohlao-openai/gpt-5.4" {
		t.Fatalf("unexpected opencode all-mode config: %+v", m)
	}
	oaiModels := provs["ohlao-openai"].(map[string]any)["models"].(map[string]any)
	if oaiModels["gpt-5.4"].(map[string]any)["options"].(map[string]any)["store"] != false {
		t.Fatalf("expected store=false on opencode responses model")
	}

	// 2. 切换单协议（gemini）应自动清理旧的 4 个分流块
	if err := applyNonAGPlatform("opencode", "https://api.ohlaoai.com", "sk-oc-123", "oc", "gemini", []string{"gemini-2.5-pro"}); err != nil {
		t.Fatal(err)
	}
	m2, _ := readJSONMap(ocPath)
	provs2 := m2["provider"].(map[string]any)
	if _, hasOld := provs2["ohlao-openai"]; hasOld {
		t.Fatalf("expected old split provider removed when switching to single proto")
	}
	if provs2["ohlao"].(map[string]any)["npm"] != "@ai-sdk/google" {
		t.Fatalf("expected ohlao gemini provider, got %+v", provs2["ohlao"])
	}

	// 3. 还原应清除全部 ohlao* 块但保留已有 anthropic
	if err := restoreNonAGPlatform("opencode"); err != nil {
		t.Fatal(err)
	}
	mAfter, _ := readJSONMap(ocPath)
	provsAfter := mAfter["provider"].(map[string]any)
	for _, k := range ohlaoOpenCodeKeys {
		if _, has := provsAfter[k]; has {
			t.Fatalf("expected %s removed after restore", k)
		}
	}
	if _, ok := provsAfter["anthropic"]; !ok {
		t.Fatalf("expected existing anthropic provider preserved after restore")
	}
	if _, hasModel := mAfter["model"]; hasModel {
		t.Fatalf("expected ohlao default model removed")
	}
}

func TestMagpieAdapterApplyAndRestore(t *testing.T) {
	tmp := resetTestState(t)

	// 1. 验证带 KEY 与不带 KEY 的 magpie://import 链接参数
	uriWithKey := buildMagpieImportURL("https://api.ohlaoai.com", "https://ohlaoai.com/", "sk-mp-123", true)
	u1, err := neturl.Parse(uriWithKey)
	if err != nil || u1.Scheme != "magpie" || u1.Host != "import" {
		t.Fatalf("unexpected magpie uri: %q err=%v", uriWithKey, err)
	}
	q1 := u1.Query()
	if q1.Get("name") != "OHLAO" || q1.Get("id") != "ohlao" ||
		q1.Get("chat") != "https://api.ohlaoai.com/v1" ||
		q1.Get("responses") != "https://api.ohlaoai.com/v1" ||
		q1.Get("anthropic") != "https://api.ohlaoai.com" ||
		q1.Get("gemini") != "https://api.ohlaoai.com/v1beta" ||
		q1.Get("website") != "https://ohlaoai.com" ||
		q1.Get("keys") != "https://ohlaoai.com/keys" ||
		q1.Get("key") != "sk-mp-123" {
		t.Fatalf("unexpected magpie import query with key: %+v", q1)
	}

	uriNoKey := buildMagpieImportURL("https://cn.ohlaoai.com", "https://cn.ohlaoai.com/", "sk-mp-123", false)
	u2, err := neturl.Parse(uriNoKey)
	if err != nil {
		t.Fatal(err)
	}
	if u2.Query().Get("key") != "" {
		t.Fatalf("expected key omitted when includeKey=false, got %q", u2.Query().Get("key"))
	}

	// 2. 验证 deeplink 模式只唤起协议且不篡改本地 providers.json
	mpPath := magpieProvidersPath()
	if err := os.MkdirAll(filepath.Dir(mpPath), 0o755); err != nil {
		t.Fatal(err)
	}
	origJSON := `{"providers":[{"id":"deepseek","name":"DeepSeek"}],"order":["deepseek"]}`
	if err := os.WriteFile(mpPath, []byte(origJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	var openedURI string
	prevOpen := openURIFunc
	openURIFunc = func(uri string) error {
		openedURI = uri
		return nil
	}
	t.Cleanup(func() { openURIFunc = prevOpen })

	if err := applyMagpiePlatform("https://api.ohlaoai.com", "https://ohlaoai.com/", "sk-mp-123", "deeplink", true); err != nil {
		t.Fatalf("deeplink apply failed: %v", err)
	}
	if openedURI != uriWithKey {
		t.Fatalf("expected opened URI %q, got %q", uriWithKey, openedURI)
	}
	if got := readFileString(mpPath); got != origJSON {
		t.Fatalf("deeplink mode must not directly rewrite providers.json, got: %s", got)
	}

	// 3. 验证 CLI 静默模式（import -y）与还原（provider rm ohlao）
	stubDir := filepath.Join(tmp, "magpie-stub")
	if err := os.MkdirAll(stubDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(stubDir, "calls.log")
	stubSrc := filepath.Join(stubDir, "main.go")
	stubExe := filepath.Join(stubDir, "magpie.exe")
	srcBody := `package main
import (
	"os"
	"strings"
)
func main() {
	f, err := os.OpenFile(os.Getenv("AG_STUB_LOG"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		os.Exit(2)
	}
	defer f.Close()
	_, _ = f.WriteString(strings.Join(os.Args[1:], "|") + "\n")
}
`
	if err := os.WriteFile(stubSrc, []byte(srcBody), 0o644); err != nil {
		t.Fatal(err)
	}
	buildCmd := hiddenCmd("go", "build", "-o", stubExe, stubSrc)
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build magpie stub exe failed: %v\n%s", err, string(out))
	}
	t.Setenv("AG_STUB_LOG", logFile)
	t.Setenv("AG_MAGPIE_BIN", stubExe)

	if err := applyMagpiePlatform("https://api.ohlaoai.com", "https://ohlaoai.com/", "sk-mp-123", "cli", true); err != nil {
		t.Fatalf("cli apply failed: %v", err)
	}
	if err := restoreNonAGPlatform("magpie"); err != nil {
		t.Fatalf("cli restore failed: %v", err)
	}
	calls := readFileString(logFile)
	if !strings.Contains(calls, "import|-y|magpie://import?") || !strings.Contains(calls, "provider|rm|ohlao") {
		t.Fatalf("unexpected magpie CLI invocations:\n%s", calls)
	}
}

func TestPiAdapterApplyAndRestore(t *testing.T) {
	tmp := resetTestState(t)
	piDir := filepath.Join(tmp, "pi-agent")
	t.Setenv("PI_CODING_AGENT_DIR", piDir)
	if err := os.MkdirAll(piDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mPath := filepath.Join(piDir, "models.json")
	sPath := filepath.Join(piDir, "settings.json")
	if err := os.WriteFile(mPath, []byte(`{"providers":{"local":{"baseUrl":"http://localhost:11434/v1"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sPath, []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	setMu.Lock()
	cfg.PlatformModels = map[string]string{"pi": "gemini-2.5-pro"}
	setMu.Unlock()
	mixed := []string{"claude-opus-4-6", "gpt-5.4", "gemini-2.5-pro", "deepseek-v3"}
	if err := applyNonAGPlatform("pi", "https://api.ohlaoai.com", "sk-pi-123", "pi", "all", mixed); err != nil {
		t.Fatal(err)
	}
	mm, _ := readJSONMap(mPath)
	provs := mm["providers"].(map[string]any)
	if _, ok := provs["local"]; !ok {
		t.Fatalf("expected local provider kept in pi models.json")
	}
	for _, k := range []string{"ohlao-claude", "ohlao-openai", "ohlao-gemini", "ohlao-chat"} {
		if _, ok := provs[k]; !ok {
			t.Fatalf("expected %s in pi models.json, got %+v", k, provs)
		}
	}
	if provs["ohlao-gemini"].(map[string]any)["api"] != "google-generative-ai" || provs["ohlao-openai"].(map[string]any)["api"] != "openai-responses" {
		t.Fatalf("unexpected pi protocol mappings: %+v", provs)
	}
	sm, _ := readJSONMap(sPath)
	if sm["defaultProvider"] != "ohlao-gemini" || sm["defaultModel"] != "gemini-2.5-pro" || sm["theme"] != "dark" {
		t.Fatalf("unexpected pi settings.json: %+v", sm)
	}

	if err := restoreNonAGPlatform("pi"); err != nil {
		t.Fatal(err)
	}
	mmAfter, _ := readJSONMap(mPath)
	provsAfter := mmAfter["providers"].(map[string]any)
	for _, k := range ohlaoPiKeys {
		if _, has := provsAfter[k]; has {
			t.Fatalf("expected %s removed after restore", k)
		}
	}
	if _, hasLocal := provsAfter["local"]; !hasLocal {
		t.Fatalf("expected local provider preserved")
	}
	smAfter, _ := readJSONMap(sPath)
	if _, hasDef := smAfter["defaultProvider"]; hasDef || smAfter["theme"] != "dark" {
		t.Fatalf("expected pi defaultProvider removed & theme kept: %+v", smAfter)
	}
}

func TestPlatformKeyBindingAndBillingAndTestAPI(t *testing.T) {
	resetTestState(t)

	// Mock 上游 /v1/models 与 /v1/usage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if r.URL.Path == "/v1/models" {
			switch auth {
			case "Bearer sk-valid-200":
				w.WriteHeader(200)
				w.Write([]byte(`{"data":[{"id":"claude-sonnet-4-6"},{"id":"gpt-5.4"}]}`))
			case "Bearer sk-quota-403":
				w.WriteHeader(403)
				w.Write([]byte(`{"error":"insufficient balance"}`))
			default:
				w.WriteHeader(401)
				w.Write([]byte(`{"error":"unauthorized"}`))
			}
			return
		}
		if r.URL.Path == "/v1/usage" {
			w.WriteHeader(200)
			if auth == "Bearer sk-quota-403" {
				w.Write([]byte(`{"isValid":true,"balance":0,"planName":"额度卡"}`))
			} else {
				w.Write([]byte(`{"isValid":true,"balance":12.5,"planName":"主力钱包"}`))
			}
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()

	setMu.Lock()
	cfg.Endpoint = srv.URL
	cfg.Endpoints = []string{srv.URL}
	cfg.Keys = []keyEntry{
		{ID: "k1", Key: "sk-valid-200", Label: "主力"},
		{ID: "k2", Key: "sk-quota-403", Label: "耗尽"},
	}
	cfg.CurrentID = "k1"
	setMu.Unlock()

	mux := withSecurity("127.0.0.1:18080", buildMux())
	post := func(path string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", "http://127.0.0.1:18080"+path, bytes.NewReader(raw))
		req.Host = "127.0.0.1:18080"
		req.Header.Set("Origin", "http://127.0.0.1:18080")
		req.Header.Set("X-AG-Token", sessionToken)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "http://127.0.0.1:18080"+path, nil)
		req.Host = "127.0.0.1:18080"
		req.Header.Set("X-AG-Token", sessionToken)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 绑定 k2 到 claude
	if r := post("/api/platform/bind-key", map[string]string{"platform": "claude", "keyId": "k2"}); r.Code != 200 {
		t.Fatalf("bind-key failed: %d %s", r.Code, r.Body.String())
	}
	if got := effectiveKeyForPlatform("claude"); got != "sk-quota-403" {
		t.Fatalf("expected claude bound to k2, got %q", got)
	}
	if got := effectiveKeyForPlatform("codex"); got != "sk-valid-200" {
		t.Fatalf("expected codex fallback to k1, got %q", got)
	}

	// /api/billing?platform=claude 应查 k2
	billRec := get("/api/billing?platform=claude")
	var bill billingSummary
	if err := json.Unmarshal(billRec.Body.Bytes(), &bill); err != nil || !bill.OK || bill.PlanName != "额度卡" {
		t.Fatalf("unexpected billing for claude: %s err=%v", billRec.Body.String(), err)
	}

	// /api/platform/test 测试 403 与 200
	tClaude := post("/api/platform/test", map[string]string{"platform": "claude"})
	var tr1 platformTestResult
	_ = json.Unmarshal(tClaude.Body.Bytes(), &tr1)
	if tr1.OK || tr1.StatusCode != 403 {
		t.Fatalf("expected claude test 403, got %+v", tr1)
	}

	tCodex := post("/api/platform/test", map[string]string{"platform": "codex"})
	var tr2 platformTestResult
	_ = json.Unmarshal(tCodex.Body.Bytes(), &tr2)
	if !tr2.OK || tr2.StatusCode != 200 || tr2.ModelCount != 2 {
		t.Fatalf("expected codex test 200 with 2 models, got %+v", tr2)
	}

	// 删除 k2 后 claude 应自动回落到 k1
	if r := post("/api/key/delete", map[string]string{"id": "k2"}); r.Code != 200 {
		t.Fatalf("delete key failed: %d", r.Code)
	}
	if got := effectiveKeyForPlatform("claude"); got != "sk-valid-200" {
		t.Fatalf("expected claude fallback to k1 after deleting k2, got %q", got)
	}

	// /api/platform/models 与 /api/platform/model-config
	mRec := post("/api/platform/models", map[string]string{"platform": "codex"})
	var mRes struct {
		OK     bool     `json:"ok"`
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(mRec.Body.Bytes(), &mRes); err != nil || !mRes.OK || len(mRes.Models) != 2 {
		t.Fatalf("unexpected /api/platform/models response: %s", mRec.Body.String())
	}
	if r := post("/api/platform/model-config", map[string]any{
		"platform":     "claude",
		"defaultModel": "gpt-5.4",
		"claudeSlots":  map[string]string{"opus": "gpt-5.4", "haiku": "gpt-5.4-mini"},
	}); r.Code != 200 {
		t.Fatalf("model-config failed: %d %s", r.Code, r.Body.String())
	}
	if platformDefaultModel("claude") != "gpt-5.4" || claudeSlotsSnapshot()["haiku"] != "gpt-5.4-mini" {
		t.Fatalf("expected persisted model config for claude")
	}

	// 非法平台名注入拦截
	if r := post("/api/platform/open-config", map[string]string{"platform": "../../etc"}); r.Code != 400 {
		t.Fatalf("expected 400 for invalid platform on open-config, got %d", r.Code)
	}
	if r := post("/api/platform/bind-key", map[string]string{"platform": "unknown", "keyId": "k1"}); r.Code != 400 {
		t.Fatalf("expected 400 for unknown platform, got %d", r.Code)
	}
}
