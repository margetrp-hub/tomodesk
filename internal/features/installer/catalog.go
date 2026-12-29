package installer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/core/textutil"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---------- 子系统 2：软件安装目录（桌面端与 CLI 严格隔离探测）、异步任务队列与自动配置 ----------

func isStandaloneDesktopVariantID(norm string) bool {
	return norm == "claude-desktop" || norm == "opencode-desktop" || norm == "codex-desktop" || norm == "cursor" || norm == "vscode"
}

func isBootstrapCLIAgentID(norm string) bool {
	switch norm {
	case "claude", "codex", "gemini", "opencode", "openclaw", "droid", "qwen", "codebuddy", "kimi", "aider", "pi", "dsh":
		return true
	default:
		return false
	}
}

func IsDesktopGUIPathForCLI(cliAppID, candidate string) bool {
	// 候选路径可能来自注册表/配置等 Windows 风格记录，在任何平台上都要
	// 先把反斜杠统一成斜杠（filepath.ToSlash 在非 Windows 上不转换反斜杠）。
	low := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(candidate), "\\", "/"))
	if low == "" {
		return false
	}
	if strings.Contains(low, ".app/") || strings.HasSuffix(low, ".app") || strings.HasPrefix(low, "/applications/") {
		return true
	}
	if cliAppID == "claude" && (strings.Contains(low, "anthropicclaude") || strings.Contains(low, "/programs/claude/")) {
		return true
	}
	if cliAppID == "codex" && (strings.Contains(low, "/programs/codex/") || strings.Contains(low, "/program files/codex/")) {
		return true
	}
	if cliAppID == "opencode" && (strings.Contains(low, "ai.opencode.desktop") || strings.Contains(low, "/programs/opencode/")) {
		return true
	}
	if cliAppID == "codebuddy" && (strings.Contains(low, "/programs/codebuddy") || strings.Contains(low, "/program files/codebuddy")) {
		return true
	}
	return false
}

func detectRooCodeExtensionInstalled() bool {
	var roots []string
	if custom := strings.TrimSpace(os.Getenv("OHLAO_IDE_EXTENSIONS_DIR")); custom != "" {
		roots = append(roots, filepath.Clean(custom))
	}
	h := host.HomeDir()
	if h != "" {
		roots = append(roots,
			filepath.Join(h, ".vscode", "extensions"),
			filepath.Join(h, ".cursor", "extensions"),
		)
	}
	for _, r := range roots {
		entries, err := os.ReadDir(r)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			low := strings.ToLower(ent.Name())
			if strings.HasPrefix(low, "rooveterinaryinc.roo-cline") || strings.HasPrefix(low, "saoudrizwan.claude-dev") {
				return true
			}
		}
	}
	return false
}

func findIDEExtensionCLIs() []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || !fsutil.Exists(p) {
			return
		}
		k := strings.ToLower(filepath.Clean(p))
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, p)
	}
	if BootstrapTargetOS == "windows" {
		lad := os.Getenv("LOCALAPPDATA")
		pf := os.Getenv("ProgramFiles")
		pf86 := os.Getenv("ProgramFiles(x86)")
		add(filepath.Join(lad, "Programs", "cursor", "resources", "app", "bin", "cursor.cmd"))
		add(filepath.Join(pf, "Cursor", "resources", "app", "bin", "cursor.cmd"))
		add(filepath.Join(lad, "Programs", "Microsoft VS Code", "bin", "code.cmd"))
		add(filepath.Join(pf, "Microsoft VS Code", "bin", "code.cmd"))
		add(filepath.Join(pf86, "Microsoft VS Code", "bin", "code.cmd"))
	} else if BootstrapTargetOS == "darwin" {
		h := host.HomeDir()
		add("/Applications/Cursor.app/Contents/Resources/app/bin/cursor")
		add(filepath.Join(h, "Applications", "Cursor.app", "Contents", "Resources", "app", "bin", "cursor"))
		add("/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code")
		add(filepath.Join(h, "Applications", "Visual Studio Code.app", "Contents", "Resources", "app", "bin", "code"))
	}
	for _, bin := range []string{"cursor", "code"} {
		if lp, err := bootstrapLookPath(bin); err == nil {
			add(lp)
		}
	}
	return out
}

// detectBootstrapAppExecutable 严格隔离图形桌面版（.exe/.app）与命令行工具（CLI）路径探测，防止双向串台
func DetectBootstrapAppExecutable(appID string) string {
	norm := strings.ToLower(strings.TrimSpace(appID))
	isCLIAgent := isBootstrapCLIAgentID(norm)

	BootstrapHookMu.RLock()
	hook := BootstrapDetectExecutableHook
	isCustomHook := BootstrapDetectHookCustom
	BootstrapHookMu.RUnlock()

	if isCustomHook && hook != nil && !isStandaloneDesktopVariantID(norm) && !isCLIAgent {
		if p := strings.TrimSpace(hook(norm)); p != "" && fsutil.Exists(p) {
			return p
		}
	}
	if !isCustomHook && !isStandaloneDesktopVariantID(norm) && !isCLIAgent && norm != "roo-code" {
		if hook != nil {
			if p := strings.TrimSpace(hook(norm)); p != "" && fsutil.Exists(p) {
				return p
			}
		} else if !textutil.IsRunningUnderGoTest() {
			if p := strings.TrimSpace(platforms.DetectPlatformExecutable(norm)); p != "" && fsutil.Exists(p) {
				return p
			}
		}
	}

	switch norm {
	case "nisoo":
		var cands []string
		if BootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(managedAppsRoot(), "nisoo", "Nisoo.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Nisoo", "Nisoo.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "nisoo", "Nisoo.exe"),
			)
		} else if BootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Nisoo.app", filepath.Join(host.HomeDir(), "Applications", "Nisoo.app"))
		} else {
			cands = append(cands, filepath.Join(managedAppsRoot(), "nisoo", "nisoo"))
		}
		for _, c := range cands {
			if c != "" && fsutil.Exists(c) {
				return c
			}
		}
		if lp, err := bootstrapLookPath("nisoo"); err == nil && lp != "" && fsutil.Exists(lp) {
			return lp
		}
	case "cherry":
		var cands []string
		if BootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "cherry-studio", "Cherry Studio.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Cherry Studio", "Cherry Studio.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Cherry Studio", "Cherry Studio.exe"),
			)
		} else if BootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Cherry Studio.app", filepath.Join(host.HomeDir(), "Applications", "Cherry Studio.app"))
		}
		for _, c := range cands {
			if c != "" && fsutil.Exists(c) {
				return c
			}
		}
		if lp, err := bootstrapLookPath("cherry-studio"); err == nil && lp != "" && fsutil.Exists(lp) {
			return lp
		}
	case "chatbox":
		var cands []string
		if BootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "chatbox", "Chatbox.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Chatbox", "Chatbox.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "chatbox", "Chatbox.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Chatbox", "Chatbox.exe"),
			)
		} else if BootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Chatbox.app", filepath.Join(host.HomeDir(), "Applications", "Chatbox.app"))
		}
		for _, c := range cands {
			if c != "" && fsutil.Exists(c) {
				return c
			}
		}
		if lp, err := bootstrapLookPath("chatbox"); err == nil && lp != "" && fsutil.Exists(lp) {
			return lp
		}
	case "antigravity":
		if dir := host.ResolveAGDir(); dir != "" {
			if BootstrapTargetOS == "windows" {
				exe := filepath.Join(dir, "Antigravity.exe")
				if fsutil.Exists(exe) {
					return exe
				}
			} else if BootstrapTargetOS == "darwin" {
				if strings.HasSuffix(strings.ToLower(dir), ".app") && fsutil.Exists(dir) {
					return dir
				}
				app := "/Applications/Antigravity.app"
				if fsutil.Exists(app) {
					return app
				}
			} else {
				exe := filepath.Join(dir, "antigravity")
				if fsutil.Exists(exe) {
					return exe
				}
			}
		}
	case "claude-desktop":
		var cands []string
		if BootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "AnthropicClaude", "claude.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Claude", "Claude.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Claude", "Claude.exe"),
			)
		} else if BootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Claude.app", filepath.Join(host.HomeDir(), "Applications", "Claude.app"))
		}
		for _, c := range cands {
			if c != "" && fsutil.Exists(c) {
				return c
			}
		}
		if BootstrapTargetOS == "windows" {
			if aumid := detectWindowsMsixAumid("Claude_*", "Claude"); aumid != "" {
				return "aumid:" + aumid
			}
		}
	case "opencode-desktop":
		var cands []string
		if BootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "ai.opencode.desktop", "OpenCode.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "OpenCode", "OpenCode.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "opencode-desktop", "OpenCode.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "OpenCode", "OpenCode.exe"),
			)
		} else if BootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/OpenCode.app", filepath.Join(host.HomeDir(), "Applications", "OpenCode.app"))
		}
		for _, c := range cands {
			if c != "" && fsutil.Exists(c) {
				return c
			}
		}
	case "codex-desktop":
		var cands []string
		if BootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Codex", "Codex.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Codex", "Codex.exe"),
			)
		} else if BootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Codex.app", filepath.Join(host.HomeDir(), "Applications", "Codex.app"))
		}
		for _, c := range cands {
			if c != "" && fsutil.Exists(c) {
				return c
			}
		}
		if BootstrapTargetOS == "windows" {
			if aumid := detectWindowsMsixAumid("OpenAI.Codex_*", "App"); aumid != "" {
				return "aumid:" + aumid
			}
		}
	case "cursor":
		var cands []string
		if BootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "cursor", "Cursor.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Cursor", "Cursor.exe"),
			)
		} else if BootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Cursor.app", filepath.Join(host.HomeDir(), "Applications", "Cursor.app"))
		} else {
			if lp, err := bootstrapLookPath("cursor"); err == nil && lp != "" && fsutil.Exists(lp) {
				return lp
			}
		}
		for _, c := range cands {
			if c != "" && fsutil.Exists(c) {
				return c
			}
		}
	case "zed":
		var cands []string
		if BootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Zed", "Zed.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Zed", "bin", "zed.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Zed", "Zed.exe"),
			)
		} else if BootstrapTargetOS == "darwin" {
			cands = append(cands, "/Applications/Zed.app", filepath.Join(host.HomeDir(), "Applications", "Zed.app"))
		} else {
			cands = append(cands,
				filepath.Join(host.HomeDir(), ".local", "bin", "zed"),
				"/usr/bin/zed",
				"/usr/local/bin/zed",
			)
			if lp, err := bootstrapLookPath("zed"); err == nil && lp != "" && fsutil.Exists(lp) {
				cands = append(cands, lp)
			}
		}
		for _, c := range cands {
			if c != "" && fsutil.Exists(c) {
				return c
			}
		}
	case "vscode":
		var cands []string
		if BootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Microsoft VS Code", "Code.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Microsoft VS Code", "Code.exe"),
				filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft VS Code", "Code.exe"),
			)
		} else if BootstrapTargetOS == "darwin" {
			cands = append(cands,
				"/Applications/Visual Studio Code.app",
				filepath.Join(host.HomeDir(), "Applications", "Visual Studio Code.app"),
			)
		} else {
			cands = append(cands, "/usr/share/code/code", "/usr/bin/code")
			if lp, err := bootstrapLookPath("code"); err == nil && lp != "" && fsutil.Exists(lp) {
				cands = append(cands, lp)
			}
		}
		for _, c := range cands {
			if c != "" && fsutil.Exists(c) {
				return c
			}
		}
	case "roo-code":
		if detectRooCodeExtensionInstalled() {
			if curExe := DetectBootstrapAppExecutable("cursor"); curExe != "" {
				return curExe
			}
			if vsExe := DetectBootstrapAppExecutable("vscode"); vsExe != "" {
				return vsExe
			}
		}
	case "claude", "codex", "gemini", "opencode", "openclaw", "droid", "qwen", "codebuddy", "kimi", "aider", "pi", "dsh":
		item, ok := LookupBootstrapCatalogItem(norm)
		if !ok || item.cliBinName == "" {
			return ""
		}
		bin := item.cliBinName
		var cands []string
		if BootstrapTargetOS == "windows" {
			cands = append(cands,
				filepath.Join(ManagedNpmGlobalBinDir(), bin+".cmd"),
				filepath.Join(ManagedNpmGlobalBinDir(), bin+".exe"),
				filepath.Join(host.AppDataDir(), "npm", bin+".cmd"),
				filepath.Join(host.HomeDir(), ".local", "bin", bin+".exe"),
				filepath.Join(host.HomeDir(), ".local", "bin", bin+".cmd"),
				filepath.Join(host.HomeDir(), ".cargo", "bin", bin+".exe"),
			)
		} else {
			cands = append(cands,
				filepath.Join(ManagedNpmGlobalBinDir(), bin),
				filepath.Join(host.HomeDir(), ".npm-global", "bin", bin),
				filepath.Join(host.HomeDir(), ".local", "bin", bin),
				filepath.Join(host.HomeDir(), ".cargo", "bin", bin),
				filepath.Join(host.HomeDir(), ".opencode", "bin", bin),
				"/opt/homebrew/bin/"+bin,
				"/usr/local/bin/"+bin,
			)
		}
		for _, c := range cands {
			if c != "" && fsutil.Exists(c) && !IsDesktopGUIPathForCLI(norm, c) {
				return c
			}
		}
		if lp, err := bootstrapLookPath(bin); err == nil && lp != "" && fsutil.Exists(lp) && !IsDesktopGUIPathForCLI(norm, lp) {
			return lp
		}
		if hook != nil {
			if p := strings.TrimSpace(hook(norm)); p != "" && fsutil.Exists(p) && !IsDesktopGUIPathForCLI(norm, p) {
				return p
			}
		}
	case "magpie":
		if cli := platforms.FindMagpieCLI(); cli != "" && fsutil.Exists(cli) {
			return cli
		}
		if BootstrapTargetOS == "darwin" && fsutil.Exists("/Applications/Magpie.app") {
			return "/Applications/Magpie.app"
		}
		if BootstrapTargetOS == "windows" {
			cand := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Magpie", "Magpie.exe")
			if fsutil.Exists(cand) {
				return cand
			}
		}
	}
	return ""
}

func isBootstrapAppConfigured(item BootstrapAppCatalogItem) bool {
	targetID := item.configTargetID
	if targetID == "" {
		targetID = item.AppID
	}
	if _, ok := platforms.FindPlatformMeta(targetID); ok {
		conf, _, _ := platforms.DetectPlatformConfigured(targetID)
		return conf && platforms.PlatformMode(targetID) == "gateway" && strings.TrimSpace(host.CurrentKey()) != ""
	}
	return false
}

func resolveNisooMobileAPKMeta(ctx context.Context) (apkURL string, apkName string) {
	NisooMobileCacheMu.Lock()
	if NisooMobileAPKURL != "" && time.Since(NisooMobileCachedAt) < nisooMobileMetaTTL {
		u, n := NisooMobileAPKURL, NisooMobileAPKName
		NisooMobileCacheMu.Unlock()
		return u, n
	}
	NisooMobileCacheMu.Unlock()

	fetchCtx, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
	defer cancel()
	rel, err := fetchLatestGitHubRelease(fetchCtx, "margetrp-hub/nisoo")
	if err == nil && rel != nil {
		if asset := pickNisooAndroidAPKAsset(rel); asset != nil && asset.BrowserDownloadURL != "" {
			NisooMobileCacheMu.Lock()
			NisooMobileAPKURL = asset.BrowserDownloadURL
			NisooMobileAPKName = asset.Name
			NisooMobileCachedAt = time.Now()
			NisooMobileCacheMu.Unlock()
			return asset.BrowserDownloadURL, asset.Name
		}
	}
	return "", ""
}

func pickNisooAndroidAPKAsset(rel *GithubReleasePayload) *GithubReleaseAsset {
	if rel == nil {
		return nil
	}
	for i := range rel.Assets {
		a := &rel.Assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if strings.HasPrefix(low, "nisoo-") && strings.HasSuffix(low, "-android-release.apk") {
			return a
		}
	}
	for i := range rel.Assets {
		a := &rel.Assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if strings.HasPrefix(low, "nisoo-") && strings.HasSuffix(low, ".apk") {
			return a
		}
	}
	return nil
}

func findDownloadedNisooAPKPath(preferredName string) string {
	wsDir, _ := ResolveUnifiedWorkspaceDir()
	dlDir := filepath.Join(wsDir, "downloads")
	if preferredName != "" {
		cand := filepath.Join(dlDir, filepath.Base(preferredName))
		if fsutil.Exists(cand) {
			return cand
		}
	}
	entries, err := os.ReadDir(dlDir)
	if err != nil {
		return ""
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		low := strings.ToLower(ent.Name())
		if strings.HasPrefix(low, "nisoo-") && strings.HasSuffix(low, ".apk") {
			return filepath.Join(dlDir, ent.Name())
		}
	}
	return ""
}

func buildMobileCatalogItems(ctx context.Context) []bootstrapMobileAppItem {
	out := make([]bootstrapMobileAppItem, 0, len(bootstrapMobileCatalogTemplate))
	for _, tpl := range bootstrapMobileCatalogTemplate {
		it := tpl
		it.Platforms = append([]string{}, tpl.Platforms...)
		if it.AppID == "nisoo-mobile" {
			apkURL, apkName := resolveNisooMobileAPKMeta(ctx)
			if apkURL != "" {
				it.DownloadURL = apkURL
				it.QRURL = apkURL
			}
			it.DownloadedPath = findDownloadedNisooAPKPath(apkName)
		}
		out = append(out, it)
	}
	return out
}

func buildMobileConnectGuide() bootstrapMobileConnectGuide {
	ep := strings.TrimRight(strings.TrimSpace(host.ActiveEndpoint()), "/")
	if ep == "" {
		ep = host.DefaultEndpoint()
	}
	k := strings.TrimSpace(host.CurrentKey())
	mask := ""
	if k != "" {
		mask = textutil.MaskKey(k)
	}
	var recModels []string
	defModel := ""
	s := host.SettingsSnapshot()
	for _, m := range s.PlatformModels {
		m = strings.TrimSpace(m)
		if m != "" {
			if defModel == "" {
				defModel = m
			}
			recModels = textutil.AppendUniqueString(recModels, m)
		}
	}
	if recModels == nil {
		recModels = []string{}
	}
	return bootstrapMobileConnectGuide{
		Endpoint:          ep,
		BaseURLOpenAI:     ep + "/v1",
		BaseURLAnthropic:  ep,
		BaseURLGemini:     ep,
		DefaultModel:      defModel,
		RecommendedModels: recModels,
		HasConfiguredKey:  k != "",
		KeyMask:           mask,
		Steps: []string{
			"1. 在手机端打开客户端「设置 -> 模型服务 / 自定义接口」",
			"2. 接口类型选择 OpenAI 兼容，API 地址填写上方 Base URL（以 /v1 结尾）",
			"3. 填入您个人的 API 密钥并从模型列表拉取可用模型即可使用",
		},
	}
}

// apiBootstrapCatalog GET /api/bootstrap/catalog
func HandleBootstrapCatalog(w http.ResponseWriter, r *http.Request) {
	items := make([]BootstrapAppCatalogItem, 0, len(BootstrapCatalogTemplate))
	for _, tpl := range BootstrapCatalogTemplate {
		it := tpl
		exe := DetectBootstrapAppExecutable(it.AppID)
		it.ExePath = exe
		it.Installed = exe != "" || (it.AppID == "antigravity" && platforms.DetectPlatformInstalled("antigravity"))
		it.Configured = isBootstrapAppConfigured(it)
		items = append(items, it)
	}
	_, nodeReady := collectBootstrapPrereqs()
	wsDir, _ := ResolveUnifiedWorkspaceDir()
	writeBootstrapJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"hasDefaultKey":      strings.TrimSpace(host.CurrentKey()) != "",
		"nodeReadyForNpm":    nodeReady,
		"workspaceDir":       wsDir,
		"items":              items,
		"mobileApps":         buildMobileCatalogItems(r.Context()),
		"mobileConnectGuide": buildMobileConnectGuide(),
	})
}

// apiBootstrapInstall POST /api/bootstrap/install
func HandleBootstrapInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		AppID         string `json:"appId"`
		AutoConfigure *bool  `json:"autoConfigure"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req); err != nil {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式无效"})
		return
	}
	item, ok := LookupBootstrapCatalogItem(req.AppID)
	if !ok {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "不在官方白名单内的客户端标识"})
		return
	}
	autoCfg := true
	if req.AutoConfigure != nil {
		autoCfg = *req.AutoConfigure
	}
	if item.Group == "mobile" {
		autoCfg = false
	}

	BootstrapJobsMu.Lock()
	for _, jid := range BootstrapJobsOrd {
		if existing, existsJob := BootstrapJobsMap[jid]; existsJob && existing.AppID == item.AppID && existing.Status == "running" {
			snap := existing.snapshot()
			BootstrapJobsMu.Unlock()
			writeBootstrapJSON(w, http.StatusOK, map[string]any{"ok": true, "deduped": true, "job": snap})
			return
		}
	}
	BootstrapJobsMu.Unlock()

	job := enqueueCustomBootstrapJob(item.AppID, item.Name, func(ctx context.Context, update func(pct int, stage, logLine string)) (BootstrapExecOutcome, error) {
		return ExecuteCatalogAppInstall(ctx, item, update)
	}, autoCfg)

	writeBootstrapJSON(w, http.StatusOK, map[string]any{"ok": true, "job": job})
}

func enqueueCustomBootstrapJob(
	appID string,
	appName string,
	runner func(ctx context.Context, update func(pct int, stage, logLine string)) (BootstrapExecOutcome, error),
	autoCfg bool,
) BootstrapInstallJob {
	ctx, cancel := context.WithCancel(context.Background())
	now := time.Now()

	BootstrapJobsMu.Lock()
	bootstrapJobSeq++
	jid := fmt.Sprintf("job-%d-%d", now.UnixMilli(), bootstrapJobSeq)
	job := &BootstrapInstallJob{
		JobID:         jid,
		AppID:         appID,
		AppName:       appName,
		Status:        "running",
		ProgressPct:   2,
		StageLabel:    "正在准备安装环境…",
		Logs:          []string{fmt.Sprintf("[%s] 开始准备 %s", now.Format("15:04:05"), appName)},
		AutoConfigure: autoCfg,
		StartedAt:     now.Format(time.RFC3339),
		UpdatedUnixMs: now.UnixMilli(),
		cancel:        cancel,
	}
	BootstrapJobsMap[jid] = job
	BootstrapJobsOrd = append(BootstrapJobsOrd, jid)
	if len(BootstrapJobsOrd) > maxBootstrapJobHistory {
		var kept []string
		for _, id := range BootstrapJobsOrd {
			j := BootstrapJobsMap[id]
			if j != nil && (j.Status == "running" || len(BootstrapJobsOrd)-len(kept) <= maxBootstrapJobHistory) {
				kept = append(kept, id)
			} else {
				delete(BootstrapJobsMap, id)
			}
		}
		BootstrapJobsOrd = kept
	}
	snap := job.snapshot()
	BootstrapJobsMu.Unlock()

	updateFn := func(pct int, stage, logLine string) {
		BootstrapJobsMu.Lock()
		defer BootstrapJobsMu.Unlock()
		if job.Status != "running" {
			return
		}
		if pct > job.ProgressPct && pct <= 100 {
			job.ProgressPct = pct
		}
		if strings.TrimSpace(stage) != "" {
			job.StageLabel = ScrubBootstrapSecret(stage, "")
		}
		if strings.TrimSpace(logLine) != "" {
			entry := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), ScrubBootstrapSecret(logLine, ""))
			job.Logs = append(job.Logs, entry)
			if len(job.Logs) > maxBootstrapJobLogs {
				job.Logs = append([]string{}, job.Logs[len(job.Logs)-maxBootstrapJobLogs:]...)
			}
		}
		job.UpdatedUnixMs = time.Now().UnixMilli()
	}

	go func() {
		defer cancel()
		outcome, err := runner(ctx, updateFn)

		isMobileTask := appID == "nisoo-mobile"
		isPrereqTask := strings.HasPrefix(appID, "prereq-")

		exePath := outcome.ExePath
		if exePath == "" && !isPrereqTask && !isMobileTask && !outcome.GuidedOnly {
			exePath = DetectBootstrapAppExecutable(appID)
		}

		// 仅当程序确实安装到位（非仅打开网页/安装向导）时才触发自动写入配置
		var configured bool
		cfgNote := outcome.GuideNote
		if err == nil && autoCfg && !isPrereqTask && !isMobileTask && !outcome.GuidedOnly {
			if strings.TrimSpace(host.CurrentKey()) != "" {
				updateFn(94, "安装完成，正在写入接口配置…", "同步网关接口与密钥配置")
				if cfgErr := AutoConfigureInstalledApp(appID); cfgErr == nil {
					configured = true
					cfgNote = "已写入网关接口配置，打开即可使用"
				} else {
					cfgNote = ScrubBootstrapSecret(cfgErr.Error(), "")
				}
			} else {
				cfgNote = "配置默认密钥后可一键写入连接通道"
			}
		}

		BootstrapJobsMu.Lock()
		defer BootstrapJobsMu.Unlock()
		fin := time.Now()
		job.FinishedAt = fin.Format(time.RFC3339)
		job.UpdatedUnixMs = fin.UnixMilli()
		job.cancel = nil

		if job.Status == "cancelled" || errors.Is(err, context.Canceled) {
			job.Status = "cancelled"
			job.StageLabel = "已取消"
			job.Error = "任务已由用户取消"
			job.Logs = append(job.Logs, fmt.Sprintf("[%s] 任务已取消", fin.Format("15:04:05")))
			return
		}
		if err != nil {
			job.Status = "failed"
			cleanErr := ScrubBootstrapSecret(err.Error(), "")
			job.Error = cleanErr
			job.StageLabel = "未完成：" + cleanErr
			job.Logs = append(job.Logs, fmt.Sprintf("[%s] 失败: %s", fin.Format("15:04:05"), cleanErr))
			return
		}
		job.Status = "succeeded"
		job.ProgressPct = 100
		job.Configured = configured
		job.ConfigNote = cfgNote
		job.GuidedOnly = outcome.GuidedOnly
		job.SavedPath = outcome.SavedPath

		if isMobileTask {
			job.CanLaunch = false
			job.StageLabel = "Android 安装包已下载并校验完成"
		} else if outcome.GuidedOnly {
			job.CanLaunch = false
			job.StageLabel = textutil.FirstNonEmpty(cfgNote, "已打开官方安装引导，完成安装后返回此处写入配置")
		} else {
			job.ExePath = exePath
			job.CanLaunch = exePath != ""
			if configured {
				job.StageLabel = "安装并写入配置完成"
			} else {
				job.StageLabel = "安装完成"
			}
		}
		job.Logs = append(job.Logs, fmt.Sprintf("[%s] %s 完成", fin.Format("15:04:05"), appName))
	}()

	return snap
}

// apiBootstrapJobs GET /api/bootstrap/jobs
func HandleBootstrapJobs(w http.ResponseWriter, r *http.Request) {
	BootstrapJobsMu.Lock()
	list := make([]BootstrapInstallJob, 0, len(BootstrapJobsOrd))
	for i := len(BootstrapJobsOrd) - 1; i >= 0; i-- {
		if j := BootstrapJobsMap[BootstrapJobsOrd[i]]; j != nil {
			list = append(list, j.snapshot())
		}
	}
	BootstrapJobsMu.Unlock()
	writeBootstrapJSON(w, http.StatusOK, map[string]any{"ok": true, "jobs": list})
}

// apiBootstrapCancel POST /api/bootstrap/cancel
func HandleBootstrapCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeBootstrapJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "仅支持 POST 请求"})
		return
	}
	var req struct {
		JobID string `json:"jobId"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.JobID) == "" {
		writeBootstrapJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "缺少有效的 jobId"})
		return
	}

	BootstrapJobsMu.Lock()
	job, ok := BootstrapJobsMap[strings.TrimSpace(req.JobID)]
	if !ok {
		BootstrapJobsMu.Unlock()
		writeBootstrapJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "未找到对应的任务"})
		return
	}
	cancelFn := job.cancel
	if job.Status == "running" {
		job.Status = "cancelled"
		job.StageLabel = "正在取消…"
		job.UpdatedUnixMs = time.Now().UnixMilli()
	}
	snap := job.snapshot()
	BootstrapJobsMu.Unlock()

	if cancelFn != nil {
		cancelFn()
	}
	writeBootstrapJSON(w, http.StatusOK, map[string]any{"ok": true, "job": snap})
}

func ExecuteCatalogAppInstall(ctx context.Context, item BootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (BootstrapExecOutcome, error) {
	switch item.AppID {
	case "nisoo":
		exe, err := installNisooDesktop(ctx, item, update)
		return BootstrapExecOutcome{ExePath: exe}, err
	case "nisoo-mobile":
		saved, err := downloadNisooAndroidAPK(ctx, item, update)
		return BootstrapExecOutcome{SavedPath: saved}, err
	case "cherry", "chatbox", "cursor", "claude-desktop", "opencode-desktop", "codex-desktop", "zed", "vscode":
		return installDesktopPkgOrRelease(ctx, item, update)
	case "roo-code":
		return installRooCodeExtension(ctx, item, update)
	case "antigravity":
		return installAntigravityDesktop(ctx, item, update)
	case "claude", "codex", "gemini", "opencode", "openclaw", "droid", "qwen", "codebuddy", "pi", "dsh":
		exe, err := installNpmCodingAgent(ctx, item, update)
		return BootstrapExecOutcome{ExePath: exe}, err
	case "kimi", "aider":
		return installPythonToolOrGuide(ctx, item, update)
	case "magpie":
		return installMagpieClient(ctx, item, update)
	default:
		return BootstrapExecOutcome{}, fmt.Errorf("未支持的安装项: %s", item.AppID)
	}
}

type GithubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
}

type GithubReleasePayload struct {
	TagName string               `json:"tag_name"`
	HTMLURL string               `json:"html_url"`
	Assets  []GithubReleaseAsset `json:"assets"`
}

func githubAPIBase() string {
	if custom := strings.TrimRight(strings.TrimSpace(BootstrapGitHubAPIBaseOverride), "/"); custom != "" {
		return custom
	}
	return "https://api.github.com"
}

func fetchLatestGitHubRelease(ctx context.Context, repo string) (*GithubReleasePayload, error) {
	apiURL := fmt.Sprintf("%s/repos/%s/releases/latest", githubAPIBase(), repo)
	raw, err := fetchBootstrapSmallBytes(ctx, apiURL, 12*time.Second)
	if err != nil {
		return nil, err
	}
	var rel GithubReleasePayload
	if err := json.Unmarshal(raw, &rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

func extractGitHubAssetDigestSHA256(a *GithubReleaseAsset) string {
	if a == nil {
		return ""
	}
	d := strings.ToLower(strings.TrimSpace(a.Digest))
	if strings.HasPrefix(d, "sha256:") {
		hexPart := strings.TrimPrefix(d, "sha256:")
		if sha256HexExactRe.MatchString(hexPart) {
			return hexPart
		}
	}
	return ""
}

func installNisooDesktop(ctx context.Context, item BootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (string, error) {
	update(10, "正在查询 Nisoo · 阿栖 最新版本…", "查询官方仓库 margetrp-hub/nisoo")
	rel, err := fetchLatestGitHubRelease(ctx, item.githubRepo)
	if err != nil {
		return "", fmt.Errorf("查询 Nisoo 版本信息失败: %w", err)
	}

	if BootstrapTargetOS != "windows" {
		_ = openBootstrapURL(textutil.FirstNonEmpty(rel.HTMLURL, item.OfficialURL))
		return "", fmt.Errorf("已打开 Nisoo 官方发布页，请下载对应系统版本后返回此处接入")
	}

	var targetAsset *GithubReleaseAsset
	var sumsAsset *GithubReleaseAsset
	wantArchKw := "win-x64"
	if BootstrapTargetArch == "arm64" {
		wantArchKw = "win-arm64"
	}

	for i := range rel.Assets {
		a := &rel.Assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if low == "sha256sums.txt" || low == "shasums256.txt" {
			sumsAsset = a
			continue
		}
		if strings.HasPrefix(low, "nisoo-") && strings.HasSuffix(low, "-standalone.exe") && strings.Contains(low, wantArchKw) {
			targetAsset = a
		}
	}
	if targetAsset == nil {
		for i := range rel.Assets {
			a := &rel.Assets[i]
			low := strings.ToLower(strings.TrimSpace(a.Name))
			if strings.HasPrefix(low, "nisoo-") && strings.HasSuffix(low, ".exe") && strings.Contains(low, "win") {
				targetAsset = a
				break
			}
		}
	}
	if targetAsset == nil {
		return "", fmt.Errorf("官方版本 (%s) 中未找到 Windows 程序包", rel.TagName)
	}
	if sumsAsset == nil {
		return "", fmt.Errorf("安全拦截：官方版本 (%s) 缺少 SHA256SUMS.txt 校验清单", rel.TagName)
	}

	update(20, "正在获取 SHA-256 校验清单…", "核验清单: "+sumsAsset.Name)
	rawSums, err := fetchBootstrapSmallBytes(ctx, sumsAsset.BrowserDownloadURL, 10*time.Second)
	if err != nil {
		return "", fmt.Errorf("下载 SHA256SUMS.txt 失败: %w", err)
	}
	expectedSHA, ok := parseSHA256FromChecksumText(string(rawSums), targetAsset.Name)
	if !ok {
		return "", fmt.Errorf("安全拦截：SHA256SUMS.txt 中未找到 %s 的 64 位 SHA-256 校验值", targetAsset.Name)
	}

	update(25, fmt.Sprintf("正在下载 Nisoo · 阿栖 %s…", rel.TagName), "下载文件: "+targetAsset.Name)
	tmpExe, err := downloadVerifiedArchiveToTemp(ctx, targetAsset.BrowserDownloadURL, expectedSHA, func(dlPct int) {
		update(25+(dlPct*60/100), fmt.Sprintf("正在下载 Nisoo · 阿栖 %s（%d%%）…", rel.TagName, dlPct), "")
	})
	if err != nil {
		return "", err
	}
	defer os.Remove(tmpExe)

	destDir := filepath.Join(managedAppsRoot(), "nisoo")
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	destExe := filepath.Join(destDir, "Nisoo.exe")
	stageExe := destExe + ".staging"
	_ = os.Remove(stageExe)
	if err := moveOrCopyFile(tmpExe, stageExe, 0o755); err != nil {
		return "", fmt.Errorf("写入 Nisoo.exe 失败: %w", err)
	}
	if err := os.Rename(stageExe, destExe); err != nil {
		_ = os.Remove(destExe)
		if err2 := os.Rename(stageExe, destExe); err2 != nil {
			_ = os.Remove(stageExe)
			return "", fmt.Errorf("保存 Nisoo.exe 失败（若 Nisoo 正在运行请先关闭后重试）: %w", err2)
		}
	}

	update(90, "正在创建桌面快捷方式…", "保存路径: "+destExe)
	_ = createAppDesktopShortcut(destExe, "Nisoo · 阿栖")
	return destExe, nil
}

func downloadNisooAndroidAPK(ctx context.Context, item BootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (string, error) {
	update(10, "正在查询 Nisoo Android 最新安装包…", "查询官方仓库 margetrp-hub/nisoo")
	rel, err := fetchLatestGitHubRelease(ctx, item.githubRepo)
	if err != nil {
		return "", fmt.Errorf("查询 Nisoo Android 版本失败: %w", err)
	}

	apkAsset := pickNisooAndroidAPKAsset(rel)
	if apkAsset == nil {
		return "", fmt.Errorf("官方版本 (%s) 中未找到 Android APK 安装包", rel.TagName)
	}
	var sumsAsset *GithubReleaseAsset
	for i := range rel.Assets {
		a := &rel.Assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if low == "sha256sums.txt" || low == "shasums256.txt" {
			sumsAsset = a
			break
		}
	}
	if sumsAsset == nil {
		return "", fmt.Errorf("安全拦截：官方版本 (%s) 缺少 SHA256SUMS.txt 校验清单", rel.TagName)
	}

	update(20, "正在获取 SHA-256 校验清单…", "核验清单: "+sumsAsset.Name)
	rawSums, err := fetchBootstrapSmallBytes(ctx, sumsAsset.BrowserDownloadURL, 10*time.Second)
	if err != nil {
		return "", fmt.Errorf("下载 SHA256SUMS.txt 失败: %w", err)
	}
	expectedSHA, ok := parseSHA256FromChecksumText(string(rawSums), apkAsset.Name)
	if !ok {
		return "", fmt.Errorf("安全拦截：SHA256SUMS.txt 中未找到 %s 的 64 位 SHA-256 校验值", apkAsset.Name)
	}

	update(25, fmt.Sprintf("正在下载 %s…", apkAsset.Name), "下载文件: "+apkAsset.Name)
	tmpAPK, err := downloadVerifiedArchiveToTemp(ctx, apkAsset.BrowserDownloadURL, expectedSHA, func(dlPct int) {
		update(25+(dlPct*65/100), fmt.Sprintf("正在下载 Nisoo Android APK（%d%%）…", dlPct), "")
	})
	if err != nil {
		return "", err
	}
	defer os.Remove(tmpAPK)

	wsDir, _ := ResolveUnifiedWorkspaceDir()
	if err := initUnifiedWorkspaceStructure(wsDir); err != nil {
		return "", err
	}
	dlDir := filepath.Join(wsDir, "downloads")
	destAPK := filepath.Join(dlDir, filepath.Base(apkAsset.Name))
	stageAPK := destAPK + ".staging"
	_ = os.Remove(stageAPK)
	if err := moveOrCopyFile(tmpAPK, stageAPK, 0o644); err != nil {
		return "", fmt.Errorf("保存 APK 文件失败: %w", err)
	}
	if err := os.Rename(stageAPK, destAPK); err != nil {
		_ = os.Remove(destAPK)
		if err2 := os.Rename(stageAPK, destAPK); err2 != nil {
			_ = os.Remove(stageAPK)
			return "", fmt.Errorf("写入 APK 文件失败: %w", err2)
		}
	}

	NisooMobileCacheMu.Lock()
	NisooMobileAPKURL = apkAsset.BrowserDownloadURL
	NisooMobileAPKName = apkAsset.Name
	NisooMobileCachedAt = time.Now()
	NisooMobileCacheMu.Unlock()

	update(96, "APK 校验通过并已存入工作区 downloads 目录", "保存位置: "+destAPK)
	return destAPK, nil
}

func moveOrCopyFile(src, dst string, perm os.FileMode) error {
	if err := os.Rename(src, dst); err == nil {
		_ = os.Chmod(dst, perm)
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, cpErr := io.Copy(out, in)
	clErr := out.Close()
	if cpErr != nil {
		return cpErr
	}
	return clErr
}

// installDesktopPkgOrRelease 优先走 WinGet/Homebrew 静默安装；回退 GitHub Release 时强制核验 64 位 SHA-256（无校验摘要绝不执行二进制，改为打开官方下载页并返回诚实的 GuidedOnly 状态）
func installDesktopPkgOrRelease(ctx context.Context, item BootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (BootstrapExecOutcome, error) {
	if existing := DetectBootstrapAppExecutable(item.AppID); existing != "" {
		update(90, item.Name+" 已安装，正在检查配置…", "检测到已有程序: "+existing)
		return BootstrapExecOutcome{ExePath: existing}, nil
	}

	if BootstrapTargetOS == "windows" && item.winGetID != "" {
		if wg := findWinGetBinary(); wg != "" {
			update(20, fmt.Sprintf("正在通过系统软件源安装 %s…", item.Name), "WinGet 安装 "+item.winGetID)
			if _, err := runBootstrapHiddenCmd(ctx, wg, []string{
				"install", "--id", item.winGetID, "-e", "--silent",
				"--accept-package-agreements", "--accept-source-agreements",
			}, nil); err == nil {
				if exe := DetectBootstrapAppExecutable(item.AppID); exe != "" {
					return BootstrapExecOutcome{ExePath: exe}, nil
				}
			}
		}
	} else if BootstrapTargetOS == "darwin" && item.brewCask != "" {
		if brew := findBrewBinary(); brew != "" {
			update(20, fmt.Sprintf("正在通过 Homebrew 安装 %s…", item.Name), "brew install --cask "+item.brewCask)
			if _, err := runBootstrapHiddenCmd(ctx, brew, []string{"install", "--cask", item.brewCask}, nil); err == nil {
				if exe := DetectBootstrapAppExecutable(item.AppID); exe != "" {
					return BootstrapExecOutcome{ExePath: exe}, nil
				}
			}
		}
	}

	if item.githubRepo != "" {
		update(35, fmt.Sprintf("正在查询 %s 官方版本校验信息…", item.Name), "查询 GitHub Release: "+item.githubRepo)
		if rel, err := fetchLatestGitHubRelease(ctx, item.githubRepo); err == nil {
			if asset, expectedSHA := resolveVerifiedDesktopReleaseInstaller(ctx, rel, item.preferAssetKw); asset != nil && expectedSHA != "" {
				update(45, fmt.Sprintf("正在下载并校验 %s 官方安装包…", item.Name), "下载: "+asset.Name)
				tmpPkg, dlErr := downloadVerifiedArchiveToTemp(ctx, asset.BrowserDownloadURL, expectedSHA, func(dlPct int) {
					update(45+(dlPct*40/100), fmt.Sprintf("正在下载 %s 安装包（%d%%）…", item.Name, dlPct), "")
				})
				if dlErr == nil {
					wsDir, _ := ResolveUnifiedWorkspaceDir()
					_ = initUnifiedWorkspaceStructure(wsDir)
					finalPkg := filepath.Join(wsDir, "downloads", filepath.Base(asset.Name))
					_ = os.Remove(finalPkg)
					_ = moveOrCopyFile(tmpPkg, finalPkg, 0o755)
					_ = os.Remove(tmpPkg)
					if !textutil.IsRunningUnderGoTest() {
						host.OpenSystemTarget(finalPkg)
					}
					if exe := DetectBootstrapAppExecutable(item.AppID); exe != "" {
						return BootstrapExecOutcome{ExePath: exe, SavedPath: finalPkg}, nil
					}
					note := fmt.Sprintf("已校验 SHA-256 并打开 %s 安装向导（文件保存在 %s），安装完成后点击写入配置即可", item.Name, finalPkg)
					update(96, note, "安装程序路径: "+finalPkg)
					return BootstrapExecOutcome{
						SavedPath:  finalPkg,
						GuidedOnly: true,
						GuideNote:  note,
					}, nil
				}
			}
		}
	}

	if item.OfficialURL != "" {
		_ = openBootstrapURL(item.OfficialURL)
		note := fmt.Sprintf("已打开 %s 官方下载页面，完成安装后返回此处即可写入配置", item.Name)
		update(95, note, "官方下载页: "+item.OfficialURL)
		return BootstrapExecOutcome{
			GuidedOnly: true,
			GuideNote:  note,
		}, nil
	}
	return BootstrapExecOutcome{}, fmt.Errorf("未找到可用的 %s 官方安装源", item.Name)
}

// resolveVerifiedDesktopReleaseInstaller 仅返回同时具备官方 64 位 SHA-256 摘要（GitHub asset.digest 或同版本校验文件）的安装包
func resolveVerifiedDesktopReleaseInstaller(ctx context.Context, rel *GithubReleasePayload, preferKw string) (*GithubReleaseAsset, string) {
	if rel == nil {
		return nil, ""
	}
	var wantExts []string
	var archHints []string
	switch BootstrapTargetOS {
	case "windows":
		wantExts = []string{".exe", ".msi"}
		if BootstrapTargetArch == "arm64" {
			archHints = []string{"arm64"}
		} else {
			archHints = []string{"x64", "amd64", "win"}
		}
	case "darwin":
		wantExts = []string{".dmg", ".pkg"}
		if BootstrapTargetArch == "arm64" {
			archHints = []string{"arm64", "aarch64", "universal"}
		} else {
			archHints = []string{"x64", "intel", "universal"}
		}
	default:
		wantExts = []string{".appimage", ".deb"}
		archHints = []string{"x86_64", "amd64"}
	}

	kw := strings.ToLower(strings.TrimSpace(preferKw))
	matchAsset := func(requirePreferKw bool) *GithubReleaseAsset {
		for _, hint := range archHints {
			for i := range rel.Assets {
				a := &rel.Assets[i]
				low := strings.ToLower(a.Name)
				if strings.Contains(low, "blockmap") {
					continue
				}
				if requirePreferKw && kw != "" && !strings.Contains(low, kw) {
					continue
				}
				for _, ext := range wantExts {
					if strings.HasSuffix(low, ext) && strings.Contains(low, hint) {
						return a
					}
				}
			}
		}
		return nil
	}

	picked := matchAsset(true)
	if picked == nil {
		picked = matchAsset(false)
	}
	if picked == nil {
		for i := range rel.Assets {
			a := &rel.Assets[i]
			low := strings.ToLower(a.Name)
			if strings.Contains(low, "blockmap") {
				continue
			}
			for _, ext := range wantExts {
				if strings.HasSuffix(low, ext) {
					picked = a
					break
				}
			}
			if picked != nil {
				break
			}
		}
	}
	if picked == nil {
		return nil, ""
	}

	// 1. 优先读取 GitHub Releases 原生返回的 sha256:<64hex> 摘要
	if digestHex := extractGitHubAssetDigestSHA256(picked); digestHex != "" {
		return picked, digestHex
	}

	// 2. 尝试读取同版本附带的 SHA256SUMS.txt / SHASUMS256.txt / <name>.sha256
	wantSidecar := strings.ToLower(picked.Name + ".sha256")
	for i := range rel.Assets {
		a := &rel.Assets[i]
		low := strings.ToLower(strings.TrimSpace(a.Name))
		if low == "sha256sums.txt" || low == "shasums256.txt" || low == "sha256sums" || low == wantSidecar {
			rawSums, err := fetchBootstrapSmallBytes(ctx, a.BrowserDownloadURL, 8*time.Second)
			if err != nil {
				continue
			}
			if shaHex, ok := parseSHA256FromChecksumText(string(rawSums), picked.Name); ok {
				return picked, shaHex
			}
		}
	}

	// 无可信 SHA-256 时严格拒绝自动下载执行
	return nil, ""
}

func installAntigravityDesktop(ctx context.Context, item BootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (BootstrapExecOutcome, error) {
	if exe := DetectBootstrapAppExecutable("antigravity"); exe != "" {
		update(50, "已检测到 Antigravity，正在检查界面语言与主题配置…", "安装位置: "+exe)
		if !textutil.IsRunningUnderGoTest() && !host.ThemeInstalled() {
			host.RunThemeInstall()
		}
		return BootstrapExecOutcome{ExePath: exe}, nil
	}
	return installDesktopPkgOrRelease(ctx, item, update)
}

func bootstrapNpmRegistries() []string {
	if len(BootstrapNpmRegistriesOverride) > 0 {
		return append([]string{}, BootstrapNpmRegistriesOverride...)
	}
	return []string{
		"https://registry.npmjs.org",
		"https://registry.npmmirror.com",
	}
}

func pickFastestNpmRegistry(ctx context.Context) (fastest string, fallback string) {
	regs := bootstrapNpmRegistries()
	if len(regs) == 0 {
		return "https://registry.npmmirror.com", "https://registry.npmjs.org"
	}
	if len(regs) == 1 {
		return regs[0], regs[0]
	}

	raceCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	winCh := make(chan string, len(regs))
	for _, reg := range regs {
		rURL := strings.TrimRight(reg, "/")
		go func(base string) {
			pingURL := base + "/-/ping"
			if _, err := ValidateBootstrapHTTPSURL(pingURL); err != nil {
				return
			}
			req, err := http.NewRequestWithContext(raceCtx, http.MethodGet, pingURL, nil)
			if err != nil {
				return
			}
			resp, err := newBootstrapHTTPClient(2500 * time.Millisecond).Do(req)
			if err != nil {
				return
			}
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				select {
				case winCh <- base:
				default:
				}
			}
		}(rURL)
	}

	select {
	case winner := <-winCh:
		alt := regs[0]
		if strings.TrimRight(alt, "/") == winner && len(regs) > 1 {
			alt = regs[1]
		}
		return winner, strings.TrimRight(alt, "/")
	case <-raceCtx.Done():
		return strings.TrimRight(regs[len(regs)-1], "/"), strings.TrimRight(regs[0], "/")
	}
}

func installNpmCodingAgent(ctx context.Context, item BootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (string, error) {
	if item.npmPackage == "" {
		return "", fmt.Errorf("未配置 NPM 包白名单")
	}
	update(8, "正在检查 Node.js 运行时…", "检查 node 与 npm")
	if err := ensurePortableNodeAndNpm(ctx, func(subPct int, stage, logLine string) {
		mapped := 8 + (subPct * 40 / 100)
		update(mapped, stage, logLine)
	}); err != nil {
		return "", err
	}

	npmBin, _, _, ok := resolveUsableNpmBinary()
	if !ok {
		return "", fmt.Errorf("未能定位可用的 npm 安装器")
	}
	prefixDir := managedNpmGlobalDir()
	if err := os.MkdirAll(prefixDir, 0o755); err != nil {
		return "", err
	}

	update(52, "正在选择响应较快的软件镜像源…", "检测 NPM 官方源与镜像源延迟")
	primaryReg, backupReg := pickFastestNpmRegistry(ctx)

	runInstallWithReg := func(reg string) (string, error) {
		args := []string{
			"install", "-g", item.npmPackage,
			"--prefix", prefixDir,
			"--registry", reg,
			"--no-fund", "--no-audit", "--loglevel", "error",
		}
		return runBootstrapHiddenCmd(ctx, npmBin, args, nil)
	}

	update(60, fmt.Sprintf("正在安装 %s…", item.Name), fmt.Sprintf("npm install -g %s (源: %s)", item.npmPackage, primaryReg))
	out, err := runInstallWithReg(primaryReg)
	if err != nil && ctx.Err() == nil && backupReg != "" && backupReg != primaryReg {
		update(72, fmt.Sprintf("主下载源连接异常，切换备用源重试安装 %s…", item.Name), "切换备用源: "+backupReg)
		out, err = runInstallWithReg(backupReg)
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		tail := strings.TrimSpace(out)
		if len(tail) > 260 {
			tail = tail[len(tail)-260:]
		}
		return "", fmt.Errorf("NPM 安装 %s 未成功: %v %s", item.Name, err, tail)
	}

	_ = ensureManagedDirsInPath(ManagedPortableNodeBinDir(), ManagedNpmGlobalBinDir())
	exe := DetectBootstrapAppExecutable(item.AppID)
	update(92, item.Name+" 安装完成", "可执行文件位置: "+textutil.FirstNonEmpty(exe, ManagedNpmGlobalBinDir()))
	return exe, nil
}

func installMagpieClient(ctx context.Context, item BootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (BootstrapExecOutcome, error) {
	if exe := DetectBootstrapAppExecutable("magpie"); exe != "" {
		return BootstrapExecOutcome{ExePath: exe}, nil
	}
	if BootstrapTargetOS == "darwin" {
		if brew := findBrewBinary(); brew != "" {
			update(30, "正在通过 Homebrew 安装 Magpie…", "brew install --cask magpie")
			if _, err := runBootstrapHiddenCmd(ctx, brew, []string{"install", "--cask", "magpie"}, nil); err == nil {
				if exe := DetectBootstrapAppExecutable("magpie"); exe != "" {
					return BootstrapExecOutcome{ExePath: exe}, nil
				}
			}
		}
	}
	_ = openBootstrapURL(item.OfficialURL)
	note := "已打开 Magpie 官方网站，完成安装后返回此处即可接入"
	update(95, note, "打开: "+item.OfficialURL)
	return BootstrapExecOutcome{
		GuidedOnly: true,
		GuideNote:  note,
	}, nil
}

func installRooCodeExtension(ctx context.Context, item BootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (BootstrapExecOutcome, error) {
	if existing := DetectBootstrapAppExecutable("roo-code"); existing != "" {
		update(90, "已检测到 Roo Code / Cline 扩展，正在检查接口配置…", "宿主编辑器: "+existing)
		return BootstrapExecOutcome{ExePath: existing}, nil
	}

	ideCLIs := findIDEExtensionCLIs()
	if len(ideCLIs) > 0 {
		var installedCount int
		var lastErr error
		for idx, cliBin := range ideCLIs {
			pct := 25 + idx*30
			update(pct, fmt.Sprintf("正在向本地编辑器安装 Roo Code 扩展 (%d/%d)…", idx+1, len(ideCLIs)), "执行 --install-extension rooveterinaryinc.roo-cline: "+cliBin)
			if _, err := runBootstrapHiddenCmd(ctx, cliBin, []string{"--install-extension", "rooveterinaryinc.roo-cline", "--force"}, nil); err != nil {
				if ctx.Err() != nil {
					return BootstrapExecOutcome{}, ctx.Err()
				}
				lastErr = err
				continue
			}
			installedCount++
		}
		if installedCount > 0 {
			hostExe := textutil.FirstNonEmpty(DetectBootstrapAppExecutable("cursor"), DetectBootstrapAppExecutable("vscode"))
			update(92, "Roo Code 扩展安装完成", "已安装至本地编辑器")
			return BootstrapExecOutcome{ExePath: hostExe}, nil
		}
		if lastErr != nil {
			_ = openBootstrapURL(item.OfficialURL)
			note := fmt.Sprintf("自动安装扩展未成功（%v），已打开 Roo Code 官方页面查看手动安装说明", lastErr)
			update(95, note, item.OfficialURL)
			return BootstrapExecOutcome{GuidedOnly: true, GuideNote: note}, nil
		}
	}

	_ = openBootstrapURL(item.OfficialURL)
	note := "未检测到本地 VS Code 或 Cursor 命令行工具，已打开 Roo Code 官方页面（也可先安装 VS Code 或 Cursor 后重试）"
	update(95, note, "打开: "+item.OfficialURL)
	return BootstrapExecOutcome{
		GuidedOnly: true,
		GuideNote:  note,
	}, nil
}

func findPythonToolManagerBinary(toolName string) string {
	var cands []string
	if lp, err := bootstrapLookPath(toolName); err == nil && lp != "" {
		cands = append(cands, lp)
	}
	h := host.HomeDir()
	if BootstrapTargetOS == "windows" {
		cands = append(cands,
			filepath.Join(h, ".local", "bin", toolName+".exe"),
			filepath.Join(h, ".cargo", "bin", toolName+".exe"),
			filepath.Join(host.AppDataDir(), "Python", "Scripts", toolName+".exe"),
		)
	} else {
		cands = append(cands,
			filepath.Join(h, ".local", "bin", toolName),
			filepath.Join(h, ".cargo", "bin", toolName),
			"/opt/homebrew/bin/"+toolName,
			"/usr/local/bin/"+toolName,
		)
	}
	for _, c := range cands {
		if c != "" && fsutil.Exists(c) {
			return c
		}
	}
	return ""
}

func installPythonToolOrGuide(ctx context.Context, item BootstrapAppCatalogItem, update func(pct int, stage, logLine string)) (BootstrapExecOutcome, error) {
	if existing := DetectBootstrapAppExecutable(item.AppID); existing != "" {
		update(90, item.Name+" 已安装，正在检查配置…", "可执行文件: "+existing)
		return BootstrapExecOutcome{ExePath: existing}, nil
	}
	if item.pyPackage == "" {
		return BootstrapExecOutcome{}, fmt.Errorf("未配置 Python 工具包白名单")
	}

	if uvBin := findPythonToolManagerBinary("uv"); uvBin != "" {
		update(25, fmt.Sprintf("正在通过 uv 安装 %s…", item.Name), fmt.Sprintf("uv tool install %s", item.pyPackage))
		if _, err := runBootstrapHiddenCmd(ctx, uvBin, []string{"tool", "install", "--upgrade", item.pyPackage}, nil); err == nil {
			_ = ensureManagedDirsInPath(filepath.Join(host.HomeDir(), ".local", "bin"))
			if exe := DetectBootstrapAppExecutable(item.AppID); exe != "" {
				update(92, item.Name+" 安装完成", "可执行文件: "+exe)
				return BootstrapExecOutcome{ExePath: exe}, nil
			}
		} else if ctx.Err() != nil {
			return BootstrapExecOutcome{}, ctx.Err()
		}
	}

	if pipxBin := findPythonToolManagerBinary("pipx"); pipxBin != "" {
		update(45, fmt.Sprintf("正在通过 pipx 安装 %s…", item.Name), fmt.Sprintf("pipx install %s", item.pyPackage))
		if _, err := runBootstrapHiddenCmd(ctx, pipxBin, []string{"install", item.pyPackage}, nil); err == nil {
			_ = ensureManagedDirsInPath(filepath.Join(host.HomeDir(), ".local", "bin"))
			if exe := DetectBootstrapAppExecutable(item.AppID); exe != "" {
				update(92, item.Name+" 安装完成", "可执行文件: "+exe)
				return BootstrapExecOutcome{ExePath: exe}, nil
			}
		} else if ctx.Err() != nil {
			return BootstrapExecOutcome{}, ctx.Err()
		}
	}

	_ = openBootstrapURL(item.OfficialURL)
	note := fmt.Sprintf("未检测到本地 uv 或 pipx 环境，已打开 %s 官方网站查看安装指南", item.Name)
	update(95, note, "官方地址: "+item.OfficialURL)
	return BootstrapExecOutcome{
		GuidedOnly: true,
		GuideNote:  note,
	}, nil
}

func AutoConfigureInstalledApp(appID string) error {
	norm := strings.ToLower(strings.TrimSpace(appID))
	switch norm {
	case "cursor":
		return fmt.Errorf("Cursor 安装完成：可在 Cursor -> Settings -> Models 中填入接口地址与密钥，或安装 Roo Code 扩展")
	case "vscode":
		return fmt.Errorf("VS Code 安装完成：可继续安装 Roo Code / Cline 扩展以接入自定义网关接口")
	case "claude-desktop":
		return fmt.Errorf("Claude 桌面版安装完成：登录或在设置中配置本地工具即可使用")
	case "opencode-desktop":
		norm = "opencode"
	case "codex-desktop":
		norm = "codex"
	}

	BootstrapHookMu.RLock()
	hook := BootstrapConfigurePlatformHook
	BootstrapHookMu.RUnlock()
	if hook != nil {
		if err := hook(norm); err != nil {
			return err
		}
		if !textutil.IsRunningUnderGoTest() {
			host.SaveSettings()
		}
		return nil
	}
	if _, ok := platforms.FindPlatformMeta(norm); ok {
		if err := platforms.ConfigureSinglePlatformDefault(norm); err != nil {
			return err
		}
		host.SaveSettings()
		return nil
	}
	return fmt.Errorf("该软件暂不支持自动改写配置文件，请在软件设置中填入接口信息")
}
