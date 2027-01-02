package installer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/core/textutil"
	"github.com/ohlao/tomodesk/internal/features/platforms"
	"github.com/ohlao/tomodesk/internal/platform/sysutil"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ---------- 子系统 3：一键启动（原生独立控制台窗口，零壳层拼接防命令注入）与连接测试 ----------

func resolveOrInitBeginnerWorkspace(rawWorkDir string, autoCreateDefault bool) (string, error) {
	trimmed := strings.TrimSpace(rawWorkDir)
	if trimmed != "" {
		clean, err := validateCustomWorkspaceDirInput(trimmed)
		if err != nil {
			return "", err
		}
		st, err := os.Stat(clean)
		if err != nil || !st.IsDir() {
			return "", fmt.Errorf("指定的工作目录不存在或不是有效文件夹")
		}
		return clean, nil
	}
	if !autoCreateDefault {
		return "", nil
	}
	wsDir, _ := ResolveUnifiedWorkspaceDir()
	if err := initUnifiedWorkspaceStructure(wsDir); err != nil {
		return "", fmt.Errorf("初始化统一工作目录失败: %w", err)
	}
	return filepath.Join(wsDir, "projects"), nil
}

// apiBootstrapLaunch POST /api/bootstrap/launch
func HandleBootstrapLaunch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		AppID   string `json:"appId"`
		WorkDir string `json:"workDir"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	item, ok := LookupBootstrapCatalogItem(req.AppID)
	if !ok || item.Group == "mobile" {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "不在可启动白名单内的客户端标识"})
		return
	}

	workDir, err := resolveOrInitBeginnerWorkspace(req.WorkDir, item.Group == "cli")
	if err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	exePath := DetectBootstrapAppExecutable(item.AppID)
	if exePath == "" {
		writeBootstrapJSON(w, http.StatusNotFound, map[string]any{
			"ok":    false,
			"appId": item.AppID,
			"error": fmt.Sprintf("尚未在电脑上检测到 %s，请先完成安装", item.Name),
		})
		return
	}

	launchMode, err := launchWhitelistedApp(item, exePath, workDir)
	if err != nil {
		writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{
			"ok":    false,
			"appId": item.AppID,
			"error": ScrubBootstrapSecret("启动失败: "+err.Error(), ""),
		})
		return
	}

	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"appId":   item.AppID,
		"appName": item.Name,
		"mode":    launchMode,
		"exePath": exePath,
		"workDir": workDir,
		"message": fmt.Sprintf("已启动 %s", item.Name),
	})
}

// resolveWindowsCLILaunchTarget 解析 npm 生成的 .cmd 包装脚本指向的 node.exe + 入口 JS，直接以原生可执行进程启动
func ResolveWindowsCLILaunchTarget(exePath string) (bin string, args []string) {
	low := strings.ToLower(strings.TrimSpace(exePath))
	if !strings.HasSuffix(low, ".cmd") && !strings.HasSuffix(low, ".bat") {
		return exePath, nil
	}
	raw, err := os.ReadFile(exePath)
	if err != nil || len(raw) > 32*1024 {
		return exePath, nil
	}
	m := npmCmdNodeEntryRe.FindStringSubmatch(string(raw))
	if len(m) < 2 {
		return exePath, nil
	}
	baseDir := filepath.Clean(filepath.Dir(exePath))
	relScript := filepath.FromSlash(strings.ReplaceAll(m[1], `\`, "/"))
	entryPath := filepath.Clean(filepath.Join(baseDir, relScript))
	if !strings.HasPrefix(entryPath, baseDir+string(os.PathSeparator)) || !fsutil.Exists(entryPath) {
		return exePath, nil
	}
	if nodeExe, _, _, ok := resolveUsableNodeBinary(); ok && nodeExe != "" {
		return nodeExe, []string{entryPath}
	}
	return exePath, nil
}

func isDedicatedDesktopGUIExecutable(appID, exePath string) bool {
	trimmed := strings.TrimSpace(exePath)
	if trimmed == "" {
		return false
	}
	low := strings.ToLower(trimmed)
	if strings.HasSuffix(low, ".app") || strings.Contains(low, ".app/") || strings.Contains(low, `.app\`) {
		return true
	}
	names := relaunchGUIProcessNames[strings.ToLower(strings.TrimSpace(appID))]
	if len(names) == 0 {
		return false
	}
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(trimmed)), ".exe")
	for _, n := range names {
		if strings.EqualFold(base, strings.TrimSpace(n)) {
			return true
		}
	}
	return false
}

func launchWhitelistedApp(item BootstrapAppCatalogItem, exePath, workDir string) (string, error) {
	if BootstrapLaunchRunnerOverride != nil {
		return BootstrapLaunchRunnerOverride(item, exePath, workDir)
	}
	isDesktopGUI := item.Group != "cli" ||
		strings.HasSuffix(strings.ToLower(exePath), ".app") ||
		strings.HasPrefix(exePath, "aumid:") ||
		isDedicatedDesktopGUIExecutable(item.AppID, exePath)
	if textutil.IsRunningUnderGoTest() {
		if !isDesktopGUI {
			return "terminal", nil
		}
		return "desktop", nil
	}

	extraLaunchEnv := platforms.PlatformExtraLaunchEnv(item.AppID)

	if isDesktopGUI {
		if strings.HasPrefix(exePath, "aumid:") && BootstrapTargetOS == "windows" {
			aumid := strings.TrimSpace(strings.TrimPrefix(exePath, "aumid:"))
			if aumid == "" || strings.ContainsAny(aumid, ";&|`\r\n") {
				return "", fmt.Errorf("无效的应用标识")
			}
			cmd := sysutil.NoConsoleCmd("explorer.exe", "shell:AppsFolder\\"+aumid)
			return "desktop", cmd.Start()
		}
		if BootstrapTargetOS == "darwin" && strings.HasSuffix(strings.ToLower(exePath), ".app") {
			args := []string{"-a", exePath}
			if workDir != "" && item.Group == "desktop" {
				args = append(args, workDir)
			}
			cmd := sysutil.HiddenCmd("open", args...)
			cmd.Env = buildEnvWithManagedPaths(extraLaunchEnv)
			return "desktop", cmd.Start()
		}
		var args []string
		if workDir != "" && item.Group == "desktop" {
			args = append(args, workDir)
		}
		cmd := sysutil.NoConsoleCmd(exePath, args...)
		if workDir != "" {
			cmd.Dir = workDir
		} else {
			cmd.Dir = filepath.Dir(exePath)
		}
		cmd.Env = buildEnvWithManagedPaths(extraLaunchEnv)
		return "desktop", cmd.Start()
	}

	childEnv := buildEnvWithManagedPaths(extraLaunchEnv)
	switch BootstrapTargetOS {
	case "windows":
		launchBin, launchArgs := ResolveWindowsCLILaunchTarget(exePath)
		if wt := findWindowsTerminalBinary(); wt != "" {
			var wtArgs []string
			if workDir != "" && !strings.ContainsAny(workDir, ";\r\n") {
				wtArgs = append(wtArgs, "-d", workDir)
			}
			wtArgs = append(wtArgs, launchBin)
			wtArgs = append(wtArgs, launchArgs...)
			cmd := exec.Command(wt, wtArgs...)
			cmd.Dir = workDir
			cmd.Env = childEnv
			if err := cmd.Start(); err == nil {
				return "terminal", nil
			}
		}
		if strings.HasSuffix(strings.ToLower(launchBin), ".exe") {
			cmd := sysutil.NewConsoleCmd(launchBin, launchArgs...)
			cmd.Dir = workDir
			cmd.Env = childEnv
			return "terminal", cmd.Start()
		}
		_ = ensureManagedDirsInPath(ManagedPortableNodeBinDir(), ManagedNpmGlobalBinDir(), filepath.Join(host.HomeDir(), ".local", "bin"))
		return "terminal", host.ShellExecuteInDir(exePath, workDir)

	case "darwin":
		shLine := fmt.Sprintf("export PATH=%s:$PATH; cd %s && exec %s",
			posixSingleQuote(ManagedPortableNodeBinDir()+":"+ManagedNpmGlobalBinDir()+":"+filepath.Join(host.HomeDir(), ".local", "bin")),
			posixSingleQuote(workDir),
			posixSingleQuote(exePath),
		)
		osa := fmt.Sprintf(`tell application "Terminal"
	activate
	do script %s
end tell`, strconvQuoteAppleScript(shLine))
		cmd := exec.Command("osascript", "-e", osa)
		cmd.Env = childEnv
		return "terminal", cmd.Start()

	default:
		for _, term := range []string{"x-terminal-emulator", "gnome-terminal", "konsole", "xfce4-terminal"} {
			if tp, err := bootstrapLookPath(term); err == nil && tp != "" {
				var cmd *exec.Cmd
				if term == "gnome-terminal" {
					cmd = exec.Command(tp, "--working-directory="+workDir, "--", exePath)
				} else {
					cmd = exec.Command(tp, "-e", exePath)
					cmd.Dir = workDir
				}
				cmd.Env = childEnv
				if err := cmd.Start(); err == nil {
					return "terminal", nil
				}
			}
		}
		return "", fmt.Errorf("未检测到可用的桌面终端程序")
	}
}

func posixSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func strconvQuoteAppleScript(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

func detectWindowsMsixAumid(pkgGlob, appID string) string {
	localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localAppData == "" {
		return ""
	}
	matches, err := filepath.Glob(filepath.Join(localAppData, "Packages", pkgGlob))
	if err != nil {
		return ""
	}
	for _, m := range matches {
		base := filepath.Base(m)
		if base == "" || strings.Contains(strings.ToLower(base), "primaryruntime") {
			continue
		}
		if st, serr := os.Stat(m); serr == nil && st.IsDir() {
			return base + "!" + appID
		}
	}
	return ""
}

// relaunchGUIProcessNames strictly allowlists dedicated desktop client executables.
// NEVER include terminal emulators, shells, node, or ohlao binaries.
var relaunchGUIProcessNames = map[string][]string{
	"codex-desktop":    {"Codex"},
	"claude-desktop":   {"Claude"},
	"opencode-desktop": {"OpenCode"},
	"cursor":           {"Cursor"},
	"vscode":           {"Code"},
	"cherry":           {"Cherry Studio"},
	"chatbox":          {"Chatbox"},
	"nisoo":            {"Nisoo"},
	"zed":              {"Zed"},
	"magpie":           {"Magpie"},
	"dsh":              {"DSH NEXT"},
	"grok-build":       {"Grok Build", "Cursor"},
}

func companionDesktopAppID(appID string) string {
	switch strings.ToLower(strings.TrimSpace(appID)) {
	case "codex":
		return "codex-desktop"
	case "claude":
		return "claude-desktop"
	case "opencode":
		return "opencode-desktop"
	default:
		return ""
	}
}

func isGUIProcessRunning(procNames []string) bool {
	if len(procNames) == 0 || textutil.IsRunningUnderGoTest() || os.Getenv("AG_NO_KILL") != "" {
		return false
	}
	for _, name := range procNames {
		if BootstrapTargetOS == "windows" {
			out, err := sysutil.HiddenCmd("tasklist", "/FI", "IMAGENAME eq "+name+".exe", "/NH").Output()
			if err == nil && strings.Contains(strings.ToLower(string(out)), strings.ToLower(name+".exe")) {
				return true
			}
		} else {
			if exec.Command("pgrep", "-x", name).Run() == nil {
				return true
			}
			if BootstrapTargetOS == "darwin" && exec.Command("pgrep", "-f", "/"+name+".app/").Run() == nil {
				return true
			}
		}
	}
	return false
}

func stopGUIProcessesAndWait(procNames []string) bool {
	if !isGUIProcessRunning(procNames) {
		return false
	}
	for _, name := range procNames {
		if BootstrapTargetOS == "windows" {
			_ = sysutil.HiddenCmd("taskkill", "/IM", name+".exe", "/F").Run()
		} else {
			if BootstrapTargetOS == "darwin" {
				_ = exec.Command("osascript", "-e", fmt.Sprintf(`tell application "%s" to quit`, name)).Run()
			}
			_ = exec.Command("pkill", "-x", name).Run()
		}
	}
	deadline := time.Now().Add(2400 * time.Millisecond)
	for time.Now().Before(deadline) {
		if !isGUIProcessRunning(procNames) {
			break
		}
		time.Sleep(180 * time.Millisecond)
	}
	time.Sleep(250 * time.Millisecond)
	return true
}

// HandlePlatformRelaunch POST /api/platform/relaunch
// Safely restarts a running dedicated GUI client (or opens a fresh CLI terminal) after switching credentials.
func HandlePlatformRelaunch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		Platform      string `json:"platform"`
		AppID         string `json:"appId"`
		WorkDir       string `json:"workDir"`
		PreferDesktop *bool  `json:"preferDesktop"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req)
	}
	appID := strings.ToLower(strings.TrimSpace(req.AppID))
	if appID == "" {
		appID = strings.ToLower(strings.TrimSpace(req.Platform))
	}
	if appID == "" {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "缺少客户端标识"})
		return
	}

	if appID == "antigravity" {
		if deps.RelaunchAntigravity == nil {
			writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "未注册 Antigravity 重启入口"})
			return
		}
		if err := deps.RelaunchAntigravity(); err != nil {
			writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{
				"ok":    false,
				"appId": "antigravity",
				"error": ScrubBootstrapSecret(err.Error(), ""),
			})
			return
		}
		writeBootstrapJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"appId":     "antigravity",
			"appName":   "Antigravity",
			"mode":      "desktop",
			"restarted": true,
			"message":   "已重开 Antigravity 以应用新配置",
		})
		return
	}

	preferDesktop := true
	if req.PreferDesktop != nil {
		preferDesktop = *req.PreferDesktop
	}

	targetID := appID
	if compID := companionDesktopAppID(appID); compID != "" {
		compExe := DetectBootstrapAppExecutable(compID)
		compRunning := isGUIProcessRunning(relaunchGUIProcessNames[compID])
		cliExe := DetectBootstrapAppExecutable(appID)
		if compExe != "" && (compRunning || preferDesktop || cliExe == "") {
			targetID = compID
		}
	}

	item, ok := LookupBootstrapCatalogItem(targetID)
	if !ok || item.Group == "mobile" {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "该工具不支持自动重开"})
		return
	}

	workDir, err := resolveOrInitBeginnerWorkspace(req.WorkDir, item.Group == "cli")
	if err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	exePath := DetectBootstrapAppExecutable(item.AppID)
	if exePath == "" && targetID != appID {
		// Fallback to original CLI if desktop companion vanished
		if origItem, origOK := LookupBootstrapCatalogItem(appID); origOK {
			item = origItem
			workDir, _ = resolveOrInitBeginnerWorkspace(req.WorkDir, item.Group == "cli")
			exePath = DetectBootstrapAppExecutable(item.AppID)
		}
	}
	if exePath == "" {
		writeBootstrapJSON(w, http.StatusNotFound, map[string]any{
			"ok":    false,
			"appId": item.AppID,
			"error": fmt.Sprintf("尚未在电脑上检测到 %s，请先完成安装", item.Name),
		})
		return
	}

	restarted := false
	if procNames := relaunchGUIProcessNames[item.AppID]; len(procNames) > 0 {
		restarted = stopGUIProcessesAndWait(procNames)
	}

	launchMode, err := launchWhitelistedApp(item, exePath, workDir)
	if err != nil {
		writeBootstrapJSON(w, http.StatusInternalServerError, map[string]any{
			"ok":    false,
			"appId": item.AppID,
			"error": ScrubBootstrapSecret("重开失败: "+err.Error(), ""),
		})
		return
	}

	msg := fmt.Sprintf("已打开 %s", item.Name)
	if restarted {
		msg = fmt.Sprintf("已自动重启 %s 以应用新配置", item.Name)
	} else if launchMode == "terminal" {
		msg = fmt.Sprintf("已打开新的 %s 终端窗口应用新配置", item.Name)
	}
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"appId":     item.AppID,
		"appName":   item.Name,
		"mode":      launchMode,
		"restarted": restarted,
		"message":   msg,
	})
}

// apiBootstrapHelloTest POST /api/bootstrap/hello-test
func HandleBootstrapHelloTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		Model string `json:"model"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	}

	ep := strings.TrimRight(strings.TrimSpace(host.ActiveEndpoint()), "/")
	key := strings.TrimSpace(host.CurrentKey())
	if ep == "" || key == "" {
		writeBootstrapJSON(w, http.StatusOK, map[string]any{
			"ok":       false,
			"endpoint": ep,
			"error":    "尚未配置 API 密钥，请先登录或粘贴 API 密钥",
		})
		return
	}
	epURL, parseErr := neturl.Parse(ep)
	if parseErr != nil || epURL.Host == "" {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "当前网关节点地址无效"})
		return
	}

	model := strings.TrimSpace(req.Model)
	if model != "" && !safeModelIdentRe.MatchString(model) {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "模型标识格式不合法"})
		return
	}
	if model == "" {
		model = "claude-haiku-4-5-20251001"
	}

	ctx, cancel := context.WithTimeout(r.Context(), bootstrapHelloTimeout)
	defer cancel()

	start := time.Now()
	client := &http.Client{
		Timeout:   bootstrapHelloTimeout,
		Transport: BootstrapHTTPTransport,
		CheckRedirect: func(redirectReq *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return fmt.Errorf("重定向次数超限")
			}
			// 严禁跨 Host 或降级协议重定向，防止 x-api-key 自定义请求头外泄
			if !strings.EqualFold(redirectReq.URL.Scheme, epURL.Scheme) || !strings.EqualFold(redirectReq.URL.Host, epURL.Host) {
				return fmt.Errorf("已拦截跨域或降级重定向")
			}
			return nil
		},
	}
	prompt := "请用一句20字以内的简短自然中文回复连接测试成功并打个招呼"

	reply, usedModel, oaiErr := tryOpenAIHelloGreeting(ctx, client, ep, key, model, prompt)
	if oaiErr == nil && strings.TrimSpace(reply) != "" {
		writeBootstrapJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"replyText": ScrubBootstrapSecret(strings.TrimSpace(reply), key),
			"model":     textutil.FirstNonEmpty(usedModel, model),
			"protocol":  "openai",
			"latencyMs": time.Since(start).Milliseconds(),
			"endpoint":  ep,
		})
		return
	}

	reply, usedModel, antErr := tryAnthropicHelloGreeting(ctx, client, ep, key, model, prompt)
	if antErr == nil && strings.TrimSpace(reply) != "" {
		writeBootstrapJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"replyText": ScrubBootstrapSecret(strings.TrimSpace(reply), key),
			"model":     textutil.FirstNonEmpty(usedModel, model),
			"protocol":  "anthropic",
			"latencyMs": time.Since(start).Milliseconds(),
			"endpoint":  ep,
		})
		return
	}

	combinedErr := textutil.FirstNonEmpty(errStr(oaiErr), errStr(antErr))
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":        false,
		"model":     model,
		"latencyMs": time.Since(start).Milliseconds(),
		"endpoint":  ep,
		"error":     ScrubBootstrapSecret("连接测试未通过: "+combinedErr, key),
	})
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func tryOpenAIHelloGreeting(ctx context.Context, client *http.Client, ep, key, model, prompt string) (string, string, error) {
	payload := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens": 60,
		"stream":     false,
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/chat/completions", bytes.NewReader(rawBody))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("User-Agent", installerUserAgent())

	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d (%s)", resp.StatusCode, summarizeUpstreamErr(respBytes, key))
	}

	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", "", err
	}
	if len(parsed.Choices) == 0 {
		return "", parsed.Model, fmt.Errorf("响应缺少 choices")
	}
	text := extractMessageContentText(parsed.Choices[0].Message.Content)
	if strings.TrimSpace(text) == "" {
		return "", parsed.Model, fmt.Errorf("返回文本为空")
	}
	return text, parsed.Model, nil
}

func tryAnthropicHelloGreeting(ctx context.Context, client *http.Client, ep, key, model, prompt string) (string, string, error) {
	payload := map[string]any{
		"model":      model,
		"max_tokens": 60,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep+"/v1/messages", bytes.NewReader(rawBody))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", key)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("User-Agent", installerUserAgent())

	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("HTTP %d (%s)", resp.StatusCode, summarizeUpstreamErr(respBytes, key))
	}

	var parsed struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", "", err
	}
	var parts []string
	for _, block := range parsed.Content {
		if strings.TrimSpace(block.Text) != "" {
			parts = append(parts, strings.TrimSpace(block.Text))
		}
	}
	joined := strings.Join(parts, " ")
	if joined == "" {
		return "", parsed.Model, fmt.Errorf("返回内容为空")
	}
	return joined, parsed.Model, nil
}

func extractMessageContentText(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case []any:
		var sb strings.Builder
		for _, item := range val {
			if m, ok := item.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok {
					sb.WriteString(txt)
				}
			}
		}
		return sb.String()
	default:
		return ""
	}
}

func summarizeUpstreamErr(raw []byte, secret string) string {
	var env struct {
		Error any `json:"error"`
	}
	msg := ""
	if json.Unmarshal(raw, &env) == nil && env.Error != nil {
		switch e := env.Error.(type) {
		case string:
			msg = e
		case map[string]any:
			if m, ok := e["message"].(string); ok {
				msg = m
			}
		}
	}
	if msg == "" {
		msg = strings.TrimSpace(string(raw))
	}
	msg = strings.ReplaceAll(strings.ReplaceAll(msg, "\r", " "), "\n", " ")
	if len(msg) > 160 {
		msg = msg[:160] + "…"
	}
	return ScrubBootstrapSecret(msg, secret)
}
