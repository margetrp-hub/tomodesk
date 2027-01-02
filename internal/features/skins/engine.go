package skins

import (
	"encoding/json"
	"fmt"
	"github.com/ohlao/tomodesk/internal/core/clientpaths"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/features/platforms"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ---------- 10. 目标状态采集、应用与 100% 无损还原引擎 ----------

type skinTargetStatus struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Layer        string   `json:"layer"`        // "native" | "electron" | "prompt"
	Group        string   `json:"group"`        // "desktop" | "cli"
	Capabilities []string `json:"capabilities"` // ["theme","wallpaper","splash","editor","terminal","sound"]
	Installed    bool     `json:"installed"`
	Applied      bool     `json:"applied"`
	HasBackup    bool     `json:"hasBackup"`
	CurrentTheme string   `json:"currentTheme"`
	ConfigPath   string   `json:"configPath,omitempty"`
	SafeToInject bool     `json:"safeToInject"`
	Note         string   `json:"note"`
	// 按端 DIY 方法说明书（methods.go 下发，前端只渲染）
	Category      string           `json:"category,omitempty"` // chat|graphic|cli|host-editor|host-terminal
	Support       string           `json:"support,omitempty"`  // full|partial|manual|guide
	Methods       []skinMethodMeta `json:"methods,omitempty"`
	PendingManual bool             `json:"pendingManual,omitempty"` // 已生成待手动一步（如 Cherry 粘贴），不算已装
}

func AgThemeUserConfigPath() string {
	return filepath.Join(host.HomeDir(), ".gemini", "antigravity", "theme-patch", "user", "config.json")
}

func agThemeUserCustomCSSPath() string {
	return filepath.Join(host.HomeDir(), ".gemini", "antigravity", "theme-patch", "user", "custom.css")
}

func normalizeSkinTargetID(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "antigravity", "ag":
		return "antigravity"
	case "cursor", "cursor-ide":
		return "cursor"
	case "vscode", "code", "vs-code":
		return "vscode"
	case "cherry", "cherry-studio", "cherrystudio":
		return "cherry"
	case "nisoo", "aqi":
		return "nisoo"
	case "opencode":
		return "opencode"
	case "claude", "claude-code":
		return "claude"
	case "codex":
		return "codex"
	case "gemini", "gemini-cli":
		return "gemini"
	case "pi":
		return "pi"
	case "windows-terminal", "wt", "windowsterminal", "terminal":
		return "windows-terminal"
	case "opencode-electron", "opencode-desktop":
		return "opencode-electron"
	case "codex-electron", "codex-desktop":
		return "codex-electron"
	case "powershell", "pwsh", "ps1", "prompt-powershell":
		return "powershell"
	case "starship", "prompt-starship":
		return "starship"
	case "oh-my-posh", "omp", "ohmyposh", "prompt-oh-my-posh":
		return "oh-my-posh"
	case "prompt":
		return "prompt"
	case "zed":
		return "zed"
	case "qwen", "qwen-code":
		return "qwen"
	case "kimi", "kimi-code":
		return "kimi"
	case "chatbox":
		return "chatbox"
	case "roo-code", "roo", "cline", "roo-cline":
		return "roo-code"
	case "openclaw":
		return "openclaw"
	case "droid", "factory-droid":
		return "droid"
	case "codebuddy", "codebuddy-cli":
		return "codebuddy"
	case "aider":
		return "aider"
	case "dsh", "dsh-next":
		return "dsh"
	case "magpie":
		return "magpie"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

var allClientSkinTargetIDs = []string{
	"antigravity",
	"cursor",
	"vscode",
	"windows-terminal",
	"cherry",
	"nisoo",
	"opencode",
	"claude",
	"codex",
	"gemini",
	"pi",
	"zed",
	"qwen",
	"kimi",
	"opencode-electron",
	"codex-electron",
}

var allCanonicalSkinTargetIDs = []string{
	"antigravity",
	"cursor",
	"vscode",
	"windows-terminal",
	"cherry",
	"nisoo",
	"opencode",
	"claude",
	"codex",
	"gemini",
	"pi",
	"zed",
	"qwen",
	"kimi",
	"opencode-electron",
	"codex-electron",
	"powershell",
	"starship",
	"oh-my-posh",
}

func HasCanonicalAppliedScope(m map[string]bool) bool {
	for _, sc := range skinCanonicalScopes {
		if m[sc] {
			return true
		}
	}
	return false
}

func CollectSkinsTargetsState() []skinTargetStatus {
	mf := LoadSkinBackupManifest()
	out := make([]skinTargetStatus, 0, len(allClientSkinTargetIDs))

	// 1. Antigravity (Native + Official Theme Plugin)
	{
		p := AgThemeUserConfigPath()
		pluginTheme := filepath.Join(AgNativeThemePluginDir(), "themes", "ohlao-craft-active.json")
		inst := host.ResolveAGDir() != "" || host.ThemeInstalled() || fsutil.Exists(filepath.Dir(p)) || fsutil.Exists(p) || fsutil.Exists(pluginTheme)
		raw := fsutil.ReadFileString(p)
		skinVal, hasSkin := SkinJSONCGetStringField(raw, "skin")
		themeVal, _ := SkinJSONCGetStringField(raw, "theme")
		presetVal, _ := SkinJSONCGetStringField(raw, "preset")
		darkVal, _ := SkinJSONCGetStringField(raw, "darkPreset")
		cur := FirstNonEmptyStr(themeVal, presetVal, darkVal)
		if hasSkin && skinVal != "" {
			cur = skinVal + " (" + FirstNonEmptyStr(themeVal, presetVal, darkVal) + ")"
		}
		rec, hasRec := mf.Records["antigravity"]
		applied := (hasSkin && skinVal != "") || fsutil.Exists(pluginTheme) || (hasRec && HasCanonicalAppliedScope(rec.AppliedScopes))
		note := "写入原生主题插件 ohlao-craft-themes（在 Antigravity「设置 → 外观 → 预设」选择生效）"
		if !host.ThemeInstalled() && !fsutil.Exists(p) && !fsutil.Exists(pluginTheme) {
			note = "支持原生 .agtheme 插件（在 Antigravity「设置 → 外观 → 预设」选择生效）"
		}
		grp, caps := targetCapabilitiesAndGroup("antigravity")
		out = append(out, skinTargetStatus{
			ID:           "antigravity",
			Name:         "Antigravity",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      applied,
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         note,
		})
	}

	// 2. Cursor (Native Settings)
	out = append(out, collectVSCodeLikeTargetStatus("cursor", "Cursor", mf))

	// 3. VS Code (Native Settings)
	out = append(out, collectVSCodeLikeTargetStatus("vscode", "VS Code", mf))

	// 4. Windows Terminal (Native 16-Color Scheme + Wallpaper/CRT/Acrylic)
	{
		wtPath := detectWindowsTerminalSettingsPath()
		rec, hasRec := mf.Records["windows-terminal"]
		inst := wtPath != "" && (fsutil.Exists(wtPath) || fsutil.Exists(filepath.Dir(wtPath)))
		if runtime.GOOS == "windows" || inst || hasRec {
			wtRaw := fsutil.ReadFileString(wtPath)
			cur, _ := extractWindowsTerminalColorScheme(wtRaw)
			applied := strings.HasPrefix(cur, "OHLAO Craft - ") || (hasRec && len(rec.AppliedScopes) > 0)
			grp, caps := targetCapabilitiesAndGroup("windows-terminal")
			out = append(out, skinTargetStatus{
				ID:           "windows-terminal",
				Name:         "Windows Terminal",
				Layer:        "native",
				Group:        grp,
				Capabilities: caps,
				Installed:    inst,
				Applied:      applied,
				HasBackup:    hasRec || (wtPath != "" && clientpaths.HasBackup(wtPath)),
				CurrentTheme: cur,
				ConfigPath:   wtPath,
				SafeToInject: true,
				Note:         "保注释合并 16 色方案、高清背景图、亚克力与复古 CRT 特效（含无损还原）",
			})
		}
	}

	// 5. Cherry Studio (Desktop CSS)
	out = append(out, collectCherryTargetStatus(mf))

	// 6. Nisoo (Desktop Appearance JSON)
	out = append(out, collectNisooTargetStatus(mf))

	// 7. OpenCode (Native CLI)
	{
		p := clientpaths.OpenCodeConfigPath()
		inst := platforms.DetectPlatformInstalled("opencode") || fsutil.Exists(filepath.Dir(p)) || fsutil.Exists(p)
		cur, _ := SkinJSONCGetStringField(fsutil.ReadFileString(p), "theme")
		_, hasRec := mf.Records["opencode"]
		grp, caps := targetCapabilitiesAndGroup("opencode")
		out = append(out, skinTargetStatus{
			ID:           "opencode",
			Name:         "OpenCode",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      strings.HasPrefix(cur, "ohlao-"),
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         "官方 themes/ohlao-<pack>.json (24-bit + 字体定制) + 保注释更新",
		})
	}

	// 8. Claude Code (Native CLI)
	{
		p := clientpaths.ClaudeSettingsPath()
		inst := platforms.DetectPlatformInstalled("claude") || fsutil.Exists(filepath.Dir(p)) || fsutil.Exists(p)
		raw := fsutil.ReadFileString(p)
		cur, _ := SkinJSONCGetStringField(raw, "theme")
		metaRaw, hasMeta := skinJSONCGetRawField(raw, "ohlaoSkin")
		applied := false
		if hasMeta {
			var meta map[string]any
			if json.Unmarshal([]byte(skinNormalizeJSONCToJSON(metaRaw)), &meta) == nil && len(meta) > 0 {
				applied = true
				if pid, _ := meta["packId"].(string); pid != "" {
					cur = fmt.Sprintf("%s (ohlao-%s)", FirstNonEmptyStr(cur, "auto"), pid)
				}
			}
		}
		_, hasRec := mf.Records["claude"]
		grp, caps := targetCapabilitiesAndGroup("claude")
		out = append(out, skinTargetStatus{
			ID:           "claude",
			Name:         "Claude Code",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      applied,
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         "仅深/浅模式真生效；状态栏/提示音/开屏为名义支持（只写 ohlaoSkin 元数据，无人消费）",
		})
	}

	// 9. Codex (Native CLI)
	{
		dir := clientpaths.CodexHomeDir()
		p := filepath.Join(dir, "config.toml")
		inst := platforms.DetectPlatformInstalled("codex") || fsutil.Exists(dir) || fsutil.Exists(p)
		cur, _ := skinExtractCodexTUITheme(fsutil.ReadFileString(p))
		_, hasRec := mf.Records["codex"]
		note := "保注释更新 $CODEX_HOME/config.toml [tui] + 生成 .tmTheme 配色包"
		if skinIsCodexGlobalStateLocked(dir) {
			note += "（检测到全局状态锁/MSIX 保护，已自动跳过 .codex-global-state.json）"
		}
		grp, caps := targetCapabilitiesAndGroup("codex")
		out = append(out, skinTargetStatus{
			ID:           "codex",
			Name:         "Codex",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      strings.HasPrefix(cur, "ohlao-"),
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         note,
		})
	}

	// 10. Gemini CLI (Native CLI)
	{
		p := filepath.Join(clientpaths.GeminiDir(), "settings.json")
		inst := platforms.DetectPlatformInstalled("gemini") || fsutil.Exists(clientpaths.GeminiDir()) || fsutil.Exists(p)
		raw := fsutil.ReadFileString(p)
		cur, _ := SkinJSONCGetStringField(raw, "theme")
		if cur == "" {
			if uiRaw, ok := skinJSONCGetRawField(raw, "ui"); ok {
				cur, _ = SkinJSONCGetStringField(uiRaw, "theme")
			}
		}
		_, hasRec := mf.Records["gemini"]
		grp, caps := targetCapabilitiesAndGroup("gemini")
		out = append(out, skinTargetStatus{
			ID:           "gemini",
			Name:         "Gemini CLI",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      strings.HasPrefix(cur, "ohlao-"),
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         "无损更新 ~/.gemini/settings.json theme 与 ui.customThemes",
		})
	}

	// 11. Pi Coding Agent (Native CLI)
	{
		dir := clientpaths.PiAgentDir()
		p := filepath.Join(dir, "settings.json")
		inst := platforms.DetectPlatformInstalled("pi") || fsutil.Exists(dir) || fsutil.Exists(p)
		raw := fsutil.ReadFileString(p)
		cur, _ := SkinJSONCGetStringField(raw, "theme")
		_, hasFont := SkinJSONCGetStringField(raw, "ohlaoFontFamily")
		_, hasRec := mf.Records["pi"]
		grp, caps := targetCapabilitiesAndGroup("pi")
		out = append(out, skinTargetStatus{
			ID:           "pi",
			Name:         "Pi",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      strings.HasPrefix(cur, "ohlao-") || hasFont,
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         "生成 ~/.pi/agent/themes/ohlao-<pack>.json (24-bit) 并无损更新 settings.json",
		})
	}

	// 12. OpenCode Desktop (Electron Layer)
	{
		pr := SkinProbeElectronTarget("opencode-electron")
		_, hasRec := mf.Records["opencode-electron"]
		if pr.Installed || hasRec {
			grp, caps := targetCapabilitiesAndGroup("opencode-electron")
			out = append(out, skinTargetStatus{
				ID:           "opencode-electron",
				Name:         "OpenCode Desktop 壳",
				Layer:        "electron",
				Group:        grp,
				Capabilities: caps,
				Installed:    pr.Installed,
				Applied:      pr.Applied,
				HasBackup:    hasRec || (pr.TargetFile != "" && clientpaths.HasBackup(pr.TargetFile)),
				CurrentTheme: pr.CurrentTheme,
				ConfigPath:   FirstNonEmptyStr(pr.TargetFile, pr.ResourcesDir),
				SafeToInject: pr.SafeToInject,
				Note:         pr.Note,
			})
		}
	}

	// 14. Codex Desktop (Electron Layer — 展示 MSIX / CodeSignature 安全门禁)
	{
		pr := SkinProbeElectronTarget("codex-electron")
		if pr.Installed {
			_, hasRec := mf.Records["codex-electron"]
			grp, caps := targetCapabilitiesAndGroup("codex-electron")
			out = append(out, skinTargetStatus{
				ID:           "codex-electron",
				Name:         "Codex Desktop 壳",
				Layer:        "electron",
				Group:        grp,
				Capabilities: caps,
				Installed:    pr.Installed,
				Applied:      pr.Applied,
				HasBackup:    hasRec || (pr.TargetFile != "" && clientpaths.HasBackup(pr.TargetFile)),
				CurrentTheme: pr.CurrentTheme,
				ConfigPath:   FirstNonEmptyStr(pr.TargetFile, pr.ResourcesDir),
				SafeToInject: pr.SafeToInject,
				Note:         pr.Note,
			})
		}
	}

	// 15. Zed / Qwen Code / Kimi Code（官方主题接口）
	out = append(out, collectZedTargetStatus(mf))
	out = append(out, collectQwenTargetStatus(mf))
	out = append(out, collectKimiTargetStatus(mf))

	// 16. 说明卡端：19 端里暂无真 DIY 的端也要出现在端卡墙上说明原因，
	// 而不是消失（消失正是此前「乱」的一部分）。
	out = append(out, collectGuideOnlyTargetStatuses()...)

	for i := range out {
		attachSkinTargetMeta(&out[i])
	}
	return out
}

func FirstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func skinIsCodexGlobalStateLocked(codexDir string) bool {
	gsPath := filepath.Join(codexDir, ".codex-global-state.json")
	if !fsutil.Exists(gsPath) {
		return false
	}
	for _, lockName := range []string{".codex-global-state.json.lock", ".lock", "codex.lock"} {
		if fsutil.Exists(filepath.Join(codexDir, lockName)) {
			return true
		}
	}
	if matches, _ := filepath.Glob(filepath.Join(codexDir, "*.lock")); len(matches) > 0 {
		return true
	}
	if lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); lad != "" {
		if fsutil.Exists(filepath.Join(lad, "Microsoft", "WindowsApps", "Codex.exe")) {
			return true
		}
	}
	f, err := os.OpenFile(gsPath, os.O_RDWR, 0)
	if err != nil {
		return true
	}
	_ = f.Close()
	return false
}

func buildSkinsStateMap() map[string]any {
	st := LoadSkinPersistedState()
	diy := LoadSkinDIYConfig()

	activeWP := ""
	if st.AppliedScopes["wallpaper"] {
		if st.ActiveWallpaperID != "" {
			activeWP = st.ActiveWallpaperID
		} else if diy.WallpaperPreset != "" && diy.WallpaperPreset != "custom" {
			activeWP = diy.WallpaperPreset
		} else if diy.WallpaperURL != "" {
			activeWP = "custom"
		}
	}

	activeSplash := ""
	if st.AppliedScopes["splash"] && diy.SplashEnabled {
		activeSplash = FirstNonEmptyStr(st.ActiveSplashID, diy.SplashPreset)
	}

	suites := BuiltinCraftSuites()
	for i := range suites {
		suites[i].Installed = (st.ActiveSuiteID != "" && suites[i].ID == st.ActiveSuiteID)
	}
	wallpapers := BuiltinWallpaperPresets()
	for i := range wallpapers {
		wallpapers[i].Installed = (activeWP != "" && wallpapers[i].ID == activeWP && st.AppliedScopes["wallpaper"])
	}

	cherryPath := cherryCraftCSSPath()
	cherrySnippet := fsutil.ReadFileString(cherryPath)

	installedWS := st.InstalledWorkshopIDs
	if installedWS == nil {
		installedWS = []string{}
	}
	if diy.InstalledWorkshopID != "" {
		installedWS = AppendUniqueString(installedWS, diy.InstalledWorkshopID)
	}

	// Build effective installed lists: Core built-ins + Workshop-installed + active legacy choice (seamless migration)
	installedPackIDs := append([]string(nil), CoreBuiltinSkinPackIDs...)
	for _, pid := range st.InstalledSkinPackIDs {
		if _, ok := FindCraftSkinPack(pid); ok {
			installedPackIDs = AppendUniqueString(installedPackIDs, pid)
		}
	}
	for _, activeCandidate := range []string{st.ActivePack, diy.PackID} {
		if activeCandidate != "" {
			if pk, ok := FindCraftSkinPack(activeCandidate); ok {
				installedPackIDs = AppendUniqueString(installedPackIDs, pk.ID)
			}
		}
	}

	installedWPIDs := append([]string(nil), CoreBuiltinWallpaperIDs...)
	for _, wid := range st.InstalledWallpaperIDs {
		if _, ok := findWallpaperPreset(wid); ok {
			installedWPIDs = AppendUniqueString(installedWPIDs, wid)
		}
	}
	for _, activeWPCand := range []string{activeWP, diy.WallpaperPreset} {
		if activeWPCand != "" && activeWPCand != "custom" {
			if wp, ok := findWallpaperPreset(activeWPCand); ok {
				installedWPIDs = AppendUniqueString(installedWPIDs, wp.ID)
			}
		}
	}

	installedMascotIDs := append([]string(nil), CoreBuiltinMascotIDs...)
	for _, mid := range st.InstalledMascotIDs {
		if _, ok := FindWorkshopMascotMeta(mid); ok || IsCoreBuiltinMascot(mid) {
			installedMascotIDs = AppendUniqueString(installedMascotIDs, mid)
		}
	}
	if curM := strings.ToLower(strings.TrimSpace(diy.MascotMember)); curM != "" {
		if _, ok := FindWorkshopMascotMeta(curM); ok {
			installedMascotIDs = AppendUniqueString(installedMascotIDs, curM)
		}
	}

	return map[string]any{
		"ok":                    true,
		"activePack":            st.ActivePack,
		"installedSuiteId":      st.ActiveSuiteID,
		"activeSuiteId":         st.ActiveSuiteID,
		"activeWallpaperId":     activeWP,
		"activeSplashId":        activeSplash,
		"activeSoundPack":       diy.SoundPack,
		"activePromptEngine":    diy.PromptEngine,
		"activeScopes":          st.AppliedScopes,
		"installedWorkshopIds":  installedWS,
		"corePackIds":           CoreBuiltinSkinPackIDs,
		"installedPackIds":      installedPackIDs,
		"coreWallpaperIds":      CoreBuiltinWallpaperIDs,
		"installedWallpaperIds": installedWPIDs,
		"coreSuiteIds":          CoreBuiltinSuiteIDs,
		"coreMascotIds":         CoreBuiltinMascotIDs,
		"installedMascotIds":    installedMascotIDs,
		"includeElectron":       st.IncludeElectron,
		"suites":                suites,
		"wallpapers":            wallpapers,
		"packs":                 CraftSkinPacks,
		"targets":               CollectSkinsTargetsState(),
		"promptEngines":         collectPromptEnginesState(),
		"squadHeroes":           squadHeroCatalog,
		"customMascots":         loadCustomMascotsFromAntigravity(),
		"cherryCssPath":         cherryPath,
		"cherryCssSnippet":      cherrySnippet,
		"diy":                   diy,
	}
}

func captureAntigravityOrigFieldsIfFirst(raw string, rec *skinBackupRecord) {
	if rec == nil || rec.LastWrittenSHA256 != "" {
		return
	}
	rec.OrigTheme, rec.OrigHadTheme = SkinJSONCGetStringField(raw, "theme")
	rec.OrigPreset, rec.OrigHadPreset = SkinJSONCGetStringField(raw, "preset")
	rec.OrigDarkPreset, rec.OrigHadDarkPreset = SkinJSONCGetStringField(raw, "darkPreset")
	rec.OrigSplashPreset, rec.OrigHadSplashPreset = SkinJSONCGetStringField(raw, "splashPreset")
	rec.OrigThemeVarsRaw, rec.OrigHadThemeVars = skinJSONCGetRawField(raw, "themeVars")
	rec.OrigDarkThemeVarsRaw, rec.OrigHadDarkThemeVars = skinJSONCGetRawField(raw, "darkThemeVars")
	rec.OrigSplashRaw, rec.OrigHadSplash = skinJSONCGetRawField(raw, "splash")
	_, rec.OrigHadEnabled = skinJSONCGetRawField(raw, "enabled")
	rec.OrigMascotMemberRaw, rec.OrigHadMascotMember = skinJSONCGetRawField(raw, "mascotMember")
	rec.OrigMascotQuickSwitchRaw, rec.OrigHadMascotQuickSwitch = skinJSONCGetRawField(raw, "mascotQuickSwitch")
	rec.OrigMascotHoverBarRaw, rec.OrigHadMascotHoverBar = skinJSONCGetRawField(raw, "mascotHoverBar")
	rec.OrigMascotBubbleRaw, rec.OrigHadMascotBubble = skinJSONCGetRawField(raw, "mascotBubble")
	rec.OrigMascotSizeRaw, rec.OrigHadMascotSize = skinJSONCGetRawField(raw, "mascotSize")
	if origModRaw, hasOrigMod := skinJSONCGetRawField(raw, "modules"); hasOrigMod && strings.TrimSpace(origModRaw) != "" {
		rec.OrigHadModules = true
		rec.OrigBootSplashRaw, rec.OrigHadBootSplash = skinJSONCGetRawField(origModRaw, "bootSplash")
		rec.OrigMascotPetRaw, rec.OrigHadMascotPet = skinJSONCGetRawField(origModRaw, "mascotPet")
	}
}

func applyMascotFieldsToAntigravityJSON(doc string, diy SkinDIYConfig) (string, error) {
	next := doc
	var err error
	if next, err = SkinJSONCSetField(next, "mascotMember", SanitizeSkinMascotMember(diy.MascotMember), "  "); err != nil {
		return "", err
	}
	if next, err = SkinJSONCSetField(next, "mascotQuickSwitch", diy.MascotQuickSwitch, "  "); err != nil {
		return "", err
	}
	if next, err = SkinJSONCSetField(next, "mascotHoverBar", diy.MascotHoverBar, "  "); err != nil {
		return "", err
	}
	if next, err = SkinJSONCSetField(next, "mascotBubble", diy.MascotBubble, "  "); err != nil {
		return "", err
	}
	if next, err = SkinJSONCSetField(next, "mascotSize", sanitizeSkinMascotSize(diy.MascotSize), "  "); err != nil {
		return "", err
	}
	modRaw, hasMod := skinJSONCGetRawField(next, "modules")
	if !hasMod || strings.TrimSpace(modRaw) == "" {
		modRaw = "{}"
	}
	nextMod, merr := SkinJSONCSetField(modRaw, "mascotPet", diy.MascotEnabled, "    ")
	if merr != nil {
		return "", merr
	}
	return skinJSONCSetRawField(next, "modules", nextMod, "  ")
}

// syncMascotPrefsToAntigravityLocked 当用户在面板单独保存看板娘偏好（未勾选 antigravity 主题重刷）时，精准无损同步 6 项看板娘配置到 user/config.json。
func syncMascotPrefsToAntigravityLocked(diy SkinDIYConfig) error {
	cfgPath := AgThemeUserConfigPath()
	raw := fsutil.ReadFileString(cfgPath)
	mf := LoadSkinBackupManifest()
	_, hadExistingRec := mf.Records["antigravity"]
	prevSHA := skinSHA256File(cfgPath)
	rec, berr := ensureSkinConfigBackup(&mf, "antigravity", cfgPath)
	if berr != nil {
		return berr
	}
	captureAntigravityOrigFieldsIfFirst(raw, &rec)
	wasCleanTracked := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)

	next := raw
	if _, hasEnabled := skinJSONCGetRawField(next, "enabled"); !hasEnabled {
		if updated, err := SkinJSONCSetField(next, "enabled", true, "  "); err == nil {
			next = updated
		}
	}
	next, err := applyMascotFieldsToAntigravityJSON(next, diy)
	if err != nil {
		return err
	}
	outBytes := []byte(next)
	if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
		return err
	}
	if wasCleanTracked {
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
	}
	ensureBackupFieldMaps(&rec)
	if hadExistingRec && len(rec.AppliedScopes) == 0 {
		_, caps := targetCapabilitiesAndGroup("antigravity")
		for _, c := range caps {
			rec.AppliedScopes[c] = true
		}
	}
	rec.AppliedScopes["mascot"] = true
	mf.Records["antigravity"] = rec
	return saveSkinBackupManifest(mf)
}

func applySkinToSingleTarget(basePack CraftSkinPack, diy SkinDIYConfig, targetID string, includeElectron bool, mf *skinBackupManifest) (applied bool, skippedReason string, err error) {
	return applySkinToSingleTargetWithScopes(basePack, diy, targetID, includeElectron, AllSkinScopeSet(), mf)
}

func applySkinToSingleTargetWithScopes(basePack CraftSkinPack, diy SkinDIYConfig, targetID string, includeElectron bool, scopes skinScopeSet, mf *skinBackupManifest) (applied bool, skippedReason string, err error) {
	pack := effectivePackWithDIY(basePack, diy)
	themeName := "ohlao-" + pack.ID

	if isGuideOnlySkinTarget(targetID) {
		return false, guideOnlySkipReason(targetID), nil
	}

	if targetID != "prompt" {
		_, caps := targetCapabilitiesAndGroup(targetID)
		if !scopes.IntersectsCapabilities(caps) {
			return false, "当前所选模块不适用于该客户端", nil
		}
	}

	switch targetID {
	case "cursor":
		return applyVSCodeLikeSkinTarget("cursor", pack, diy, scopes, mf)

	case "vscode":
		return applyVSCodeLikeSkinTarget("vscode", pack, diy, scopes, mf)

	case "cherry":
		return applyCherrySkinTarget(pack, diy, scopes, mf)

	case "nisoo":
		return applyNisooSkinTarget(pack, diy, scopes, mf)

	case "claude":
		return applyClaudeSkinTarget(pack, diy, scopes, mf)

	case "zed":
		return applyZedSkinTarget(pack, diy, scopes, mf)

	case "qwen":
		return applyQwenSkinTarget(pack, diy, scopes, mf)

	case "kimi":
		return applyKimiSkinTarget(pack, diy, scopes, mf)

	case "antigravity":
		cfgPath := AgThemeUserConfigPath()
		cssPath := agThemeUserCustomCSSPath()
		raw := fsutil.ReadFileString(cfgPath)
		prevSHA := skinSHA256File(cfgPath)

		rec, berr := ensureSkinConfigBackup(mf, "antigravity", cfgPath)
		if berr != nil {
			return false, "", berr
		}
		captureAntigravityOrigFieldsIfFirst(raw, &rec)
		wasCleanTracked := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)

		// 联动 Antigravity 原生主题插件 ohlao-craft-themes（支持色板与 home/chat 高清壁纸）
		if scopes.Theme || scopes.Wallpaper {
			_ = SyncAntigravityNativeThemePlugin(pack, diy, scopes)
		}

		next := raw
		if scopes.Theme || scopes.Splash || scopes.All {
			if _, hasEnabled := skinJSONCGetRawField(next, "enabled"); !hasEnabled {
				if next, err = SkinJSONCSetField(next, "enabled", true, "  "); err != nil {
					return false, "", err
				}
			}
		}

		if scopes.Theme {
			if pack.Mode == "light" {
				if next, err = SkinJSONCSetField(next, "preset", pack.AGPreset, "  "); err != nil {
					return false, "", err
				}
			} else {
				if next, err = SkinJSONCSetField(next, "darkPreset", pack.AGPreset, "  "); err != nil {
					return false, "", err
				}
			}
			if next, err = SkinJSONCSetField(next, "theme", pack.AGPreset, "  "); err != nil {
				return false, "", err
			}
			if next, err = SkinJSONCSetField(next, "skin", pack.ID, "  "); err != nil {
				return false, "", err
			}
			resetAGVarKey := func(doc, key string, hadOrig bool, origRaw string) (string, error) {
				if hadOrig && strings.TrimSpace(origRaw) != "" {
					return skinJSONCSetRawField(doc, key, origRaw, "  ")
				}
				return skinJSONCDeleteField(doc, key)
			}
			// 对开源主题或启用了强调色/字体 DIY 时，同步注入精确 CSS 变量到 themeVars / darkThemeVars；切换回普通 Craft 包或对侧深浅模式时自动清理残留覆盖
			if pack.Category == "opensource" || diy.AccentOverride != "" || diy.Palette != nil || (scopes.Editor && diy.FontFamily != "") {
				varsDIY := diy
				if !scopes.Editor {
					varsDIY.FontFamily = ""
					varsDIY.FontSize = 14
				}
				vars := buildAntigravityThemeVars(pack, varsDIY)
				if pack.Mode == "dark" {
					if next, err = SkinJSONCSetField(next, "darkThemeVars", vars, "  "); err != nil {
						return false, "", err
					}
					if next, err = resetAGVarKey(next, "themeVars", rec.OrigHadThemeVars, rec.OrigThemeVarsRaw); err != nil {
						return false, "", err
					}
				} else {
					if next, err = SkinJSONCSetField(next, "themeVars", vars, "  "); err != nil {
						return false, "", err
					}
					if next, err = resetAGVarKey(next, "darkThemeVars", rec.OrigHadDarkThemeVars, rec.OrigDarkThemeVarsRaw); err != nil {
						return false, "", err
					}
				}
			} else {
				if next, err = resetAGVarKey(next, "themeVars", rec.OrigHadThemeVars, rec.OrigThemeVarsRaw); err != nil {
					return false, "", err
				}
				if next, err = resetAGVarKey(next, "darkThemeVars", rec.OrigHadDarkThemeVars, rec.OrigDarkThemeVarsRaw); err != nil {
					return false, "", err
				}
			}
		}

		if scopes.Splash {
			if diy.SplashPreset != "" || !diy.SplashEnabled || diy.SplashMediaURL != "" || diy.SplashTitle != "" || diy.SplashHero != "" || len(diy.SplashRoster) > 0 {
				agSplashPreset := diy.SplashPreset
				if agSplashPreset == "arcade-squad" {
					agSplashPreset = "squad-op"
				}
				if agSplashPreset != "" {
					if next, err = SkinJSONCSetField(next, "splashPreset", agSplashPreset, "  "); err != nil {
						return false, "", err
					}
				}
				heroVal := sanitizeSkinSplashHero(diy.SplashHero)
				rosterVal := sanitizeSkinSplashRoster(diy.SplashRoster, heroVal)
				splashObj := map[string]any{
					"enabled":    diy.SplashEnabled,
					"preset":     diy.SplashPreset,
					"durationMs": diy.SplashDurationMs,
					"title":      diy.SplashTitle,
					"hero":       heroVal,
					"splashHero": heroVal,
					"roster":     rosterVal,
				}
				if diy.SplashMediaURL != "" {
					splashObj["mediaUrl"] = diy.SplashMediaURL
				}
				if next, err = SkinJSONCSetField(next, "splash", splashObj, "  "); err != nil {
					return false, "", err
				}
				if modRaw, hasMod := skinJSONCGetRawField(next, "modules"); hasMod && strings.TrimSpace(modRaw) != "" {
					if nextMod, merr := SkinJSONCSetField(modRaw, "bootSplash", diy.SplashEnabled, "    "); merr == nil {
						if updatedRoot, rerr := skinJSONCSetRawField(next, "modules", nextMod, "  "); rerr == nil {
							next = updatedRoot
						}
					}
				}
			}
		}

		if scopes.All {
			if next, err = applyMascotFieldsToAntigravityJSON(next, diy); err != nil {
				return false, "", err
			}
		}

		needCustomCSS := false
		if scopes.All {
			needCustomCSS = diyHasCustomDesktopEffects(diy)
		} else {
			if scopes.Wallpaper && (diy.WallpaperPreset != "" || diy.WallpaperURL != "" || (diy.BgOpacity > 0 && diy.BgOpacity < 100)) {
				needCustomCSS = true
			}
			if scopes.Editor && (diy.FontFamily != "" || (diy.FontSize > 0 && diy.FontSize != 14) || !diy.FontLigatures || diy.SmoothCursor || diy.WindowAcrylic || diy.RetroCRT || (diy.BorderRadius > 0 && diy.BorderRadius != 10) || (diy.GlassBlur > 0 && diy.GlassBlur != 12)) {
				needCustomCSS = true
			}
			if scopes.Theme && diy.CustomCSS != "" {
				needCustomCSS = true
			}
			if fsutil.Exists(cssPath) && strings.Contains(fsutil.ReadFileString(cssPath), skinCSSMarkerStart) {
				needCustomCSS = true
			}
		}

		if needCustomCSS {
			if serr := ensureSkinSecondaryBackup(&rec, "antigravity", cssPath); serr != nil {
				return false, "", serr
			}
			patchedCSS := injectOrReplaceScopedSkinCSS(fsutil.ReadFileString(cssPath), pack, diy, scopes)
			if err := fsutil.AtomicWriteFile(cssPath, []byte(patchedCSS), 0o600); err != nil {
				return false, "", err
			}
		}

		if next != raw {
			outBytes := []byte(next)
			if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
				return false, "", err
			}
			if wasCleanTracked {
				rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
			}
		}
		_, agCaps := targetCapabilitiesAndGroup("antigravity")
		markTargetScopesApplied(&rec, scopes, agCaps)
		mf.Records["antigravity"] = rec
		return true, "", nil

	case "opencode":
		cfgPath := clientpaths.OpenCodeConfigPath()
		raw := fsutil.ReadFileString(cfgPath)
		prevSHA := skinSHA256File(cfgPath)
		origTheme, hadTheme := SkinJSONCGetStringField(raw, "theme")

		if !scopes.Theme && scopes.Editor {
			// 仅同步字体/编辑器层时，只更新已存在的 ohlao-* 主题定义中的字体，绝不覆盖用户当前其他主题名
			if !strings.HasPrefix(origTheme, "ohlao-") {
				return false, "未勾选主题配色（保留当前主题不变）", nil
			}
			curPackID := strings.TrimPrefix(origTheme, "ohlao-")
			curPack, okP := FindCraftSkinPack(curPackID)
			if !okP {
				curPack = pack
			}
			themeJSON, terr := buildOpenCodeThemeJSON(effectivePackWithDIY(curPack, diy), diy)
			if terr != nil {
				return false, "", terr
			}
			themePath := filepath.Join(filepath.Dir(cfgPath), "themes", origTheme+".json")
			if err := fsutil.AtomicWriteFile(themePath, themeJSON, 0o644); err != nil {
				return false, "", err
			}
			rec, _ := ensureSkinConfigBackup(mf, "opencode", cfgPath)
			rec.CreatedFiles = AppendUniqueString(rec.CreatedFiles, themePath)
			markTargetScopesApplied(&rec, scopes, []string{"editor"})
			mf.Records["opencode"] = rec
			return true, "", nil
		}

		themePath := filepath.Join(filepath.Dir(cfgPath), "themes", themeName+".json")
		rec, berr := ensureSkinConfigBackup(mf, "opencode", cfgPath)
		if berr != nil {
			return false, "", berr
		}
		wasClean := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origTheme, hadTheme
		}

		ocDIY := diy
		if !scopes.Editor {
			ocDIY.FontFamily = ""
		}
		themeJSON, err := buildOpenCodeThemeJSON(pack, ocDIY)
		if err != nil {
			return false, "", err
		}
		if err := fsutil.AtomicWriteFile(themePath, themeJSON, 0o644); err != nil {
			return false, "", err
		}
		rec.CreatedFiles = AppendUniqueString(rec.CreatedFiles, themePath)

		next := raw
		if strings.TrimSpace(next) == "" {
			if next, err = SkinJSONCSetField("", "$schema", "https://opencode.ai/config.json", "  "); err != nil {
				return false, "", err
			}
		}
		if next, err = SkinJSONCSetField(next, "theme", themeName, "  "); err != nil {
			return false, "", err
		}
		outBytes := []byte(next)
		if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		if wasClean {
			rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		}
		_, ocCaps := targetCapabilitiesAndGroup("opencode")
		markTargetScopesApplied(&rec, scopes, ocCaps)
		mf.Records["opencode"] = rec
		return true, "", nil

	case "pi":
		dir := clientpaths.PiAgentDir()
		cfgPath := filepath.Join(dir, "settings.json")
		themePath := filepath.Join(dir, "themes", themeName+".json")
		raw := fsutil.ReadFileString(cfgPath)
		prevSHA := skinSHA256File(cfgPath)
		origTheme, hadTheme := SkinJSONCGetStringField(raw, "theme")

		rec, berr := ensureSkinConfigBackup(mf, "pi", cfgPath)
		if berr != nil {
			return false, "", berr
		}
		wasClean := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origTheme, hadTheme
		}
		recordOrigJSONCFieldOnce(&rec, "pi.", raw, "ohlaoFontFamily")

		next := raw
		if scopes.Theme {
			themeJSON, terr := buildPiThemeJSON(pack)
			if terr != nil {
				return false, "", terr
			}
			if err := fsutil.AtomicWriteFile(themePath, themeJSON, 0o644); err != nil {
				return false, "", err
			}
			rec.CreatedFiles = AppendUniqueString(rec.CreatedFiles, themePath)
			if next, err = SkinJSONCSetField(next, "theme", themeName, "  "); err != nil {
				return false, "", err
			}
		}
		if scopes.Editor {
			if diy.FontFamily != "" {
				if next, err = SkinJSONCSetField(next, "ohlaoFontFamily", diy.FontFamily, "  "); err != nil {
					return false, "", err
				}
			} else {
				next, _ = restoreOrDeleteRecordedJSONCField(next, rec, "pi.", "ohlaoFontFamily", "  ")
			}
		}
		if next == raw && !scopes.Theme {
			return false, "未配置编辑器字体项", nil
		}
		outBytes := []byte(next)
		if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		if wasClean {
			rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		}
		_, piCaps := targetCapabilitiesAndGroup("pi")
		markTargetScopesApplied(&rec, scopes, piCaps)
		mf.Records["pi"] = rec
		return true, "", nil

	case "gemini":
		cfgPath := filepath.Join(clientpaths.GeminiDir(), "settings.json")
		raw := fsutil.ReadFileString(cfgPath)
		origTheme, hadTheme := SkinJSONCGetStringField(raw, "theme")

		rec, berr := ensureSkinConfigBackup(mf, "gemini", cfgPath)
		if berr != nil {
			return false, "", berr
		}
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origTheme, hadTheme
		}

		next, err := SkinJSONCSetField(raw, "theme", themeName, "  ")
		if err != nil {
			return false, "", err
		}
		uiRaw, hasUI := skinJSONCGetRawField(next, "ui")
		if !hasUI || strings.TrimSpace(uiRaw) == "" {
			uiRaw = "{}"
		}
		ctRaw, hasCT := skinJSONCGetRawField(uiRaw, "customThemes")
		if !hasCT || strings.TrimSpace(ctRaw) == "" {
			ctRaw = "{}"
		}
		ctObjJSON, err := skinMarshalInlineValue(buildGeminiCustomThemeObject(pack), "      ")
		if err == nil {
			if nextCT, cerr := skinJSONCSetRawField(ctRaw, themeName, ctObjJSON, "      "); cerr == nil {
				if nextUI, uerr := skinJSONCSetRawField(uiRaw, "customThemes", nextCT, "    "); uerr == nil {
					if nextUI2, uerr2 := SkinJSONCSetField(nextUI, "theme", themeName, "    "); uerr2 == nil {
						if updatedRoot, rerr := skinJSONCSetRawField(next, "ui", nextUI2, "  "); rerr == nil {
							next = updatedRoot
						}
					}
				}
			}
		}

		outBytes := []byte(next)
		if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		markTargetScopesApplied(&rec, scopes, []string{"theme"})
		mf.Records["gemini"] = rec
		return true, "", nil

	case "codex":
		dir := clientpaths.CodexHomeDir()
		tomlPath := filepath.Join(dir, "config.toml")
		tmThemePath := filepath.Join(dir, "themes", themeName+".tmTheme")
		raw := fsutil.ReadFileString(tomlPath)
		origTheme, hadTheme := skinExtractCodexTUITheme(raw)

		rec, berr := ensureSkinConfigBackup(mf, "codex", tomlPath)
		if berr != nil {
			return false, "", berr
		}
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origTheme, hadTheme
		}

		if err := fsutil.AtomicWriteFile(tmThemePath, buildCodexTmThemeXML(pack), 0o644); err != nil {
			return false, "", err
		}
		rec.CreatedFiles = AppendUniqueString(rec.CreatedFiles, tmThemePath)

		nextToml := skinPatchCodexTUITOML(raw, themeName)
		outBytes := []byte(nextToml)
		if err := fsutil.AtomicWriteFile(tomlPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		markTargetScopesApplied(&rec, scopes, []string{"theme"})
		mf.Records["codex"] = rec
		return true, "", nil

	case "windows-terminal":
		wtPath := detectWindowsTerminalSettingsPath()
		if wtPath == "" {
			return false, "未检测到 Windows Terminal 配置目录", nil
		}
		raw := fsutil.ReadFileString(wtPath)
		prevSHA := skinSHA256File(wtPath)
		origScheme, hadScheme := extractWindowsTerminalColorScheme(raw)

		rec, berr := ensureSkinConfigBackup(mf, "windows-terminal", wtPath)
		if berr != nil {
			return false, "", berr
		}
		if fsutil.Exists(wtPath) {
			if err := clientpaths.BackupOnce(wtPath); err != nil {
				return false, "", err
			}
		}
		wasClean := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origScheme, hadScheme
		}

		nextWT, err := patchWindowsTerminalSettingsJSONCWithScopes(raw, pack, diy, scopes, &rec)
		if err != nil {
			return false, "", err
		}
		outBytes := []byte(nextWT)
		if err := fsutil.AtomicWriteFile(wtPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		if wasClean {
			rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		}
		_, wtCaps := targetCapabilitiesAndGroup("windows-terminal")
		markTargetScopesApplied(&rec, scopes, wtCaps)
		mf.Records["windows-terminal"] = rec
		return true, "", nil

	case "opencode-electron", "codex-electron":
		if !includeElectron {
			return false, "未勾选 Electron 桌面壳深度换肤", nil
		}
		pr := SkinProbeElectronTarget(targetID)
		if !pr.Installed {
			return false, "未安装", nil
		}
		_, elCaps := targetCapabilitiesAndGroup(targetID)
		if !pr.SafeToInject {
			return false, pr.Note, nil
		}

		rec, berr := ensureSkinConfigBackup(mf, targetID, "")
		if berr != nil {
			return false, "", berr
		}

		if pr.IsASAR {
			if err := skinInjectCSSIntoASARWithScopes(pr.TargetFile, pack, diy, scopes); err != nil {
				return false, "", err
			}
			rec.ElectronTargetPath = pr.TargetFile
			rec.ElectronBackupPath = fsutil.BackupPath(pr.TargetFile)
		} else {
			bak := fsutil.BackupPath(pr.TargetFile)
			if !fsutil.Exists(bak) {
				if err := fsutil.CopyFile(pr.TargetFile, bak); err != nil {
					return false, "", err
				}
			}
			patched := injectOrReplaceScopedSkinCSS(fsutil.ReadFileString(pr.TargetFile), pack, diy, scopes)
			if err := fsutil.AtomicWriteFile(pr.TargetFile, []byte(patched), 0o644); err != nil {
				return false, "", err
			}
			rec.ElectronTargetPath = pr.TargetFile
			rec.ElectronBackupPath = bak
		}
		markTargetScopesApplied(&rec, scopes, elCaps)
		mf.Records[targetID] = rec
		return true, "", nil

	case "powershell":
		psPath, perr := ResolvePromptTargetPath("powershell")
		if perr != nil {
			return false, "", perr
		}
		rec, berr := ensureSkinConfigBackup(mf, "powershell", psPath)
		if berr != nil {
			return false, "", berr
		}
		if fsutil.Exists(psPath) {
			if err := clientpaths.BackupOnce(psPath); err != nil {
				return false, "", err
			}
		}
		raw := fsutil.ReadFileString(psPath)
		patched := injectOrReplaceMarkedBlock(raw, buildPowerShellPromptBlock(pack), PsPromptMarkerStart, psPromptMarkerEnd)
		outBytes := []byte(patched)
		if err := fsutil.AtomicWriteFile(psPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		markTargetScopesApplied(&rec, scopes, []string{"terminal"})
		mf.Records["powershell"] = rec
		return true, "", nil

	case "starship":
		ssPath, serr := ResolvePromptTargetPath("starship")
		if serr != nil {
			return false, "", serr
		}
		raw := fsutil.ReadFileString(ssPath)
		rec, berr := ensureSkinConfigBackup(mf, "starship", ssPath)
		if berr != nil {
			return false, "", berr
		}
		if fsutil.Exists(ssPath) {
			if err := clientpaths.BackupOnce(ssPath); err != nil {
				return false, "", err
			}
		}
		nextToml, origPal, hadOrigPal := patchStarshipTOML(raw, pack)
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origPal, hadOrigPal
		}
		outBytes := []byte(nextToml)
		if err := fsutil.AtomicWriteFile(ssPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		markTargetScopesApplied(&rec, scopes, []string{"terminal"})
		mf.Records["starship"] = rec
		return true, "", nil

	case "oh-my-posh":
		ompPath, oerr := ResolvePromptTargetPath("oh-my-posh")
		if oerr != nil {
			return false, "", oerr
		}
		raw := fsutil.ReadFileString(ompPath)
		if strings.TrimSpace(raw) != "" {
			hasCmdSeg, cerr := ompJSONHasCommandSegment(raw)
			if cerr != nil {
				return false, "", cerr
			}
			if hasCmdSeg {
				return false, "", fmt.Errorf("安全门禁阻断：检测到目标 Oh-My-Posh 配置包含可执行 command 段落，已拒绝挂载")
			}
		}
		origPalRaw, hadOrigPal := skinJSONCGetRawField(raw, "palette")
		rec, berr := ensureSkinConfigBackup(mf, "oh-my-posh", ompPath)
		if berr != nil {
			return false, "", berr
		}
		if fsutil.Exists(ompPath) {
			if err := clientpaths.BackupOnce(ompPath); err != nil {
				return false, "", err
			}
		}
		if rec.LastWrittenSHA256 == "" {
			rec.OrigOMPPaletteRaw, rec.OrigHadOMPPalette = origPalRaw, hadOrigPal
		}

		var outBytes []byte
		if strings.TrimSpace(raw) != "" {
			patchedOMP, perr := SkinJSONCSetField(raw, "palette", buildOMPPaletteMap(pack), "  ")
			if perr != nil {
				return false, "", perr
			}
			outBytes = []byte(patchedOMP)
		} else {
			genBytes, gerr := buildOhMyPoshThemeJSON(pack)
			if gerr != nil {
				return false, "", gerr
			}
			outBytes = genBytes
		}
		if err := fsutil.AtomicWriteFile(ompPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)

		namedTheme := filepath.Join(filepath.Dir(ompPath), "ohlao-"+sanitizePromptSafeSlug(pack.ID)+".omp.json")
		if namedTheme != ompPath {
			if themeBytes, terr := buildOhMyPoshThemeJSON(pack); terr == nil {
				if fsutil.AtomicWriteFile(namedTheme, themeBytes, 0o600) == nil {
					rec.CreatedFiles = AppendUniqueString(rec.CreatedFiles, namedTheme)
				}
			}
		}

		markTargetScopesApplied(&rec, scopes, []string{"terminal"})
		mf.Records["oh-my-posh"] = rec
		return true, "", nil

	case "prompt":
		if diy.PromptEngine == "" || diy.PromptEngine == "off" {
			return false, "未启用终端提示符引擎", nil
		}
		return applySkinToSingleTargetWithScopes(basePack, diy, diy.PromptEngine, includeElectron, scopes, mf)
	}

	return false, "未知换肤目标", nil
}

func cleanOhlaoThemeArtifacts(dir, prefix, suffix string) {
	if !fsutil.Exists(dir) {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func restoreSkinSingleTarget(targetID string, mf *skinBackupManifest) (bool, error) {
	return restoreSkinSingleTargetWithScopes(targetID, AllSkinScopeSet(), mf)
}

func restoreSkinSingleTargetWithScopes(targetID string, scopes skinScopeSet, mf *skinBackupManifest) (bool, error) {
	_, caps := targetCapabilitiesAndGroup(targetID)
	if !scopes.IntersectsCapabilities(caps) {
		return false, nil
	}

	switch targetID {
	case "cursor", "vscode":
		return restoreVSCodeLikeSkinTarget(targetID, scopes, mf)
	case "cherry":
		return restoreCherrySkinTarget(scopes, mf)
	case "nisoo":
		return restoreNisooSkinTarget(scopes, mf)
	case "zed":
		return restoreZedSkinTarget(scopes, mf)
	case "qwen":
		return restoreQwenSkinTarget(scopes, mf)
	case "kimi":
		return restoreKimiSkinTarget(scopes, mf)
	}

	rec, hasRec := mf.Records[targetID]
	changed := false

	// 非全量按模块精准卸载分支 (!scopes.All)
	if !scopes.All {
		stillHasScopes := markTargetScopesRemoved(&rec, scopes)

		switch targetID {
		case "antigravity":
			if scopes.Theme || scopes.Wallpaper {
				if removeAntigravityNativeThemePluginScopes(scopes) {
					changed = true
				}
			}
			cssPath := rec.SecondaryPath
			if cssPath == "" {
				cssPath = agThemeUserCustomCSSPath()
			}
			if fsutil.Exists(cssPath) {
				curCSS := fsutil.ReadFileString(cssPath)
				nextCSS := stripScopedSkinCSS(curCSS, scopes)
				if nextCSS != curCSS {
					if strings.TrimSpace(nextCSS) == "" && hasRec && !rec.SecondaryExisted {
						_ = os.Remove(cssPath)
					} else {
						_ = fsutil.AtomicWriteFile(cssPath, []byte(nextCSS), 0o600)
					}
					changed = true
				}
			}
			cfgPath := rec.ConfigPath
			if cfgPath == "" {
				cfgPath = AgThemeUserConfigPath()
			}
			if fsutil.Exists(cfgPath) {
				raw := fsutil.ReadFileString(cfgPath)
				prevSHA := skinSHA256File(cfgPath)
				wasClean := hasRec && rec.LastWrittenSHA256 != "" && prevSHA == rec.LastWrittenSHA256
				next := raw
				var err error
				if scopes.Theme {
					next, _ = skinJSONCDeleteField(next, "skin")
					if rec.OrigHadTheme {
						next, err = SkinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
					} else {
						next, err = skinJSONCDeleteField(next, "theme")
					}
					if err == nil {
						if rec.OrigHadPreset {
							next, err = SkinJSONCSetField(next, "preset", rec.OrigPreset, "  ")
						} else {
							next, err = skinJSONCDeleteField(next, "preset")
						}
					}
					if err == nil {
						if rec.OrigHadDarkPreset {
							next, err = SkinJSONCSetField(next, "darkPreset", rec.OrigDarkPreset, "  ")
						} else {
							next, err = skinJSONCDeleteField(next, "darkPreset")
						}
					}
					if err == nil {
						if rec.OrigHadThemeVars && strings.TrimSpace(rec.OrigThemeVarsRaw) != "" {
							next, err = skinJSONCSetRawField(next, "themeVars", rec.OrigThemeVarsRaw, "  ")
						} else {
							next, err = skinJSONCDeleteField(next, "themeVars")
						}
					}
					if err == nil {
						if rec.OrigHadDarkThemeVars && strings.TrimSpace(rec.OrigDarkThemeVarsRaw) != "" {
							next, err = skinJSONCSetRawField(next, "darkThemeVars", rec.OrigDarkThemeVarsRaw, "  ")
						} else {
							next, err = skinJSONCDeleteField(next, "darkThemeVars")
						}
					}
				}
				if err == nil && scopes.Splash {
					if rec.OrigHadSplashPreset {
						next, err = SkinJSONCSetField(next, "splashPreset", rec.OrigSplashPreset, "  ")
					} else {
						next, err = skinJSONCDeleteField(next, "splashPreset")
					}
					if err == nil {
						if rec.OrigHadSplash && strings.TrimSpace(rec.OrigSplashRaw) != "" {
							next, err = skinJSONCSetRawField(next, "splash", rec.OrigSplashRaw, "  ")
						} else {
							next, err = skinJSONCDeleteField(next, "splash")
						}
					}
					if err == nil {
						if modRaw, hasMod := skinJSONCGetRawField(next, "modules"); hasMod && strings.TrimSpace(modRaw) != "" {
							nextMod := modRaw
							if rec.OrigHadBootSplash && strings.TrimSpace(rec.OrigBootSplashRaw) != "" {
								nextMod, _ = skinJSONCSetRawField(nextMod, "bootSplash", rec.OrigBootSplashRaw, "    ")
							} else if hasRec {
								nextMod, _ = skinJSONCDeleteField(nextMod, "bootSplash")
							}
							if nextMod != modRaw {
								next, _ = skinJSONCSetRawField(next, "modules", nextMod, "  ")
							}
						}
					}
				}
				if err != nil {
					return false, err
				}
				if next != raw {
					outBytes := []byte(next)
					if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
						return false, err
					}
					if wasClean && stillHasScopes {
						rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
					}
					changed = true
				}
			}
			if !stillHasScopes {
				if rec.BackupFile != "" {
					_ = os.Remove(rec.BackupFile)
				}
				if rec.SecondaryBackupFile != "" {
					_ = os.Remove(rec.SecondaryBackupFile)
				}
				delete(mf.Records, "antigravity")
			} else if hasRec {
				mf.Records["antigravity"] = rec
			}
			return changed, nil

		case "windows-terminal":
			wtPath := rec.ConfigPath
			if wtPath == "" {
				wtPath = detectWindowsTerminalSettingsPath()
			}
			if wtPath != "" && fsutil.Exists(wtPath) {
				raw := fsutil.ReadFileString(wtPath)
				prevSHA := skinSHA256File(wtPath)
				wasClean := hasRec && rec.LastWrittenSHA256 != "" && prevSHA == rec.LastWrittenSHA256
				next := revertWindowsTerminalSettingsJSONCWithScopes(raw, rec, scopes)
				if next != raw {
					outBytes := []byte(next)
					if err := fsutil.AtomicWriteFile(wtPath, outBytes, 0o600); err != nil {
						return false, err
					}
					if wasClean && stillHasScopes {
						rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
					}
					changed = true
				}
			}
			if !stillHasScopes {
				if rec.BackupFile != "" {
					_ = os.Remove(rec.BackupFile)
				}
				if wtPath != "" {
					_ = os.Remove(fsutil.BackupPath(wtPath))
				}
				delete(mf.Records, "windows-terminal")
			} else if hasRec {
				mf.Records["windows-terminal"] = rec
			}
			return changed, nil

		case "claude":
			cfgPath := rec.ConfigPath
			if cfgPath == "" {
				cfgPath = clientpaths.ClaudeSettingsPath()
			}
			if scopes.Theme {
				cleanOhlaoThemeArtifacts(filepath.Join(filepath.Dir(cfgPath), "themes"), "ohlao-", ".json")
				changed = true
			}
			if scopes.Splash {
				bannerP := filepath.Join(SkinDataRootDir(), "cli-banner.txt")
				if fsutil.Exists(bannerP) {
					_ = os.Remove(bannerP)
					changed = true
				}
			}
			if fsutil.Exists(cfgPath) {
				raw := fsutil.ReadFileString(cfgPath)
				prevSHA := skinSHA256File(cfgPath)
				wasClean := hasRec && rec.LastWrittenSHA256 != "" && prevSHA == rec.LastWrittenSHA256
				next, err := restoreClaudeScopedMeta(raw, rec, scopes)
				if err != nil {
					return false, err
				}
				if next != raw {
					outBytes := []byte(next)
					if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
						return false, err
					}
					if wasClean && stillHasScopes {
						rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
					}
					changed = true
				}
			}
			if !stillHasScopes {
				if rec.BackupFile != "" {
					_ = os.Remove(rec.BackupFile)
				}
				delete(mf.Records, "claude")
			} else if hasRec {
				mf.Records["claude"] = rec
			}
			return changed, nil

		case "pi":
			cfgPath := rec.ConfigPath
			if cfgPath == "" {
				cfgPath = filepath.Join(clientpaths.PiAgentDir(), "settings.json")
			}
			if scopes.Theme {
				cleanOhlaoThemeArtifacts(filepath.Join(clientpaths.PiAgentDir(), "themes"), "ohlao-", ".json")
				changed = true
			}
			if fsutil.Exists(cfgPath) {
				raw := fsutil.ReadFileString(cfgPath)
				prevSHA := skinSHA256File(cfgPath)
				wasClean := hasRec && rec.LastWrittenSHA256 != "" && prevSHA == rec.LastWrittenSHA256
				next := raw
				var err error
				if scopes.Theme {
					if rec.OrigHadTheme {
						next, err = SkinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
					} else if cur, _ := SkinJSONCGetStringField(next, "theme"); strings.HasPrefix(cur, "ohlao-") {
						next, err = skinJSONCDeleteField(next, "theme")
					}
				}
				if err == nil && scopes.Editor {
					next, err = restoreOrDeleteRecordedJSONCField(next, rec, "pi.", "ohlaoFontFamily", "  ")
				}
				if err != nil {
					return false, err
				}
				if next != raw {
					outBytes := []byte(next)
					if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
						return false, err
					}
					if wasClean && stillHasScopes {
						rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
					}
					changed = true
				}
			}
			if !stillHasScopes {
				if rec.BackupFile != "" {
					_ = os.Remove(rec.BackupFile)
				}
				delete(mf.Records, "pi")
			} else if hasRec {
				mf.Records["pi"] = rec
			}
			return changed, nil

		case "opencode":
			if !scopes.Theme && scopes.Editor {
				cfgPath := clientpaths.OpenCodeConfigPath()
				curTheme, _ := SkinJSONCGetStringField(fsutil.ReadFileString(cfgPath), "theme")
				if strings.HasPrefix(curTheme, "ohlao-") {
					if p, okP := FindCraftSkinPack(strings.TrimPrefix(curTheme, "ohlao-")); okP {
						noFontDIY := LoadSkinDIYConfig()
						noFontDIY.FontFamily = ""
						if tJSON, terr := buildOpenCodeThemeJSON(effectivePackWithDIY(p, noFontDIY), noFontDIY); terr == nil {
							_ = fsutil.AtomicWriteFile(filepath.Join(filepath.Dir(cfgPath), "themes", curTheme+".json"), tJSON, 0o644)
							changed = true
						}
					}
				}
				if !stillHasScopes {
					delete(mf.Records, "opencode")
				} else if hasRec {
					mf.Records["opencode"] = rec
				}
				return changed, nil
			}
			// 若卸载了 theme，直接走完整无损还原

		case "opencode-electron", "codex-electron":
			tgt := rec.ElectronTargetPath
			bak := rec.ElectronBackupPath
			if tgt == "" {
				pr := SkinProbeElectronTarget(targetID)
				if pr.TargetFile != "" && clientpaths.HasBackup(pr.TargetFile) {
					tgt = pr.TargetFile
					bak = fsutil.BackupPath(pr.TargetFile)
				}
			}
			if tgt != "" && bak != "" && fsutil.Exists(bak) {
				if strings.HasSuffix(strings.ToLower(tgt), ".asar") {
					_, err := skinRewriteASARCSS(tgt, func(_, currentCSS string) (string, bool) {
						stripped := stripScopedSkinCSS(currentCSS, scopes)
						if !strings.Contains(stripped, skinCSSMarkerStart) {
							return "", true
						}
						return stripped, false
					})
					if err != nil {
						return false, err
					}
					changed = true
				} else {
					cur := fsutil.ReadFileString(tgt)
					stripped := stripScopedSkinCSS(cur, scopes)
					if !strings.Contains(stripped, skinCSSMarkerStart) {
						if err := fsutil.CopyFile(bak, tgt); err != nil {
							return false, err
						}
						_ = os.Remove(bak)
					} else {
						if err := fsutil.AtomicWriteFile(tgt, []byte(stripped), 0o644); err != nil {
							return false, err
						}
					}
					changed = true
				}
			}
			if !stillHasScopes && (tgt == "" || !fsutil.Exists(bak)) {
				delete(mf.Records, targetID)
			} else if hasRec {
				mf.Records[targetID] = rec
			}
			return changed, nil
		}
		// 对于单能力目标（codex / gemini 仅 theme；powershell / starship / oh-my-posh 仅 terminal），当命中其唯一能力时直接走下方的完整无损还原！
	}

	for _, cf := range rec.CreatedFiles {
		if fsutil.Exists(cf) {
			_ = os.Remove(cf)
			changed = true
		}
	}
	switch targetID {
	case "antigravity":
		if removeAntigravityNativeThemePluginScopes(AllSkinScopeSet()) {
			changed = true
		}
	case "opencode":
		cleanOhlaoThemeArtifacts(filepath.Join(filepath.Dir(clientpaths.OpenCodeConfigPath()), "themes"), "ohlao-", ".json")
	case "pi":
		cleanOhlaoThemeArtifacts(filepath.Join(clientpaths.PiAgentDir(), "themes"), "ohlao-", ".json")
	case "claude":
		cleanOhlaoThemeArtifacts(filepath.Join(filepath.Dir(clientpaths.ClaudeSettingsPath()), "themes"), "ohlao-", ".json")
	case "codex":
		cleanOhlaoThemeArtifacts(filepath.Join(clientpaths.CodexHomeDir(), "themes"), "ohlao-", ".tmTheme")
	case "oh-my-posh":
		if p, err := ResolvePromptTargetPath("oh-my-posh"); err == nil {
			cleanOhlaoThemeArtifacts(filepath.Dir(p), "ohlao-", ".omp.json")
		}
	}

	// 还原 Antigravity 附加的 user/custom.css 与 Oh-My-Posh 附加的 PowerShell 引导块
	if (targetID == "antigravity" || targetID == "oh-my-posh") && rec.SecondaryPath != "" {
		if targetID == "oh-my-posh" && rec.SecondaryLastSHA256 != "" && skinSHA256File(rec.SecondaryPath) != rec.SecondaryLastSHA256 {
			if fsutil.Exists(rec.SecondaryPath) {
				curPS := fsutil.ReadFileString(rec.SecondaryPath)
				stripped := stripMarkedPromptBlock(curPS, ompPromptMarkerStart, ompPromptMarkerEnd)
				if stripped != curPS {
					_ = fsutil.AtomicWriteFile(rec.SecondaryPath, []byte(stripped), 0o600)
					changed = true
				}
			}
		} else if !rec.SecondaryExisted {
			if fsutil.Exists(rec.SecondaryPath) {
				_ = os.Remove(rec.SecondaryPath)
				changed = true
			}
		} else if rec.SecondaryBackupFile != "" && fsutil.Exists(rec.SecondaryBackupFile) {
			if origSec, err := os.ReadFile(rec.SecondaryBackupFile); err == nil {
				_ = fsutil.AtomicWriteFile(rec.SecondaryPath, origSec, 0o600)
				changed = true
			}
		}
		if rec.SecondaryBackupFile != "" {
			_ = os.Remove(rec.SecondaryBackupFile)
		}
	}

	if targetID == "opencode-electron" || targetID == "codex-electron" {
		tgt := rec.ElectronTargetPath
		bak := rec.ElectronBackupPath
		if tgt == "" {
			pr := SkinProbeElectronTarget(targetID)
			if pr.TargetFile != "" && clientpaths.HasBackup(pr.TargetFile) {
				tgt = pr.TargetFile
				bak = fsutil.BackupPath(pr.TargetFile)
			}
		}
		if tgt != "" && bak != "" && fsutil.Exists(bak) {
			if f, err := os.OpenFile(tgt, os.O_RDWR, 0); err != nil {
				return false, fmt.Errorf("%s 资源文件正被占用，请先关闭客户端后再还原: %w", targetID, err)
			} else {
				_ = f.Close()
			}
			if err := fsutil.CopyFile(bak, tgt); err != nil {
				return false, err
			}
			_ = os.Remove(bak)
			changed = true
		}
		delete(mf.Records, targetID)
		return changed || hasRec, nil
	}

	cfgPath := rec.ConfigPath
	if cfgPath == "" {
		switch targetID {
		case "antigravity":
			cfgPath = AgThemeUserConfigPath()
		case "opencode":
			cfgPath = clientpaths.OpenCodeConfigPath()
		case "pi":
			cfgPath = filepath.Join(clientpaths.PiAgentDir(), "settings.json")
		case "gemini":
			cfgPath = filepath.Join(clientpaths.GeminiDir(), "settings.json")
		case "claude":
			cfgPath = clientpaths.ClaudeSettingsPath()
		case "codex":
			cfgPath = filepath.Join(clientpaths.CodexHomeDir(), "config.toml")
		case "windows-terminal":
			cfgPath = detectWindowsTerminalSettingsPath()
		case "powershell", "starship", "oh-my-posh":
			if p, err := ResolvePromptTargetPath(targetID); err == nil {
				cfgPath = p
			}
		}
	}

	if hasRec && rec.LastWrittenSHA256 != "" && skinSHA256File(cfgPath) == rec.LastWrittenSHA256 {
		if !rec.Existed {
			if fsutil.Exists(cfgPath) {
				if err := os.Remove(cfgPath); err != nil {
					return false, err
				}
				changed = true
			}
		} else if rec.BackupFile != "" && fsutil.Exists(rec.BackupFile) {
			origBytes, err := os.ReadFile(rec.BackupFile)
			if err != nil {
				return false, err
			}
			if err := fsutil.AtomicWriteFile(cfgPath, origBytes, 0o600); err != nil {
				return false, err
			}
			changed = true
		}
		if rec.BackupFile != "" {
			_ = os.Remove(rec.BackupFile)
		}
		if (targetID == "windows-terminal" || targetID == "powershell" || targetID == "starship" || targetID == "oh-my-posh") && cfgPath != "" {
			_ = os.Remove(fsutil.BackupPath(cfgPath))
		}
		delete(mf.Records, targetID)
		return changed, nil
	}

	if cfgPath != "" && fsutil.Exists(cfgPath) {
		raw := fsutil.ReadFileString(cfgPath)
		next := raw
		var err error
		switch targetID {
		case "codex":
			next = skinRevertCodexTUITOML(raw, rec.OrigTheme, rec.OrigHadTheme)
		case "windows-terminal":
			next = revertWindowsTerminalSettingsJSONCWithScopes(raw, rec, AllSkinScopeSet())
			_ = os.Remove(fsutil.BackupPath(cfgPath))
		case "powershell":
			next = stripMarkedPromptBlock(raw, PsPromptMarkerStart, psPromptMarkerEnd)
			_ = os.Remove(fsutil.BackupPath(cfgPath))
		case "starship":
			next = revertStarshipTOML(raw, rec.OrigTheme, rec.OrigHadTheme)
			_ = os.Remove(fsutil.BackupPath(cfgPath))
		case "oh-my-posh":
			if rec.OrigHadOMPPalette && strings.TrimSpace(rec.OrigOMPPaletteRaw) != "" {
				next, err = skinJSONCSetRawField(raw, "palette", rec.OrigOMPPaletteRaw, "  ")
			} else if hasRec {
				next, err = skinJSONCDeleteField(raw, "palette")
			}
			_ = os.Remove(fsutil.BackupPath(cfgPath))
		case "antigravity":
			next, _ = skinJSONCDeleteField(next, "skin")
			if hasRec && !rec.OrigHadEnabled {
				next, _ = skinJSONCDeleteField(next, "enabled")
			}
			if rec.OrigHadTheme {
				next, err = SkinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
			} else {
				next, err = skinJSONCDeleteField(next, "theme")
			}
			if err == nil {
				if rec.OrigHadPreset {
					next, err = SkinJSONCSetField(next, "preset", rec.OrigPreset, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "preset")
				}
			}
			if err == nil {
				if rec.OrigHadDarkPreset {
					next, err = SkinJSONCSetField(next, "darkPreset", rec.OrigDarkPreset, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "darkPreset")
				}
			}
			if err == nil {
				if rec.OrigHadSplashPreset {
					next, err = SkinJSONCSetField(next, "splashPreset", rec.OrigSplashPreset, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "splashPreset")
				}
			}
			if err == nil {
				if rec.OrigHadThemeVars && strings.TrimSpace(rec.OrigThemeVarsRaw) != "" {
					next, err = skinJSONCSetRawField(next, "themeVars", rec.OrigThemeVarsRaw, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "themeVars")
				}
			}
			if err == nil {
				if rec.OrigHadDarkThemeVars && strings.TrimSpace(rec.OrigDarkThemeVarsRaw) != "" {
					next, err = skinJSONCSetRawField(next, "darkThemeVars", rec.OrigDarkThemeVarsRaw, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "darkThemeVars")
				}
			}
			if err == nil {
				if rec.OrigHadSplash && strings.TrimSpace(rec.OrigSplashRaw) != "" {
					next, err = skinJSONCSetRawField(next, "splash", rec.OrigSplashRaw, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "splash")
				}
			}
			if err == nil {
				restoreOrDelRaw := func(doc, key string, hadOrig bool, origRaw string) (string, error) {
					if hadOrig && strings.TrimSpace(origRaw) != "" {
						return skinJSONCSetRawField(doc, key, origRaw, "  ")
					}
					if hasRec {
						return skinJSONCDeleteField(doc, key)
					}
					return doc, nil
				}
				if next, err = restoreOrDelRaw(next, "mascotMember", rec.OrigHadMascotMember, rec.OrigMascotMemberRaw); err == nil {
					next, err = restoreOrDelRaw(next, "mascotQuickSwitch", rec.OrigHadMascotQuickSwitch, rec.OrigMascotQuickSwitchRaw)
				}
				if err == nil {
					next, err = restoreOrDelRaw(next, "mascotHoverBar", rec.OrigHadMascotHoverBar, rec.OrigMascotHoverBarRaw)
				}
				if err == nil {
					next, err = restoreOrDelRaw(next, "mascotBubble", rec.OrigHadMascotBubble, rec.OrigMascotBubbleRaw)
				}
				if err == nil {
					next, err = restoreOrDelRaw(next, "mascotSize", rec.OrigHadMascotSize, rec.OrigMascotSizeRaw)
				}
			}
			if err == nil {
				if modRaw, hasMod := skinJSONCGetRawField(next, "modules"); hasMod && strings.TrimSpace(modRaw) != "" {
					nextMod := modRaw
					var merr error
					if rec.OrigHadBootSplash && strings.TrimSpace(rec.OrigBootSplashRaw) != "" {
						nextMod, merr = skinJSONCSetRawField(nextMod, "bootSplash", rec.OrigBootSplashRaw, "    ")
					} else if hasRec {
						nextMod, merr = skinJSONCDeleteField(nextMod, "bootSplash")
					}
					if merr == nil {
						if rec.OrigHadMascotPet && strings.TrimSpace(rec.OrigMascotPetRaw) != "" {
							nextMod, merr = skinJSONCSetRawField(nextMod, "mascotPet", rec.OrigMascotPetRaw, "    ")
						} else if hasRec {
							nextMod, merr = skinJSONCDeleteField(nextMod, "mascotPet")
						}
					}
					if merr == nil && nextMod != "" && nextMod != modRaw {
						if hasRec && !rec.OrigHadModules {
							if _, _, remProps, perr := skinJSONCParseObject(strings.TrimPrefix(nextMod, "\xEF\xBB\xBF")); perr == nil && len(remProps) == 0 {
								if delRoot, derr := skinJSONCDeleteField(next, "modules"); derr == nil {
									next = delRoot
									nextMod = ""
								}
							}
						}
						if nextMod != "" {
							if updatedRoot, rerr := skinJSONCSetRawField(next, "modules", nextMod, "  "); rerr == nil {
								next = updatedRoot
							}
						}
					}
				}
			}
		case "claude":
			next, _ = skinJSONCDeleteField(next, "ohlaoSkin")
			if rec.OrigHadTheme {
				next, err = SkinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
			} else if hasRec {
				next, err = skinJSONCDeleteField(next, "theme")
			}
		case "gemini":
			if rec.OrigHadTheme {
				next, err = SkinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
			} else if cur, _ := SkinJSONCGetStringField(next, "theme"); strings.HasPrefix(cur, "ohlao-") {
				next, err = skinJSONCDeleteField(next, "theme")
			}
			if uiRaw, ok := skinJSONCGetRawField(next, "ui"); ok {
				if uiTheme, _ := SkinJSONCGetStringField(uiRaw, "theme"); strings.HasPrefix(uiTheme, "ohlao-") {
					if nextUI, uerr := skinJSONCDeleteField(uiRaw, "theme"); uerr == nil {
						if updated, rerr := skinJSONCSetRawField(next, "ui", nextUI, "  "); rerr == nil {
							next = updated
						}
					}
				}
			}
		default: // opencode, pi
			next, _ = skinJSONCDeleteField(next, "ohlaoFontFamily")
			if rec.OrigHadTheme {
				next, err = SkinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
			} else if cur, _ := SkinJSONCGetStringField(next, "theme"); strings.HasPrefix(cur, "ohlao-") {
				next, err = skinJSONCDeleteField(next, "theme")
			}
		}
		if err != nil {
			return false, err
		}
		if next != raw {
			if err := fsutil.AtomicWriteFile(cfgPath, []byte(next), 0o600); err != nil {
				return false, err
			}
			changed = true
		}
	}

	if rec.BackupFile != "" {
		_ = os.Remove(rec.BackupFile)
	}
	delete(mf.Records, targetID)
	return changed, nil
}

func executeSkinsApplyLocked(packID string, rawTargets []string, includeElectron bool, diy SkinDIYConfig) (map[string]any, int) {
	return executeSkinsApplyWithScopesLocked(packID, "", rawTargets, includeElectron, diy, AllSkinScopeSet())
}

func executeSkinsApplyWithScopesLocked(packID, suiteID string, rawTargets []string, includeElectron bool, diy SkinDIYConfig, scopes skinScopeSet) (map[string]any, int) {
	pack, ok := FindCraftSkinPack(packID)
	if !ok {
		return map[string]any{
			"ok":      false,
			"packId":  packID,
			"scopes":  scopes.List,
			"applied": []string{},
			"skipped": []string{},
			"errors":  []string{"未知主题包: " + packID},
			"state":   buildSkinsStateMap(),
		}, http.StatusBadRequest
	}

	currentTargets := CollectSkinsTargetsState()
	instMap := map[string]skinTargetStatus{}
	for _, t := range currentTargets {
		instMap[t.ID] = t
	}
	for _, pe := range collectPromptEnginesState() {
		instMap[pe.ID] = pe
	}

	var selected []string
	seen := map[string]bool{}
	explicitSelection := false
	for _, rt := range rawTargets {
		norm := normalizeSkinTargetID(rt)
		if norm == "" || norm == "all" {
			continue
		}
		explicitSelection = true
		if !seen[norm] {
			seen[norm] = true
			selected = append(selected, norm)
		}
	}
	if !explicitSelection {
		for _, t := range currentTargets {
			if !t.Installed || t.Support == "guide" {
				continue
			}
			if t.Layer == "electron" && !includeElectron {
				continue
			}
			if !scopes.IntersectsCapabilities(t.Capabilities) {
				continue
			}
			seen[t.ID] = true
			selected = append(selected, t.ID)
		}
		if scopes.Terminal && diy.PromptEngine != "" && diy.PromptEngine != "off" && !seen[diy.PromptEngine] {
			seen[diy.PromptEngine] = true
			selected = append(selected, diy.PromptEngine)
		}
	}

	mf := LoadSkinBackupManifest()
	st := LoadSkinPersistedState()
	// 仅在包含 terminal 模块且非受限显式客户端列表时，清理已切换走的其他提示符引擎
	if scopes.Terminal && !explicitSelection {
		for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
			if pe != diy.PromptEngine && !seen[pe] {
				if _, has := mf.Records[pe]; has {
					if did, _ := restoreSkinSingleTarget(pe, &mf); did {
						delete(st.AppliedTargets, pe)
					}
				}
			}
		}
	}

	applied := make([]string, 0, len(selected))
	skipped := make([]string, 0)
	errs := make([]string, 0)

	for _, tid := range selected {
		didApply, skipWhy, err := applySkinToSingleTargetWithScopes(pack, diy, tid, includeElectron, scopes, &mf)
		if err != nil {
			errs = append(errs, tid+": "+err.Error())
			continue
		}
		if didApply {
			applied = append(applied, tid)
			if scopes.Theme || st.AppliedTargets[tid] == "" {
				st.AppliedTargets[tid] = pack.ID
			}
		} else if skipWhy != "" {
			skipped = append(skipped, fmt.Sprintf("%s (%s)", tid, skipWhy))
		} else if _, known := instMap[tid]; !known {
			errs = append(errs, "未知换肤目标: "+tid)
		}
	}

	_ = saveSkinBackupManifest(mf)
	if scopes.Theme {
		st.ActivePack = pack.ID
	}
	if suiteID != "" {
		st.ActiveSuiteID = suiteID
	} else if !scopes.All && st.ActiveSuiteID != "" {
		// 用户单独改了某个子模块，不再将整套标记为完全一致激活态
		st.ActiveSuiteID = ""
	}
	if scopes.Wallpaper {
		if diy.WallpaperPreset != "" && diy.WallpaperPreset != "custom" {
			st.ActiveWallpaperID = diy.WallpaperPreset
		} else if diy.WallpaperURL != "" {
			st.ActiveWallpaperID = "custom"
		} else {
			st.ActiveWallpaperID = ""
		}
	}
	if scopes.Splash {
		if diy.SplashEnabled {
			st.ActiveSplashID = diy.SplashPreset
		} else {
			st.ActiveSplashID = ""
		}
	}
	if st.AppliedScopes == nil {
		st.AppliedScopes = map[string]bool{}
	}
	for _, sc := range skinCanonicalScopes {
		if scopes.Has(sc) {
			st.AppliedScopes[sc] = true
		}
	}
	st.IncludeElectron = includeElectron
	if err := saveSkinPersistedState(st); err != nil {
		errs = append(errs, "保存换肤状态失败: "+err.Error())
	}

	if len(applied) > 0 {
		host.EmitLog(fmt.Sprintf("已下发外观配置（%s）至 %d 个客户端: %s", strings.Join(scopes.List, "+"), len(applied), strings.Join(applied, ", ")), "ok")
	}

	agPreset := ""
	for _, a := range applied {
		if a == "antigravity" {
			agPreset = "OHLAO Craft · " + pack.Name
			break
		}
	}
	return map[string]any{
		"ok":      len(errs) == 0,
		"packId":  pack.ID,
		"suiteId": st.ActiveSuiteID,
		"scopes":  scopes.List,
		"applied": applied,
		"skipped": skipped,
		"receipt": BuildSkinApplyReceipt(applied, skipped, agPreset, false),
		"errors":  errs,
		"state":   buildSkinsStateMap(),
	}, http.StatusOK
}

func ExecuteSkinsApply(packID string, rawTargets []string, includeElectron bool) (map[string]any, int) {
	return executeSkinsApplyWithScopes(packID, "", rawTargets, includeElectron, nil)
}

func executeSkinsApplyWithScopes(packID, suiteID string, rawTargets []string, includeElectron bool, rawScopes []string) (map[string]any, int) {
	SkinMu.Lock()
	defer SkinMu.Unlock()
	diy := LoadSkinDIYConfig()
	scopes := ParseSkinScopes(rawScopes)
	if suiteID != "" {
		if suite, ok := findCraftSuite(suiteID); ok {
			if len(rawScopes) == 0 && len(suite.DefaultScopes) > 0 {
				scopes = ParseSkinScopes(suite.DefaultScopes)
			}
			merged := mergeDIYByScopes(diy, suiteToDIYConfig(suite, diy), scopes)
			if saved, err := SaveSkinDIYConfig(merged); err == nil {
				diy = saved
			}
			if scopes.Splash {
				if diy.CLIBannerEnabled {
					bannerText := fmt.Sprintf("✦ %s · OHLAO Multi-Terminal Studio (%s)\n", diy.SplashTitle, FirstNonEmptyStr(diy.PackID, suite.PackID))
					_ = fsutil.AtomicWriteFile(filepath.Join(SkinDataRootDir(), "cli-banner.txt"), []byte(bannerText), 0o600)
				} else {
					_ = os.Remove(filepath.Join(SkinDataRootDir(), "cli-banner.txt"))
				}
			}
			if packID == "" {
				packID = suite.PackID
			}
		}
	} else if suite, isSuite := findCraftSuite(packID); isSuite {
		suiteID = suite.ID
		if len(rawScopes) == 0 && len(suite.DefaultScopes) > 0 {
			scopes = ParseSkinScopes(suite.DefaultScopes)
		}
		merged := mergeDIYByScopes(diy, suiteToDIYConfig(suite, diy), scopes)
		if saved, err := SaveSkinDIYConfig(merged); err == nil {
			diy = saved
		}
		packID = suite.PackID
	}
	if packID == "" {
		st := LoadSkinPersistedState()
		packID = FirstNonEmptyStr(diy.PackID, st.ActivePack, "liquid")
	}
	return executeSkinsApplyWithScopesLocked(packID, suiteID, rawTargets, includeElectron, diy, scopes)
}

func ExecuteSkinsRestore(rawTargets []string) map[string]any {
	return executeSkinsRestoreWithScopes(rawTargets, nil)
}

func executeSkinsRestoreWithScopes(rawTargets []string, rawScopes []string) map[string]any {
	SkinMu.Lock()
	defer SkinMu.Unlock()

	scopes := ParseSkinScopes(rawScopes)
	hasExplicitScopes := len(rawScopes) > 0
	mf := LoadSkinBackupManifest()
	st := LoadSkinPersistedState()

	var selected []string
	seen := map[string]bool{}
	explicit := false
	for _, rt := range rawTargets {
		norm := normalizeSkinTargetID(rt)
		if norm == "" || norm == "all" {
			continue
		}
		explicit = true
		if norm == "prompt" {
			for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
				if !seen[pe] {
					seen[pe] = true
					selected = append(selected, pe)
				}
			}
			continue
		}
		if !seen[norm] {
			seen[norm] = true
			selected = append(selected, norm)
		}
	}
	if !explicit {
		for _, tid := range allCanonicalSkinTargetIDs {
			selected = append(selected, tid)
		}
	}

	restored := make([]string, 0)
	errs := make([]string, 0)
	for _, tid := range selected {
		didRestore, err := restoreSkinSingleTargetWithScopes(tid, scopes, &mf)
		if err != nil {
			errs = append(errs, tid+": "+err.Error())
			continue
		}
		if _, stillRecorded := mf.Records[tid]; !stillRecorded {
			delete(st.AppliedTargets, tid)
		}
		if didRestore {
			restored = append(restored, tid)
		}
	}

	_ = saveSkinBackupManifest(mf)

	// 统计剩余所有客户端备份记录中仍处于激活状态的模块集合（不论本次是否传入了显式 targets 数组）
	remainingScopes := map[string]bool{}
	for _, rec := range mf.Records {
		if len(rec.AppliedScopes) == 0 {
			_, caps := targetCapabilitiesAndGroup(rec.TargetID)
			for _, c := range caps {
				remainingScopes[c] = true
			}
		} else {
			for _, sc := range skinCanonicalScopes {
				if rec.AppliedScopes[sc] {
					remainingScopes[sc] = true
				}
			}
		}
	}

	if st.AppliedScopes == nil {
		st.AppliedScopes = map[string]bool{}
	}
	diy := LoadSkinDIYConfig()
	def := DefaultSkinDIYConfig()
	diyDirty := false

	for _, sc := range skinCanonicalScopes {
		if !scopes.Has(sc) || remainingScopes[sc] {
			continue
		}
		delete(st.AppliedScopes, sc)
		st.ActiveSuiteID = ""
		switch sc {
		case "theme":
			st.ActivePack = ""
			diy.PackID = ""
			diy.AccentOverride = ""
			diy.Palette = nil
			diy.CustomCSS = ""
			diyDirty = true
		case "wallpaper":
			st.ActiveWallpaperID = ""
			diy.WallpaperPreset = ""
			diy.WallpaperURL = ""
			diy.WallpaperFit = def.WallpaperFit
			diy.BgOpacity = def.BgOpacity
			diyDirty = true
		case "splash":
			st.ActiveSplashID = ""
			bannerP := filepath.Join(SkinDataRootDir(), "cli-banner.txt")
			if fsutil.Exists(bannerP) {
				_ = os.Remove(bannerP)
			}
			if scopes.All {
				diy.SplashEnabled = def.SplashEnabled
			} else {
				diy.SplashEnabled = false
			}
			diy.SplashPreset = def.SplashPreset
			diy.SplashMediaURL = ""
			diy.SplashMediaDataURL = ""
			diy.CLIBannerEnabled = false
			diy.CliBannerStyle = "none"
			diyDirty = true
		case "editor":
			diy.FontFamily = ""
			diy.FontSize = def.FontSize
			diy.FontLigatures = def.FontLigatures
			diy.SmoothCursor = false
			diy.WindowAcrylic = false
			diy.RetroCRT = false
			diy.CursorShape = def.CursorShape
			diyDirty = true
		case "terminal":
			diy.StatuslineStyle = def.StatuslineStyle
			diy.StatuslineModules = append([]string(nil), def.StatuslineModules...)
			diy.PromptEngine = "off"
			diyDirty = true
		case "sound":
			diy.SoundEnabled = false
			diy.SoundPack = "off"
			diyDirty = true
		}
	}

	// 同步清理其所有关联模块均已彻底卸载的创意工坊已装标记，杜绝刷新后卡片状态复活
	if len(st.InstalledWorkshopIDs) > 0 {
		var keptWS []string
		for _, wsID := range st.InstalledWorkshopIDs {
			wsSc := st.WorkshopItemScopes[wsID]
			stillActive := false
			if len(wsSc) == 0 {
				stillActive = len(remainingScopes) > 0 && !scopes.All
			} else {
				parsedWS := ParseSkinScopes(wsSc)
				for _, sc := range skinCanonicalScopes {
					if parsedWS.Has(sc) && remainingScopes[sc] {
						stillActive = true
						break
					}
				}
			}
			if stillActive {
				keptWS = append(keptWS, wsID)
			} else if st.WorkshopItemScopes != nil {
				delete(st.WorkshopItemScopes, wsID)
			}
		}
		st.InstalledWorkshopIDs = keptWS
	}

	if scopes.All && len(remainingScopes) == 0 {
		st.ActivePack = ""
		st.ActiveSuiteID = ""
		st.ActiveWallpaperID = ""
		st.ActiveSplashID = ""
		st.AppliedScopes = map[string]bool{}
		st.InstalledWorkshopIDs = nil
		st.WorkshopItemScopes = map[string][]string{}
		st.IncludeElectron = false
	}

	if len(st.InstalledWorkshopIDs) == 0 {
		if diy.InstalledWorkshopID != "" && (scopes.All || !explicit || hasExplicitScopes) {
			diy.InstalledWorkshopID = ""
			diyDirty = true
		}
	} else if diy.InstalledWorkshopID != "" {
		foundCur := false
		for _, id := range st.InstalledWorkshopIDs {
			if id == diy.InstalledWorkshopID {
				foundCur = true
				break
			}
		}
		if !foundCur {
			diy.InstalledWorkshopID = st.InstalledWorkshopIDs[len(st.InstalledWorkshopIDs)-1]
			diyDirty = true
		}
	}

	if diyDirty {
		_, _ = SaveSkinDIYConfig(diy)
	}
	_ = saveSkinPersistedState(st)

	if len(restored) > 0 {
		host.EmitLog(fmt.Sprintf("已清理/还原外观配置（%s）: %s", strings.Join(scopes.List, "+"), strings.Join(restored, ", ")), "ok")
	}

	return map[string]any{
		"ok":       len(errs) == 0,
		"scopes":   scopes.List,
		"restored": restored,
		"errors":   errs,
		"state":    buildSkinsStateMap(),
	}
}
