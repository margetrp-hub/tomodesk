package runtime

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

var (
	// openCherryURIFunc 唤起 cherrystudio:// 官方导入深链；单测可替换以断言完整 URI。
	openCherryURIFunc = defaultOpenCherryURI
)

func defaultOpenCherryURI(uri string) error {
	trimmed := strings.TrimSpace(uri)
	if !strings.HasPrefix(strings.ToLower(trimmed), "cherrystudio://providers/api-keys?") {
		return fmt.Errorf("不支持的 Cherry Studio 协议链接")
	}
	if strings.ContainsAny(trimmed, "\r\n\x00") {
		return fmt.Errorf("非法的协议链接字符")
	}
	return shellExecuteOpenURI(trimmed)
}

func localAppDataRoot() string {
	if v := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		if h := homeDir(); h != "" {
			return filepath.Join(h, "AppData", "Local")
		}
	}
	return ""
}

func backupOnce0600(p string) error {
	if !exists(p) || hasBackup(p) {
		return nil
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return atomicWriteFile(backupPath(p), raw, 0o600)
}

func normalizePlatformAlias(raw string) string {
	id := strings.ToLower(strings.TrimSpace(raw))
	switch id {
	case "nisoo-desktop", "aqi":
		return "nisoo"
	case "cherry-studio", "cherrystudio":
		return "cherry"
	case "chatbox-ai", "chatboxai":
		return "chatbox"
	case "claudecode", "claude-code":
		return "claude"
	case "geminicli", "gemini-cli":
		return "gemini"
	case "ag":
		return "antigravity"
	case "codex-desktop":
		return "codex"
	case "opencode-desktop":
		return "opencode"
	case "zed-editor":
		return "zed"
	case "roocode", "roo", "cline", "kilo-code":
		return "roo-code"
	case "open-claw":
		return "openclaw"
	case "factory", "factory-droid":
		return "droid"
	case "qwen-code", "qwencode":
		return "qwen"
	case "codebuddy-code", "codebuddy-cli":
		return "codebuddy"
	case "kimi-code", "kimi-cli":
		return "kimi"
	case "aider-chat":
		return "aider"
	default:
		return id
	}
}

func platformSupportsModelCatalog(id string) bool {
	switch id {
	case "opencode", "pi", "chatbox", "zed", "openclaw", "droid", "qwen", "codebuddy":
		return true
	default:
		return false
	}
}

func shouldFetchGatewayModelsNow(id, ep string) bool {
	if !platformSupportsModelCatalog(id) {
		return false
	}
	if isRunningUnderGoTest() {
		low := strings.ToLower(strings.TrimSpace(ep))
		return strings.HasPrefix(low, "http://127.0.0.1:") || strings.HasPrefix(low, "http://localhost:")
	}
	return true
}

// managedCLIBinDirs 返回助手托管便携 Node / npm-global 及常见用户级全局可执行目录，
// 确保免管理员便携安装完成后无需重启系统即可探测并拉起 CLI。
func managedCLIBinDirs() []string {
	var dirs []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" {
			dirs = append(dirs, p)
		}
	}
	if local := localAppDataRoot(); local != "" {
		add(filepath.Join(local, "OHLAO", "runtime", "npm-global"))
		add(filepath.Join(local, "OHLAO", "runtime", "npm-global", "bin"))
		add(filepath.Join(local, "OHLAO", "runtime", "node"))
		add(filepath.Join(local, "OHLAO", "npm-global"))
	}
	if ad := strings.TrimSpace(appData()); ad != "" {
		add(filepath.Join(ad, "npm"))
		add(filepath.Join(ad, appName, "npm-global"))
		add(filepath.Join(ad, appName, "node"))
	}
	if h := homeDir(); h != "" {
		add(filepath.Join(h, ".local", "share", "ohlao", "runtime", "npm-global", "bin"))
		add(filepath.Join(h, ".local", "share", "ohlao", "runtime", "npm-global"))
		add(filepath.Join(h, ".local", "share", "ohlao", "runtime", "node", "bin"))
		add(filepath.Join(h, ".npm-global", "bin"))
		add(filepath.Join(h, ".local", "bin"))
	}
	return dirs
}

func findManagedOrPathCLI(baseName string, winExts ...string) string {
	if len(winExts) == 0 {
		winExts = []string{".cmd", ".exe", ".bat"}
	}
	var names []string
	if runtime.GOOS == "windows" {
		for _, ext := range winExts {
			names = append(names, baseName+ext)
		}
		names = append(names, baseName)
	} else {
		names = []string{baseName}
	}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil && strings.TrimSpace(p) != "" {
			return p
		}
	}
	for _, dir := range managedCLIBinDirs() {
		for _, n := range names {
			cand := filepath.Join(dir, n)
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				return cand
			}
		}
	}
	return ""
}

func firstExistingFile(candidates ...string) string {
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

// ---------- 1. Nisoo · 阿栖 真实配置目录与供应商接入 ----------

// nisooDataDir 严格对齐 nisoo/desktop/kernel.go 的 resolveDesktopDataDir 解析顺序。
func nisooDataDir() string {
	if env := strings.TrimSpace(os.Getenv("NISOO_DATA_DIR")); env != "" {
		return env
	}
	if env := strings.TrimSpace(os.Getenv("ERDAI_DATA_DIR")); env != "" {
		return env
	}
	preferNisooOrLegacy := func(nisooDir, legacyDir string) string {
		if exists(nisooDir) {
			return nisooDir
		}
		if exists(legacyDir) {
			return legacyDir
		}
		return nisooDir
	}
	switch runtime.GOOS {
	case "windows":
		if local := localAppDataRoot(); local != "" {
			return preferNisooOrLegacy(filepath.Join(local, "Nisoo"), filepath.Join(local, "ErDai"))
		}
	case "darwin":
		if h := homeDir(); h != "" {
			sup := filepath.Join(h, "Library", "Application Support")
			return preferNisooOrLegacy(filepath.Join(sup, "Nisoo"), filepath.Join(sup, "ErDai"))
		}
	default:
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			return preferNisooOrLegacy(filepath.Join(xdg, "nisoo"), filepath.Join(xdg, "erdai"))
		}
		if h := homeDir(); h != "" {
			share := filepath.Join(h, ".local", "share")
			return preferNisooOrLegacy(filepath.Join(share, "nisoo"), filepath.Join(share, "erdai"))
		}
	}
	return filepath.Join(appData(), "Nisoo")
}

func nisooManagedCredentialsPath() string {
	return filepath.Join(nisooDataDir(), "managed-credentials.env")
}

func nisooProviderConfigPath() string {
	return filepath.Join(nisooDataDir(), "ohlao-provider.json")
}

func detectNisooExecutable() string {
	for _, envKey := range []string{"AG_NISOO_BIN", "NISOO_BIN"} {
		if custom := strings.TrimSpace(os.Getenv(envKey)); custom != "" {
			if st, err := os.Stat(custom); err == nil && !st.IsDir() {
				return custom
			}
		}
	}
	var cands []string
	if local := localAppDataRoot(); local != "" {
		cands = append(cands,
			filepath.Join(local, "OHLAO", "apps", "nisoo", "Nisoo.exe"),
			filepath.Join(local, "OHLAO", "apps", "nisoo", "nisoo-desktop.exe"),
			filepath.Join(local, "Programs", "Nisoo", "Nisoo.exe"),
			filepath.Join(local, "Programs", "Nisoo", "nisoo-desktop.exe"),
			filepath.Join(local, "Programs", "Nisoo Preview", "nisoo-desktop.exe"),
			filepath.Join(local, "Nisoo", "Nisoo.exe"),
			filepath.Join(local, "Nisoo", "nisoo-desktop.exe"),
		)
	}
	if pf := strings.TrimSpace(os.Getenv("ProgramFiles")); pf != "" {
		cands = append(cands,
			filepath.Join(pf, "Nisoo", "Nisoo.exe"),
			filepath.Join(pf, "Nisoo", "nisoo-desktop.exe"),
		)
	}
	if h := homeDir(); h != "" {
		cands = append(cands,
			"/Applications/Nisoo.app/Contents/MacOS/nisoo-desktop",
			"/Applications/Nisoo.app/Contents/MacOS/Nisoo",
			filepath.Join(h, "Applications", "Nisoo.app", "Contents", "MacOS", "nisoo-desktop"),
			filepath.Join(h, ".local", "share", "ohlao", "apps", "nisoo", "nisoo-desktop"),
			filepath.Join(h, ".local", "share", "ohlao", "apps", "nisoo", "nisoo"),
		)
	}
	if hit := firstExistingFile(cands...); hit != "" {
		return hit
	}
	for _, n := range []string{"nisoo-desktop.exe", "Nisoo.exe", "nisoo-desktop", "nisoo"} {
		if p, err := exec.LookPath(n); err == nil && strings.TrimSpace(p) != "" {
			return p
		}
	}
	return ""
}

func detectNisooInstalled() bool {
	if detectNisooExecutable() != "" {
		return true
	}
	if exists("/Applications/Nisoo.app") {
		return true
	}
	dir := nisooDataDir()
	return exists(filepath.Join(dir, "erdai-agent-core.sqlite3")) ||
		exists(filepath.Join(dir, "desktop-mode.json")) ||
		exists(filepath.Join(dir, "managed-credentials.env")) ||
		exists(filepath.Join(dir, "ohlao-provider.json"))
}

// formatNisooManagedEnvValue 对齐 nisoo/go/credential_config.go 的 formatManagedEnvValue 编码规则。
func formatNisooManagedEnvValue(value string) string {
	if value == "" {
		return ""
	}
	safe := true
	for _, ch := range value {
		if (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') && (ch < '0' || ch > '9') && !strings.ContainsRune("._/:@+,-", ch) {
			safe = false
			break
		}
	}
	if safe {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "\\'") + "'"
}

func parseNisooManagedEnv(raw string) map[string]string {
	out := map[string]string{}
	raw = strings.TrimPrefix(raw, "\xEF\xBB\xBF")
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		trim := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		idx := strings.IndexByte(trim, '=')
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(trim[:idx])
		v := strings.TrimSpace(trim[idx+1:])
		if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
			v = strings.ReplaceAll(v[1:len(v)-1], "\\'", "'")
		} else if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
			v = strings.ReplaceAll(v[1:len(v)-1], `\"`, `"`)
		}
		out[k] = v
	}
	return out
}

func upsertNisooManagedEnvFile(path string, updates map[string]string, removeKeys []string) error {
	var lines []string
	newline := "\n"
	if raw, err := os.ReadFile(path); err == nil {
		s := strings.TrimPrefix(string(raw), "\xEF\xBB\xBF")
		if strings.Contains(s, "\r\n") {
			newline = "\r\n"
		}
		s = strings.ReplaceAll(s, "\r\n", "\n")
		lines = strings.Split(s, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}
	rmSet := map[string]bool{}
	for _, k := range removeKeys {
		rmSet[k] = true
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(lines)+len(updates))
	for _, line := range lines {
		trim := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		if trim == "" || strings.HasPrefix(trim, "#") {
			out = append(out, line)
			continue
		}
		idx := strings.IndexByte(trim, '=')
		if idx <= 0 {
			out = append(out, line)
			continue
		}
		k := strings.TrimSpace(trim[:idx])
		if rmSet[k] {
			continue
		}
		if nv, ok := updates[k]; ok {
			out = append(out, k+"="+formatNisooManagedEnvValue(nv))
			seen[k] = true
			continue
		}
		out = append(out, line)
	}
	keys := make([]string, 0, len(updates))
	for k := range updates {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+formatNisooManagedEnvValue(updates[k]))
	}
	body := strings.Join(out, newline)
	if body != "" {
		body += newline
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicWriteFile(path, []byte(body), 0o600)
}

// trySyncRunningNisooQuickSetup 当检测到本机 Nisoo 实例正在运行时，最佳努力通过其本地 /api/v1/quick-setup 热更新模型通道。
func trySyncRunningNisooQuickSetup(dataDir, apiBase, apiKey, model string) {
	if !exists(filepath.Join(dataDir, "erdai-desktop.lock")) {
		return
	}
	secretsRaw, err := os.ReadFile(filepath.Join(dataDir, "lite-secrets.env"))
	if err != nil {
		return
	}
	envMap := parseNisooManagedEnv(string(secretsRaw))
	adminTok := firstNonEmpty(envMap["NISOO_ADMIN_TOKEN"], envMap["ERDAI_ADMIN_TOKEN"])
	if len(adminTok) < 32 {
		return
	}
	body, err := json.Marshal(map[string]string{
		"providerPreset": "custom",
		"apiBase":        apiBase,
		"apiKey":         apiKey,
		"model":          model,
	})
	if err != nil {
		return
	}
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:6282/api/v1/quick-setup", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Erdai-Admin-Token", adminTok)
	resp, err := (&http.Client{Timeout: 500 * time.Millisecond}).Do(req)
	if err == nil && resp != nil {
		resp.Body.Close()
	}
}

func applyNisooPlatform(ep, apiKey, defaultModel string) error {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}
	apiBase := ep + "/v1"
	model := strings.TrimSpace(defaultModel)
	if model == "" {
		model = "claude-sonnet-4-6"
	}

	dataDir := nisooDataDir()
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	credPath := nisooManagedCredentialsPath()
	provPath := nisooProviderConfigPath()

	if err := backupOnce0600(credPath); err != nil {
		return err
	}
	if err := backupOnce0600(provPath); err != nil {
		return err
	}

	// 写入 Nisoo 原生托管凭据文件（由 nisoo/go/main.go:loadManagedCredentialsFile 启动自动加载）
	if err := upsertNisooManagedEnvFile(credPath, map[string]string{
		"ERDAI_MODEL_API_KEY": apiKey,
		"ERDAI_QUICK_API_KEY": apiKey,
		"OPENAI_API_KEY":      apiKey,
		"OPENAI_BASE_URL":     apiBase,
	}, nil); err != nil {
		return err
	}

	// 写入对齐 nisoo/go/lite_bootstrap.go quickSetupPayload + provider_connections 的无密钥元数据
	provMeta := map[string]any{
		"providerPreset": "custom",
		"provider":       "quick-custom",
		"protocol":       "openai_chat_completion",
		"apiBase":        apiBase,
		"credentialRef":  "ERDAI_MODEL_API_KEY",
		"connectionId":   "quick-custom",
		"endpointId":     "quick-custom-chat",
		"model":          model,
		"managedBy":      "ohlao-assistant",
		"updatedAt":      time.Now().UTC().Format(time.RFC3339),
	}
	if err := writeJSONMap(provPath, provMeta); err != nil {
		return err
	}

	trySyncRunningNisooQuickSetup(dataDir, apiBase, apiKey, model)
	return nil
}

func detectNisooConfigured() (configured bool, hasBak bool, detail string) {
	credPath := nisooManagedCredentialsPath()
	provPath := nisooProviderConfigPath()
	hasBak = hasBackup(credPath) || hasBackup(provPath)

	m, err := readJSONMap(provPath)
	if err != nil {
		return false, hasBak, "未接入 OHLAO"
	}
	apiBase, _ := m["apiBase"].(string)
	if strings.TrimSpace(apiBase) == "" || !isOHLAOURL(apiBase) {
		return false, hasBak, "未接入 OHLAO"
	}
	envMap := parseNisooManagedEnv(readFileString(credPath))
	if strings.TrimSpace(envMap["ERDAI_MODEL_API_KEY"]) == "" {
		return false, hasBak, "未写入有效密钥"
	}
	return true, hasBak, "已写入 " + cleanHostForDetail(apiBase)
}

func restoreNisooPlatform() error {
	credPath := nisooManagedCredentialsPath()
	provPath := nisooProviderConfigPath()

	if hasBackup(credPath) {
		raw, err := os.ReadFile(backupPath(credPath))
		if err != nil {
			return err
		}
		if err := atomicWriteFile(credPath, raw, 0o600); err != nil {
			return err
		}
	} else if exists(credPath) {
		if err := upsertNisooManagedEnvFile(credPath, nil, []string{
			"ERDAI_MODEL_API_KEY",
			"ERDAI_QUICK_API_KEY",
			"OPENAI_API_KEY",
			"OPENAI_BASE_URL",
		}); err != nil {
			return err
		}
	}

	if hasBackup(provPath) {
		raw, err := os.ReadFile(backupPath(provPath))
		if err != nil {
			return err
		}
		if err := atomicWriteFile(provPath, raw, 0o600); err != nil {
			return err
		}
	} else if exists(provPath) {
		if err := os.Remove(provPath); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// PlatformExtraLaunchEnv 返回拉起指定客户端时可注入的附加环境变量（供一键启动使用）。
func PlatformExtraLaunchEnv(platformID string) []string {
	switch normalizePlatformAlias(platformID) {
	case "zed":
		return zedExtraLaunchEnv()
	case "nisoo":
	default:
		return nil
	}
	m, err := readJSONMap(nisooProviderConfigPath())
	if err != nil {
		return nil
	}
	apiBase, _ := m["apiBase"].(string)
	model, _ := m["model"].(string)
	if strings.TrimSpace(apiBase) == "" {
		return nil
	}
	if strings.TrimSpace(model) == "" {
		model = "claude-sonnet-4-6"
	}
	return []string{
		"ERDAI_QUICK_PROVIDER=custom",
		"ERDAI_QUICK_API_BASE=" + strings.TrimSpace(apiBase),
		"ERDAI_QUICK_MODEL=" + strings.TrimSpace(model),
	}
}

// ---------- 2. Cherry Studio 官方深链导入与 0600 状态标记 ----------

func cherryUserDataDir() string {
	switch runtime.GOOS {
	case "darwin":
		if h := homeDir(); h != "" {
			return filepath.Join(h, "Library", "Application Support", "CherryStudio")
		}
	default:
		if ad := strings.TrimSpace(appData()); ad != "" {
			return filepath.Join(ad, "CherryStudio")
		}
	}
	return filepath.Join(homeDir(), ".config", "CherryStudio")
}

func cherryMarkerPath() string {
	return filepath.Join(appData(), appName, "markers", "cherry-studio.json")
}

func detectCherryExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_CHERRY_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	var cands []string
	if local := localAppDataRoot(); local != "" {
		cands = append(cands,
			filepath.Join(local, "Programs", "cherry-studio", "Cherry Studio.exe"),
			filepath.Join(local, "Programs", "Cherry Studio", "Cherry Studio.exe"),
			filepath.Join(local, "cherry-studio", "Cherry Studio.exe"),
		)
	}
	for _, envName := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if pf := strings.TrimSpace(os.Getenv(envName)); pf != "" {
			cands = append(cands,
				filepath.Join(pf, "Cherry Studio", "Cherry Studio.exe"),
				filepath.Join(pf, "cherry-studio", "Cherry Studio.exe"),
			)
		}
	}
	if h := homeDir(); h != "" {
		cands = append(cands,
			"/Applications/Cherry Studio.app/Contents/MacOS/Cherry Studio",
			filepath.Join(h, "Applications", "Cherry Studio.app", "Contents", "MacOS", "Cherry Studio"),
			"/opt/Cherry Studio/cherry-studio",
			"/usr/bin/cherry-studio",
		)
	}
	if hit := firstExistingFile(cands...); hit != "" {
		return hit
	}
	for _, n := range []string{"Cherry Studio.exe", "cherry-studio"} {
		if p, err := exec.LookPath(n); err == nil && strings.TrimSpace(p) != "" {
			return p
		}
	}
	return ""
}

func detectCherryInstalled() bool {
	if detectCherryExecutable() != "" {
		return true
	}
	if exists("/Applications/Cherry Studio.app") || exists(cherryUserDataDir()) {
		return true
	}
	if ad := strings.TrimSpace(appData()); ad != "" {
		if exists(filepath.Join(ad, "Microsoft", "Windows", "Start Menu", "Programs", "Cherry Studio.lnk")) {
			return true
		}
	}
	return false
}

// buildCherryStudioImportURI 生成 Cherry Studio 官方标准 v=1 供应商一键导入深链。
func buildCherryStudioImportURI(ep, apiKey string) (string, error) {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return "", fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return "", fmt.Errorf("KEY 为空")
	}
	payload := struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Type    string `json:"type"`
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
	}{
		ID:      "ohlao",
		Name:    "OHLAO",
		Type:    "openai",
		BaseURL: ep + "/v1",
		APIKey:  apiKey,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	b64 := base64.StdEncoding.EncodeToString(raw)
	q := neturl.Values{}
	q.Set("v", "1")
	q.Set("data", b64)
	return "cherrystudio://providers/api-keys?" + q.Encode(), nil
}

// applyCherryStudioPlatform 唤起 Cherry Studio 官方深链导入（绝不强写锁定的 LevelDB），并落盘 0600 脱敏标记。
func applyCherryStudioPlatform(ep, apiKey string) error {
	if !detectCherryInstalled() {
		return fmt.Errorf("未检测到已安装的 Cherry Studio，请先完成软件安装后再导入配置")
	}
	uri, err := buildCherryStudioImportURI(ep, apiKey)
	if err != nil {
		return err
	}
	if err := openCherryURIFunc(uri); err != nil {
		return fmt.Errorf("唤起 Cherry Studio 导入链接失败: %w", err)
	}
	baseURL := normalizeGatewayURL(ep) + "/v1"
	marker := map[string]any{
		"configured":   true,
		"providerId":   "ohlao",
		"providerName": "OHLAO",
		"type":         "openai",
		"baseUrl":      baseURL,
		"keyMask":      maskKey(apiKey),
		"updatedAt":    time.Now().Unix(),
	}
	if err := os.MkdirAll(filepath.Dir(cherryMarkerPath()), 0o700); err != nil {
		return err
	}
	return writeJSONMap(cherryMarkerPath(), marker)
}

func detectCherryConfigured() (configured bool, hasBak bool, detail string) {
	p := cherryMarkerPath()
	m, err := readJSONMap(p)
	if err != nil {
		return false, false, "通过 cherrystudio:// 一键导入"
	}
	conf, _ := m["configured"].(bool)
	baseURL, _ := m["baseUrl"].(string)
	if conf && strings.TrimSpace(baseURL) != "" {
		return true, true, "已导入 " + cleanHostForDetail(baseURL)
	}
	return false, false, "通过 cherrystudio:// 一键导入"
}

func restoreCherryStudioPlatform() error {
	p := cherryMarkerPath()
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ---------- 3. Chatbox 无损 JSON 合并与备份还原 ----------

func chatboxConfigPath() string {
	if custom := strings.TrimSpace(os.Getenv("AG_CHATBOX_CONFIG")); custom != "" {
		return custom
	}
	return filepath.Join(appData(), "xyz.chatboxapp.app", "config.json")
}

func detectChatboxExecutable() string {
	if custom := strings.TrimSpace(os.Getenv("AG_CHATBOX_BIN")); custom != "" {
		if st, err := os.Stat(custom); err == nil && !st.IsDir() {
			return custom
		}
	}
	var cands []string
	if local := localAppDataRoot(); local != "" {
		cands = append(cands,
			filepath.Join(local, "Programs", "Chatbox", "Chatbox.exe"),
			filepath.Join(local, "Programs", "chatbox", "Chatbox.exe"),
			filepath.Join(local, "chatbox", "Chatbox.exe"),
			filepath.Join(local, "Chatbox", "Chatbox.exe"),
		)
	}
	for _, envName := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if pf := strings.TrimSpace(os.Getenv(envName)); pf != "" {
			cands = append(cands,
				filepath.Join(pf, "Chatbox", "Chatbox.exe"),
				filepath.Join(pf, "chatbox", "Chatbox.exe"),
			)
		}
	}
	if h := homeDir(); h != "" {
		cands = append(cands,
			"/Applications/Chatbox.app/Contents/MacOS/Chatbox",
			filepath.Join(h, "Applications", "Chatbox.app", "Contents", "MacOS", "Chatbox"),
			"/opt/Chatbox/chatbox",
			"/usr/bin/chatbox",
		)
	}
	if hit := firstExistingFile(cands...); hit != "" {
		return hit
	}
	for _, n := range []string{"Chatbox.exe", "chatbox"} {
		if p, err := exec.LookPath(n); err == nil && strings.TrimSpace(p) != "" {
			return p
		}
	}
	return ""
}

func detectChatboxInstalled() bool {
	if detectChatboxExecutable() != "" {
		return true
	}
	if exists("/Applications/Chatbox.app") || exists(filepath.Dir(chatboxConfigPath())) {
		return true
	}
	if ad := strings.TrimSpace(appData()); ad != "" {
		if exists(filepath.Join(ad, "Microsoft", "Windows", "Start Menu", "Programs", "Chatbox.lnk")) {
			return true
		}
	}
	return false
}

const chatboxOhlaoProviderID = "custom-provider-ohlao"

func isChatboxOhlaoID(id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	return id == chatboxOhlaoProviderID || id == "ohlao"
}

func applyChatboxPlatform(ep, apiKey, defaultModel string, models []string) error {
	ep = normalizeGatewayURL(ep)
	apiKey = strings.TrimSpace(apiKey)
	if ep == "" {
		return fmt.Errorf("endpoint 为空")
	}
	if apiKey == "" {
		return fmt.Errorf("KEY 为空")
	}
	apiHost := ep + "/v1"
	defModel := strings.TrimSpace(defaultModel)
	if len(models) == 0 && defModel != "" {
		models = []string{defModel}
	}
	if defModel == "" && len(models) > 0 {
		defModel = models[0]
	}

	p := chatboxConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := backupOnce0600(p); err != nil {
		return err
	}
	m, err := readJSONMap(p)
	if err != nil {
		return err
	}

	settingsMap := ensureSubMap(m, "settings")

	// 1. 兼容经典 settings.customProviders 数组结构（保留用户其他自定义供应商）
	var nextCustom []any
	if existingArr, ok := settingsMap["customProviders"].([]any); ok {
		for _, item := range existingArr {
			if pm, ok2 := item.(map[string]any); ok2 {
				if idStr, _ := pm["id"].(string); isChatboxOhlaoID(idStr) {
					continue
				}
			}
			nextCustom = append(nextCustom, item)
		}
	}
	nextCustom = append(nextCustom, map[string]any{
		"id":       chatboxOhlaoProviderID,
		"name":     "OHLAO",
		"api":      "openai",
		"apiHost":  apiHost,
		"apiPath":  "/chat/completions",
		"apiKey":   apiKey,
		"model":    defModel,
		"models":   models,
		"useProxy": false,
	})
	settingsMap["customProviders"] = nextCustom

	// 2. 兼容新版 Chatbox settings.providers 字典结构
	provModels := make([]map[string]any, 0, len(models))
	for _, mid := range models {
		provModels = append(provModels, map[string]any{"modelId": mid})
	}
	provsMap := ensureSubMap(settingsMap, "providers")
	provsMap[chatboxOhlaoProviderID] = map[string]any{
		"id":      chatboxOhlaoProviderID,
		"name":    "OHLAO",
		"type":    "openai",
		"apiHost": apiHost,
		"apiKey":  apiKey,
		"models":  provModels,
	}

	settingsMap["aiProvider"] = chatboxOhlaoProviderID
	settingsMap["selectedCustomProviderId"] = chatboxOhlaoProviderID

	return writeJSONMap(p, m)
}

func detectChatboxConfigured() (configured bool, hasBak bool, detail string) {
	p := chatboxConfigPath()
	hasBak = hasBackup(p)
	m, err := readJSONMap(p)
	if err != nil {
		return false, hasBak, "未接入 OHLAO"
	}
	settingsMap, ok := m["settings"].(map[string]any)
	if !ok {
		return false, hasBak, "未接入 OHLAO"
	}
	if arr, ok := settingsMap["customProviders"].([]any); ok {
		for _, item := range arr {
			pm, ok2 := item.(map[string]any)
			if !ok2 {
				continue
			}
			idStr, _ := pm["id"].(string)
			host, _ := pm["apiHost"].(string)
			key, _ := pm["apiKey"].(string)
			if isChatboxOhlaoID(idStr) && strings.TrimSpace(host) != "" && strings.TrimSpace(key) != "" && isOHLAOURL(host) {
				return true, hasBak, "已写入 " + cleanHostForDetail(host)
			}
		}
	}
	if provsMap, ok := settingsMap["providers"].(map[string]any); ok {
		for k, v := range provsMap {
			if !isChatboxOhlaoID(k) {
				continue
			}
			if pm, ok2 := v.(map[string]any); ok2 {
				host, _ := pm["apiHost"].(string)
				key, _ := pm["apiKey"].(string)
				if strings.TrimSpace(host) != "" && strings.TrimSpace(key) != "" && isOHLAOURL(host) {
					return true, hasBak, "已写入 " + cleanHostForDetail(host)
				}
			}
		}
	}
	return false, hasBak, "未接入 OHLAO"
}

func restoreChatboxPlatform() error {
	p := chatboxConfigPath()
	if !exists(p) {
		return nil
	}
	m, err := readJSONMap(p)
	if err != nil {
		return err
	}
	settingsMap, ok := m["settings"].(map[string]any)
	if !ok {
		return nil
	}

	var bakSettings map[string]any
	if bakMap, berr := readJSONMap(backupPath(p)); berr == nil {
		bakSettings, _ = bakMap["settings"].(map[string]any)
	}

	if arr, ok := settingsMap["customProviders"].([]any); ok {
		nextArr := make([]any, 0, len(arr))
		for _, item := range arr {
			if pm, ok2 := item.(map[string]any); ok2 {
				if idStr, _ := pm["id"].(string); isChatboxOhlaoID(idStr) {
					continue
				}
			}
			nextArr = append(nextArr, item)
		}
		if len(nextArr) == 0 {
			if bakSettings != nil {
				if _, had := bakSettings["customProviders"]; had {
					settingsMap["customProviders"] = nextArr
				} else {
					delete(settingsMap, "customProviders")
				}
			} else {
				delete(settingsMap, "customProviders")
			}
		} else {
			settingsMap["customProviders"] = nextArr
		}
	}

	if provsMap, ok := settingsMap["providers"].(map[string]any); ok {
		delete(provsMap, chatboxOhlaoProviderID)
		delete(provsMap, "ohlao")
		if len(provsMap) == 0 {
			if bakSettings == nil || bakSettings["providers"] == nil {
				delete(settingsMap, "providers")
			}
		}
	}

	if curProv, _ := settingsMap["aiProvider"].(string); isChatboxOhlaoID(curProv) {
		delete(settingsMap, "aiProvider")
		if bakSettings != nil {
			if bp, ok := bakSettings["aiProvider"].(string); ok && bp != "" && !isChatboxOhlaoID(bp) {
				settingsMap["aiProvider"] = bp
			}
		}
	}
	if curSel, _ := settingsMap["selectedCustomProviderId"].(string); isChatboxOhlaoID(curSel) {
		delete(settingsMap, "selectedCustomProviderId")
		if bakSettings != nil {
			if bs, ok := bakSettings["selectedCustomProviderId"].(string); ok && bs != "" && !isChatboxOhlaoID(bs) {
				settingsMap["selectedCustomProviderId"] = bs
			}
		}
	}

	return writeJSONMap(p, m)
}

// ---------- 4. 供装机中枢与一键启动复用的导出接口 ----------

// DetectPlatformExecutable 探测指定平台的本机可执行程序绝对路径（兼容桌面程序与便携托管 npm-global CLI）。
func DetectPlatformExecutable(platformID string) string {
	id := normalizePlatformAlias(platformID)
	switch id {
	case "nisoo":
		return detectNisooExecutable()
	case "cherry":
		return detectCherryExecutable()
	case "chatbox":
		return detectChatboxExecutable()
	case "antigravity":
		dir := resolveDir()
		if dir == "" {
			return ""
		}
		switch runtime.GOOS {
		case "windows":
			return firstExistingFile(
				filepath.Join(dir, "Antigravity.exe"),
				filepath.Join(dir, "bin", "antigravity.cmd"),
			)
		case "darwin":
			return firstExistingFile(
				filepath.Join(dir, "Contents", "MacOS", "Antigravity"),
				filepath.Join(dir, "Contents", "MacOS", "Electron"),
			)
		default:
			return firstExistingFile(
				filepath.Join(dir, "antigravity"),
				filepath.Join(dir, "bin", "antigravity"),
			)
		}
	case "opencode":
		var cands []string
		if local := localAppDataRoot(); local != "" {
			cands = append(cands,
				filepath.Join(local, "Programs", "OpenCode", "OpenCode.exe"),
				filepath.Join(local, "ai.opencode.desktop", "OpenCode.exe"),
			)
		}
		cands = append(cands, "/Applications/OpenCode.app/Contents/MacOS/OpenCode")
		if hit := firstExistingFile(cands...); hit != "" {
			return hit
		}
		return findManagedOrPathCLI("opencode", ".cmd", ".exe")
	case "claude":
		return findManagedOrPathCLI("claude", ".cmd", ".exe")
	case "codex":
		var cands []string
		if local := localAppDataRoot(); local != "" {
			cands = append(cands,
				filepath.Join(local, "Programs", "Codex", "Codex.exe"),
			)
		}
		if pf := strings.TrimSpace(os.Getenv("ProgramFiles")); pf != "" {
			cands = append(cands, filepath.Join(pf, "Codex", "Codex.exe"))
		}
		cands = append(cands, "/Applications/Codex.app/Contents/MacOS/Codex")
		if hit := firstExistingFile(cands...); hit != "" {
			return hit
		}
		return findManagedOrPathCLI("codex", ".cmd", ".exe")
	case "gemini":
		return findManagedOrPathCLI("gemini", ".cmd", ".exe")
	case "magpie":
		if cli := findMagpieCLI(); cli != "" {
			return cli
		}
		var cands []string
		if local := localAppDataRoot(); local != "" {
			cands = append(cands,
				filepath.Join(local, "Programs", "Magpie", "Magpie.exe"),
				filepath.Join(local, "magpie", "Magpie.exe"),
			)
		}
		cands = append(cands, "/Applications/Magpie.app/Contents/MacOS/Magpie")
		return firstExistingFile(cands...)
	case "pi":
		return findManagedOrPathCLI("pi", ".cmd", ".exe")
	case "zed":
		return detectZedExecutable()
	case "roo-code":
		return detectRooCodeExecutable()
	case "openclaw":
		return detectOpenClawExecutable()
	case "droid":
		return detectDroidExecutable()
	case "qwen":
		return detectQwenExecutable()
	case "codebuddy":
		return detectCodeBuddyExecutable()
	case "kimi":
		return detectKimiExecutable()
	case "aider":
		return detectAiderExecutable()
	default:
		return ""
	}
}

// ConfigureSinglePlatformDefault 使用当前生效的 OHLAO 节点与绑定（或默认）Key 一键完成单个平台的通道配置。
func ConfigureSinglePlatformDefault(platformID string) error {
	id := normalizePlatformAlias(platformID)
	meta, ok := findPlatformMeta(id)
	if !ok {
		return fmt.Errorf("未知平台: %s", platformID)
	}
	entry, hasKey := resolvePlatformKeyEntry(meta.ID)
	if !hasKey || strings.TrimSpace(entry.Key) == "" {
		return fmt.Errorf("%s: 请先登录 OHLAO 账号或添加 API Key 后再自动写入配置", meta.Name)
	}
	ep := normalizeGatewayURL(activeEndpoint())
	if ep == "" {
		ep = defaultEndpoint
	}
	setPlatformMode(meta.ID, "gateway")

	if meta.ID == "antigravity" {
		dir := resolveDir()
		if dir == "" {
			return fmt.Errorf("未检测到 Antigravity 安装目录")
		}
		if _, err := applyShim(dir); err != nil {
			return fmt.Errorf("Antigravity 垫片写入失败: %w", err)
		}
		if _, err := writeGatewayConfig(dir, ep, entry.Key); err != nil {
			return fmt.Errorf("Antigravity 通道写入失败: %w", err)
		}
		_ = protectAutoUpdate(dir)
		return nil
	}

	if meta.ID == "magpie" {
		mode := "deeplink"
		if findMagpieCLI() != "" {
			mode = "cli"
		}
		return applyMagpiePlatform(ep, activeRegister(), entry.Key, mode, true)
	}

	var models []string
	if shouldFetchGatewayModelsNow(meta.ID, ep) {
		models = fetchGatewayModels(ep, entry.Key)
	}
	return applyNonAGPlatform(meta.ID, ep, entry.Key, entry.Label, platformProto(meta.ID), models)
}
