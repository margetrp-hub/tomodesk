package skins

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ohlao/tomodesk/internal/core/clientpaths"
	"github.com/ohlao/tomodesk/internal/core/fsutil"
	"github.com/ohlao/tomodesk/internal/core/textutil"
	"github.com/ohlao/tomodesk/internal/features/platforms"
)

// ---------- A. 模块化下发与一键卸载 Scope 解析引擎 ----------

var skinCanonicalScopes = []string{"theme", "wallpaper", "splash", "editor", "terminal", "sound"}

type skinScopeSet struct {
	All       bool
	Theme     bool
	Wallpaper bool
	Splash    bool
	Editor    bool
	Terminal  bool
	Sound     bool
	List      []string
}

func AllSkinScopeSet() skinScopeSet {
	return skinScopeSet{
		All:       true,
		Theme:     true,
		Wallpaper: true,
		Splash:    true,
		Editor:    true,
		Terminal:  true,
		Sound:     true,
		List:      []string{"all"},
	}
}

func ParseSkinScopes(raw []string) skinScopeSet {
	if len(raw) == 0 {
		return AllSkinScopeSet()
	}
	var s skinScopeSet
	for _, item := range raw {
		for _, part := range strings.Split(item, ",") {
			tok := strings.ToLower(strings.TrimSpace(part))
			switch tok {
			case "":
				continue
			case "all", "*", "suite", "full":
				return AllSkinScopeSet()
			case "theme", "color", "colors", "palette":
				s.Theme = true
			case "wallpaper", "background", "bg":
				s.Wallpaper = true
			case "splash", "boot", "banner":
				s.Splash = true
			case "editor", "font", "cursor", "acrylic", "feel":
				s.Editor = true
			case "terminal", "statusline", "prompt", "cli":
				s.Terminal = true
			case "sound", "audio", "sfx":
				s.Sound = true
			}
		}
	}
	var list []string
	if s.Theme {
		list = append(list, "theme")
	}
	if s.Wallpaper {
		list = append(list, "wallpaper")
	}
	if s.Splash {
		list = append(list, "splash")
	}
	if s.Editor {
		list = append(list, "editor")
	}
	if s.Terminal {
		list = append(list, "terminal")
	}
	if s.Sound {
		list = append(list, "sound")
	}
	if len(list) == 0 {
		return AllSkinScopeSet()
	}
	if len(list) == len(skinCanonicalScopes) {
		s.All = true
	}
	s.List = list
	return s
}

func (s skinScopeSet) Has(capName string) bool {
	if s.All {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(capName)) {
	case "theme":
		return s.Theme
	case "wallpaper":
		return s.Wallpaper
	case "splash":
		return s.Splash
	case "editor":
		return s.Editor
	case "terminal":
		return s.Terminal
	case "sound":
		return s.Sound
	}
	return false
}

func (s skinScopeSet) IntersectsCapabilities(caps []string) bool {
	if s.All {
		return true
	}
	for _, c := range caps {
		if s.Has(c) {
			return true
		}
	}
	return false
}

func defaultScopesForWorkshopKind(kind string) []string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "wallpaper", "background":
		return []string{"wallpaper"}
	case "splash":
		return []string{"splash"}
	case "sound":
		return []string{"sound"}
	case "prompt":
		return []string{"terminal", "splash"}
	case "statusline-preset":
		return []string{"terminal"}
	case "terminal":
		return []string{"terminal", "editor", "sound"}
	case "font":
		return []string{"editor"}
	case "opencode-theme", "theme":
		return []string{"theme"}
	default: // suite, desktop-skin, terminal-diy, profile, bundle
		return []string{"all"}
	}
}

// mergeDIYByScopes 严格仅将用户勾选的 scopes 对应字段从 src 合入 cur，未勾选部件 100% 保持 cur 原状绝不串味污染。
func mergeDIYByScopes(cur, src SkinDIYConfig, scopes skinScopeSet) SkinDIYConfig {
	if scopes.All {
		out := src
		if out.InstalledWorkshopID == "" {
			out.InstalledWorkshopID = cur.InstalledWorkshopID
		}
		return NormalizeSkinDIYConfig(out)
	}
	out := cur
	if scopes.Theme {
		if strings.TrimSpace(src.PackID) != "" {
			out.PackID = src.PackID
		}
		out.AccentOverride = src.AccentOverride
		if src.Palette != nil {
			cp := *src.Palette
			out.Palette = &cp
		} else {
			out.Palette = nil
		}
		out.CustomCSS = src.CustomCSS
	}
	if scopes.Wallpaper {
		out.WallpaperPreset = src.WallpaperPreset
		out.WallpaperURL = src.WallpaperURL
		out.ChatWallpaperURL = src.ChatWallpaperURL
		out.WallpaperFit = src.WallpaperFit
		out.ChatColumnStyle = src.ChatColumnStyle
		out.BadgeCode = src.BadgeCode
		out.BadgeLabel = src.BadgeLabel
		out.HomeChatSplit = src.HomeChatSplit
		out.BgOpacity = src.BgOpacity
		out.GlassBlur = src.GlassBlur
	}
	if scopes.Splash {
		out.SplashEnabled = src.SplashEnabled
		out.SplashPreset = src.SplashPreset
		out.SplashDurationMs = src.SplashDurationMs
		out.SplashTitle = src.SplashTitle
		out.SplashHero = src.SplashHero
		out.SplashRoster = append([]string(nil), src.SplashRoster...)
		out.SplashMediaDataURL = src.SplashMediaDataURL
		out.SplashMediaURL = src.SplashMediaURL
		out.CLIBannerEnabled = src.CLIBannerEnabled
		out.CliBannerStyle = src.CliBannerStyle
	}
	if scopes.Editor {
		out.FontFamily = src.FontFamily
		out.FontSize = src.FontSize
		out.FontLigatures = src.FontLigatures
		out.BorderRadius = src.BorderRadius
		out.SmoothCursor = src.SmoothCursor
		out.WindowAcrylic = src.WindowAcrylic
		out.RetroCRT = src.RetroCRT
		out.CursorShape = src.CursorShape
	}
	if scopes.Terminal {
		out.StatuslineStyle = src.StatuslineStyle
		out.StatuslineModules = append([]string(nil), src.StatuslineModules...)
		out.PromptEngine = src.PromptEngine
	}
	if scopes.Sound {
		out.SoundEnabled = src.SoundEnabled
		out.SoundPack = src.SoundPack
		out.SoundEvents = append([]string(nil), src.SoundEvents...)
	}
	return NormalizeSkinDIYConfig(out)
}

func suiteToDIYConfig(suite craftSuiteDTO, base SkinDIYConfig) SkinDIYConfig {
	cand := base
	cand.PackID = suite.PackID
	cand.AccentOverride = ""
	cand.Palette = nil
	cand.CustomCSS = ""
	cand.WallpaperPreset = suite.WallpaperPreset
	cand.WallpaperURL = ""
	cand.WallpaperFit = FirstNonEmptyStr(suite.WallpaperFit, "cover")
	cand.ChatColumnStyle = FirstNonEmptyStr(suite.ChatColumnStyle, "stardust")
	cand.BadgeCode = suite.BadgeCode
	cand.BadgeLabel = suite.BadgeLabel
	cand.HomeChatSplit = suite.HomeChatSplit
	if suite.BgOpacity >= 50 && suite.BgOpacity <= 100 {
		cand.BgOpacity = suite.BgOpacity
	}
	if suite.GlassBlur >= 0 && suite.GlassBlur <= 24 {
		cand.GlassBlur = suite.GlassBlur
	}
	cand.SplashEnabled = true
	cand.SplashPreset = FirstNonEmptyStr(suite.SplashPreset, "minimal-fade")
	cand.SplashHero = FirstNonEmptyStr(suite.SplashHero, "auto")
	cand.SplashTitle = FirstNonEmptyStr(suite.SplashTitle, suite.Name)
	cand.CliBannerStyle = FirstNonEmptyStr(suite.CliBannerStyle, "minimal")
	cand.CLIBannerEnabled = cand.CliBannerStyle != "none"
	cand.FontFamily = suite.FontFamily
	cand.FontLigatures = true
	cand.SmoothCursor = suite.SmoothCursor
	cand.WindowAcrylic = suite.WindowAcrylic
	cand.CursorShape = FirstNonEmptyStr(suite.CursorShape, "bar")
	cand.StatuslineStyle = FirstNonEmptyStr(suite.StatuslineStyle, "pill")
	cand.SoundPack = FirstNonEmptyStr(suite.SoundPack, "off")
	cand.SoundEnabled = cand.SoundPack != "off"
	if suite.PromptEngine != "" {
		cand.PromptEngine = suite.PromptEngine
	}
	return NormalizeSkinDIYConfig(cand)
}

func targetCapabilitiesAndGroup(targetID string) (group string, caps []string) {
	switch targetID {
	case "antigravity":
		return "desktop", []string{"theme", "wallpaper", "splash", "editor"}
	case "cursor":
		return "desktop", []string{"theme", "wallpaper", "editor"}
	case "vscode":
		return "desktop", []string{"theme", "wallpaper", "editor"}
	case "windows-terminal":
		return "desktop", []string{"theme", "wallpaper", "editor"}
	case "cherry":
		return "desktop", []string{"theme", "wallpaper"}
	case "nisoo":
		return "desktop", []string{"theme", "wallpaper"}
	case "opencode-electron", "codex-electron":
		return "desktop", []string{"theme", "wallpaper", "splash", "editor"}
	case "claude":
		// 诚实口径：只有深/浅真生效。状态栏/音效/开屏只写 ohlaoSkin
		// 元数据无人消费，不再宣称能力（方法说明书里标 nominal）。
		return "cli", []string{"theme"}
	case "zed":
		return "desktop", []string{"theme", "editor"}
	case "qwen":
		return "cli", []string{"theme"}
	case "kimi":
		return "cli", []string{"theme"}
	case "codex":
		return "cli", []string{"theme"}
	case "gemini":
		return "cli", []string{"theme"}
	case "opencode":
		return "cli", []string{"theme", "editor"}
	case "pi":
		return "cli", []string{"theme", "editor"}
	case "powershell", "starship", "oh-my-posh", "prompt":
		return "cli", []string{"terminal"}
	}
	return "cli", []string{"theme"}
}

// resolveEffectiveWallpaperSource 返回当前 DIY 配置对应的本地图片绝对路径（若为内置预设则自动按需生成 1280x800 PNG）与安全 CSS URI。
func resolveEffectiveWallpaperSource(diy SkinDIYConfig) (localPath string, cssURI string) {
	preset := strings.ToLower(strings.TrimSpace(diy.WallpaperPreset))
	if preset != "" && preset != "custom" {
		if p, err := EnsureBuiltinWallpaperPNG(preset); err == nil && p != "" {
			return p, wallpaperURLForCSS(p)
		}
	}
	if strings.TrimSpace(diy.WallpaperURL) != "" {
		clean := SanitizeSkinWallpaperURL(diy.WallpaperURL)
		if clean == "" {
			return "", ""
		}
		if lp := localFilePathFromMediaRef(clean); lp != "" {
			return lp, wallpaperURLForCSS(lp)
		}
		return "", wallpaperURLForCSS(clean)
	}
	return "", ""
}

// ---------- B. 原字段无损快照辅助 ----------

func ensureBackupFieldMaps(rec *skinBackupRecord) {
	if rec.RecordedOrigFields == nil {
		rec.RecordedOrigFields = map[string]bool{}
	}
	if rec.OrigPresentFields == nil {
		rec.OrigPresentFields = map[string]bool{}
	}
	if rec.OrigRawFields == nil {
		rec.OrigRawFields = map[string]string{}
	}
	if rec.AppliedScopes == nil {
		rec.AppliedScopes = map[string]bool{}
	}
}

func recordOrigJSONCFieldOnce(rec *skinBackupRecord, ns, doc, key string) {
	ensureBackupFieldMaps(rec)
	mapKey := ns + key
	if rec.RecordedOrigFields[mapKey] {
		return
	}
	rec.RecordedOrigFields[mapKey] = true
	if rawVal, ok := skinJSONCGetRawField(doc, key); ok {
		rec.OrigPresentFields[mapKey] = true
		rec.OrigRawFields[mapKey] = rawVal
	} else {
		rec.OrigPresentFields[mapKey] = false
	}
}

func restoreOrDeleteRecordedJSONCField(doc string, rec skinBackupRecord, ns, key, defaultIndent string) (string, error) {
	mapKey := ns + key
	if rec.OrigPresentFields != nil && rec.OrigPresentFields[mapKey] {
		if origRaw, ok := rec.OrigRawFields[mapKey]; ok && strings.TrimSpace(origRaw) != "" {
			return skinJSONCSetRawField(doc, key, origRaw, defaultIndent)
		}
	}
	return skinJSONCDeleteField(doc, key)
}

func markTargetScopesApplied(rec *skinBackupRecord, scopes skinScopeSet, caps []string) {
	ensureBackupFieldMaps(rec)
	for _, c := range caps {
		if scopes.Has(c) {
			rec.AppliedScopes[c] = true
		}
	}
}

func markTargetScopesRemoved(rec *skinBackupRecord, scopes skinScopeSet) bool {
	if rec.AppliedScopes == nil {
		return false
	}
	if scopes.All {
		rec.AppliedScopes = map[string]bool{}
		return false
	}
	for _, sName := range scopes.List {
		delete(rec.AppliedScopes, sName)
	}
	for _, active := range rec.AppliedScopes {
		if active {
			return true
		}
	}
	return false
}

// ---------- C. 分段可拆卸 CSS 组装引擎 ([ohlao:theme|editor|wallpaper|splash]) ----------

func extractScopedCSSSubBlock(fullBlock, sec string) string {
	startTag := "/* [ohlao:" + sec + "] */"
	endTag := "/* [/ohlao:" + sec + "] */"
	sIdx := strings.Index(fullBlock, startTag)
	if sIdx < 0 {
		return ""
	}
	rest := fullBlock[sIdx:]
	eIdx := strings.Index(rest, endTag)
	if eIdx < 0 {
		return ""
	}
	return rest[:eIdx+len(endTag)]
}

func extractOuterSkinCSSBlock(doc string) string {
	sIdx := strings.Index(doc, skinCSSMarkerStart)
	if sIdx < 0 {
		return ""
	}
	rest := doc[sIdx:]
	eIdx := strings.Index(rest, skinCSSMarkerEnd)
	if eIdx < 0 {
		return ""
	}
	return rest[:eIdx+len(skinCSSMarkerEnd)]
}

func buildCSSSubBlockTheme(p CraftSkinPack, diy SkinDIYConfig) string {
	var b strings.Builder
	b.WriteString("/* [ohlao:theme] */\n")
	fmt.Fprintf(&b, `/* OHLAO Craft Multi-Skin & DIY Engine: %s (%s) */
:root, html, body, [data-theme], [data-ds-theme-source] {
  --ohlao-skin-id: "%s";
  --ohlao-bg: %s !important;
  --ohlao-surface: %s !important;
  --ohlao-card: %s !important;
  --ohlao-fg: %s !important;
  --ohlao-muted: %s !important;
  --ohlao-accent: %s !important;
  --ohlao-accent-fg: %s !important;
  --ohlao-border: %s !important;
  --ohlao-selection: %s !important;
  --background: %s;
  --foreground: %s;
  --card: %s;
  --sidebar: %s;
  --primary: %s;
  --primary-foreground: %s;
  --border: %s;
  color-scheme: %s;
}
body {
  background-color: %s;
  color: %s;
}
::selection {
  background: %s;
}`,
		p.ID, p.Name, p.ID,
		p.Background, p.Surface, p.Card, p.Foreground, p.Muted,
		p.Accent, p.AccentForeground, p.Border, p.SelectionBg,
		p.Background, p.Foreground, p.Card, p.Surface,
		p.Accent, p.AccentForeground, p.Border, p.Mode,
		p.Background, p.Foreground, p.SelectionBg,
	)
	if safeCSS := SanitizeSkinCustomCSS(diy.CustomCSS); safeCSS != "" {
		fmt.Fprintf(&b, "\n/* User DIY Custom CSS */\n%s", safeCSS)
	}
	b.WriteString("\n/* [/ohlao:theme] */")
	return b.String()
}

func buildCSSSubBlockEditor(diy SkinDIYConfig) string {
	var b strings.Builder
	b.WriteString("/* [ohlao:editor] */")
	ligRule := "none"
	if diy.FontLigatures {
		ligRule = "contextual"
	}
	if diy.FontFamily != "" {
		fmt.Fprintf(&b, "\ncode, pre, kbd, .monaco-editor, .xterm, [class*=\"mono\"] {\n  font-family: '%s', ui-monospace, Consolas, monospace !important;\n  font-variant-ligatures: %s;\n}", diy.FontFamily, ligRule)
	} else {
		fmt.Fprintf(&b, "\ncode, pre, .monaco-editor {\n  font-variant-ligatures: %s;\n}", ligRule)
	}
	if diy.FontSize >= 12 && diy.FontSize <= 18 {
		fmt.Fprintf(&b, "\n:root { --ohlao-font-size: %dpx; --ag-chat-font-size: %dpx; }", diy.FontSize, diy.FontSize)
	}
	if diy.BorderRadius >= 0 && diy.BorderRadius <= 18 {
		fmt.Fprintf(&b, "\n:root { --radius: %dpx; --ohlao-radius: %dpx; }", diy.BorderRadius, diy.BorderRadius)
	}
	if diy.GlassBlur > 0 {
		fmt.Fprintf(&b, "\n:root { --ohlao-glass-blur: %dpx; }", diy.GlassBlur)
	}
	if diy.SmoothCursor {
		b.WriteString("\n.monaco-editor .cursors-layer > .cursor {\n  transition: all 80ms cubic-bezier(0.22, 1, 0.36, 1) !important;\n}")
	}
	if diy.WindowAcrylic {
		b.WriteString("\n:root { --ohlao-window-acrylic: 1; }\n.monaco-workbench .part.sidebar, .monaco-workbench .part.panel {\n  backdrop-filter: blur(14px) saturate(1.12);\n}")
	}
	if diy.RetroCRT {
		b.WriteString("\nbody::after {\n  content: \"\";\n  position: fixed;\n  inset: 0;\n  pointer-events: none;\n  z-index: 9998;\n  background: repeating-linear-gradient(0deg, rgba(0,0,0,0.08) 0px, rgba(0,0,0,0.08) 1px, transparent 1px, transparent 3px);\n}")
	}
	b.WriteString("\n/* [/ohlao:editor] */")
	return b.String()
}

func wallpaperFitCSSRules(fit string) (bgSize, bgPos string) {
	switch strings.ToLower(strings.TrimSpace(fit)) {
	case "contain":
		return "contain", "center center"
	case "bottom-right":
		return "auto 72%", "right bottom"
	default:
		return "cover", "center center"
	}
}

func buildCSSSubBlockWallpaper(diy SkinDIYConfig) string {
	_, wpURI := resolveEffectiveWallpaperSource(diy)
	if wpURI == "" && (diy.BgOpacity <= 0 || diy.BgOpacity >= 100) {
		return ""
	}
	var b strings.Builder
	b.WriteString("/* [ohlao:wallpaper] */")
	if wpURI != "" {
		opFloat := float64(100-diy.BgOpacity) / 100.0
		if opFloat < 0.10 {
			opFloat = 0.18
		}
		if opFloat > 0.55 {
			opFloat = 0.55
		}
		bgSize, bgPos := wallpaperFitCSSRules(diy.WallpaperFit)
		fmt.Fprintf(&b, "\nbody::before {\n  content: \"\";\n  position: fixed;\n  inset: 0;\n  pointer-events: none;\n  z-index: 0;\n  background-image: url(\"%s\");\n  background-size: %s;\n  background-position: %s;\n  background-repeat: no-repeat;\n  opacity: %.2f;\n  filter: blur(%dpx);\n}", wpURI, bgSize, bgPos, opFloat, diy.GlassBlur/3)
	} else if diy.BgOpacity >= 50 && diy.BgOpacity < 100 {
		fmt.Fprintf(&b, "\n:root { --ohlao-bg-opacity: %.2f; }", float64(diy.BgOpacity)/100.0)
	}
	b.WriteString("\n/* [/ohlao:wallpaper] */")
	return b.String()
}

func buildCSSSubBlockSplash(diy SkinDIYConfig) string {
	var b strings.Builder
	b.WriteString("/* [ohlao:splash] */")
	if diy.SplashEnabled {
		dur := clampSkinInt(diy.SplashDurationMs, 800, 5000, 1600)
		fmt.Fprintf(&b, "\n:root { --ohlao-splash-enabled: 1; --ohlao-splash-preset: \"%s\"; --ohlao-splash-duration: %dms; }", diy.SplashPreset, dur)
		b.WriteString("\n@keyframes ohlaoBootFadeIn { from { opacity: 0.92; } to { opacity: 1; } }\n@media (prefers-reduced-motion: no-preference) { body { animation: ohlaoBootFadeIn 240ms ease-out 1; } }")
	} else {
		b.WriteString("\n:root { --ohlao-splash-enabled: 0; }")
	}
	b.WriteString("\n/* [/ohlao:splash] */")
	return b.String()
}

func injectOrReplaceScopedSkinCSS(orig string, p CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet) string {
	prevOuter := extractOuterSkinCSSBlock(orig)
	clean := stripSkinCSSBlock(orig)

	var sections []string
	// 1. theme
	if scopes.Theme {
		sections = append(sections, buildCSSSubBlockTheme(p, diy))
	} else if prev := extractScopedCSSSubBlock(prevOuter, "theme"); prev != "" {
		sections = append(sections, prev)
	}
	// 2. editor
	if scopes.Editor {
		sections = append(sections, buildCSSSubBlockEditor(diy))
	} else if prev := extractScopedCSSSubBlock(prevOuter, "editor"); prev != "" {
		sections = append(sections, prev)
	}
	// 3. wallpaper
	if scopes.Wallpaper {
		if wpSec := buildCSSSubBlockWallpaper(diy); wpSec != "" {
			sections = append(sections, wpSec)
		}
	} else if prev := extractScopedCSSSubBlock(prevOuter, "wallpaper"); prev != "" {
		sections = append(sections, prev)
	}
	// 4. splash
	if scopes.Splash {
		sections = append(sections, buildCSSSubBlockSplash(diy))
	} else if prev := extractScopedCSSSubBlock(prevOuter, "splash"); prev != "" {
		sections = append(sections, prev)
	}

	if len(sections) == 0 {
		return clean
	}
	block := skinCSSMarkerStart + "\n" + strings.Join(sections, "\n") + "\n" + skinCSSMarkerEnd
	if strings.TrimSpace(clean) == "" {
		return block + "\n"
	}
	if !strings.HasSuffix(clean, "\n") {
		clean += "\n"
	}
	return clean + "\n" + block + "\n"
}

func stripScopedSkinCSS(orig string, scopes skinScopeSet) string {
	if scopes.All {
		return stripSkinCSSBlock(orig)
	}
	prevOuter := extractOuterSkinCSSBlock(orig)
	if prevOuter == "" {
		return orig
	}
	clean := stripSkinCSSBlock(orig)
	var kept []string
	for _, sec := range []string{"theme", "editor", "wallpaper", "splash"} {
		if scopes.Has(sec) {
			continue
		}
		if sub := extractScopedCSSSubBlock(prevOuter, sec); sub != "" {
			kept = append(kept, sub)
		}
	}
	if len(kept) == 0 {
		return clean
	}
	block := skinCSSMarkerStart + "\n" + strings.Join(kept, "\n") + "\n" + skinCSSMarkerEnd
	if strings.TrimSpace(clean) == "" {
		return block + "\n"
	}
	if !strings.HasSuffix(clean, "\n") {
		clean += "\n"
	}
	return clean + "\n" + block + "\n"
}

// ---------- D. Antigravity 原生主题插件 (~/.gemini/config/plugins/ohlao-craft-themes) ----------

func AgNativeThemePluginDir() string {
	if custom := strings.TrimSpace(os.Getenv("AG_SKIN_AG_PLUGIN_DIR")); custom != "" {
		return custom
	}
	return filepath.Join(host.HomeDir(), ".gemini", "config", "plugins", "ohlao-craft-themes")
}

func cleanAGPluginWallpaperAssets(assetsDir, keepFile string) {
	entries, err := os.ReadDir(assetsDir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		low := strings.ToLower(name)
		if (strings.HasPrefix(low, "wallpaper.") || strings.HasPrefix(low, "chat-wallpaper.") || low == "chat-column.svg" || low == "chat-backdrop.svg") && name != keepFile {
			_ = os.Remove(filepath.Join(assetsDir, name))
		}
	}
}

func buildAntigravityThemeSeeds(pack CraftSkinPack) map[string]any {
	bg := FirstNonEmptyStr(SanitizeSkinHexColor(pack.Background), "#1B1C20")
	fg := FirstNonEmptyStr(SanitizeSkinHexColor(pack.Foreground), "#D4D7DF")
	primary := FirstNonEmptyStr(SanitizeSkinHexColor(pack.Accent), "#4C7CF0")
	primaryFg := FirstNonEmptyStr(SanitizeSkinHexColor(pack.AccentForeground), "#FFFFFF")
	sidebar := FirstNonEmptyStr(SanitizeSkinHexColor(pack.Surface), bg)
	card := FirstNonEmptyStr(SanitizeSkinHexColor(pack.Card), sidebar)
	border := FirstNonEmptyStr(SanitizeSkinHexColor(pack.Border), "#E4E4E7")
	link := FirstNonEmptyStr(SanitizeSkinHexColor(pack.Secondary), primary)
	success := FirstNonEmptyStr(SanitizeSkinHexColor(pack.Success), "#16A34A")
	warning := FirstNonEmptyStr(SanitizeSkinHexColor(pack.Warning), "#D97706")
	errCol := FirstNonEmptyStr(SanitizeSkinHexColor(pack.Error), "#DC2626")

	var homeGlow, cardBorder, sidebarStrong, cardStrong, borderStrong, cardBorderStrong string
	if pack.Mode == "dark" {
		homeGlow = primary + "18"
		cardBorder = border + "CC"
		sidebarStrong = skinDarkenHex(sidebar, 0.08)
		cardStrong = skinLightenHex(card, 0.08)
		borderStrong = skinLightenHex(border, 0.16)
		cardBorderStrong = primary + "48"
	} else {
		homeGlow = primary + "14"
		cardBorder = border + "E6"
		sidebarStrong = skinDarkenHex(sidebar, 0.04)
		cardStrong = skinDarkenHex(card, 0.02)
		borderStrong = skinDarkenHex(border, 0.14)
		cardBorderStrong = skinDarkenHex(border, 0.18)
	}

	return map[string]any{
		"background":        bg,
		"foreground":        fg,
		"primary":           primary,
		"primaryForeground": primaryFg,
		"codeForeground":    fg,
		"sidebar":           sidebar,
		"card":              card,
		"homeGlow":          homeGlow,
		"border":            border,
		"cardBorder":        cardBorder,
		"link":              link,
		"success":           success,
		"warning":           warning,
		"error":             errCol,
		"sidebarStrong":     sidebarStrong,
		"cardStrong":        cardStrong,
		"borderStrong":      borderStrong,
		"cardBorderStrong":  cardBorderStrong,
	}
}

func buildAntigravityPrismSyntax(pack CraftSkinPack) map[string]any {
	s := pack.Syntax
	return map[string]any{
		"comment":     FirstNonEmptyStr(s.Comment, pack.Muted, "#71717A"),
		"punctuation": FirstNonEmptyStr(s.Punctuation, s.Operator, pack.Muted, "#52525B"),
		"property":    FirstNonEmptyStr(s.Property, s.Tag, pack.Accent),
		"deleted":     FirstNonEmptyStr(s.DiffRemoved, pack.Error, "#DC2626"),
		"inserted":    FirstNonEmptyStr(s.DiffAdded, pack.Success, "#15803D"),
		"tag":         FirstNonEmptyStr(s.Tag, s.Keyword, pack.Accent),
		"constant":    FirstNonEmptyStr(s.Constant, s.Number, pack.Secondary),
		"number":      FirstNonEmptyStr(s.Number, s.Constant, pack.Warning),
		"string":      FirstNonEmptyStr(s.String, pack.Success),
		"attrName":    FirstNonEmptyStr(s.Property, s.Variable, pack.Secondary),
		"builtin":     FirstNonEmptyStr(s.Function, s.Type, pack.Accent),
		"operator":    FirstNonEmptyStr(s.Operator, s.Punctuation, pack.Foreground),
		"variable":    FirstNonEmptyStr(s.Variable, pack.Foreground),
		"attrValue":   FirstNonEmptyStr(s.String, s.Constant, pack.Success),
		"keyword":     FirstNonEmptyStr(s.Keyword, pack.Accent),
		"function":    FirstNonEmptyStr(s.Function, pack.Accent),
		"className":   FirstNonEmptyStr(s.Type, s.Function, pack.Secondary),
		"regex":       FirstNonEmptyStr(s.Number, s.String, pack.Warning),
	}
}

func buildOhlaoComposerPetManifestConfig(pack CraftSkinPack) map[string]any {
	lightAccent := "#18181B"
	lightGlint := "#2563EB"
	darkAccent := "#4C7CF0"
	darkGlint := "#E2C07D"
	if pack.Mode == "light" && SanitizeSkinHexColor(pack.Accent) != "" {
		lightAccent = SanitizeSkinHexColor(pack.Accent)
		if sec := SanitizeSkinHexColor(pack.Secondary); sec != "" {
			lightGlint = sec
		}
	} else if pack.Mode == "dark" && SanitizeSkinHexColor(pack.Accent) != "" {
		darkAccent = SanitizeSkinHexColor(pack.Accent)
		if sec := SanitizeSkinHexColor(pack.Secondary); sec != "" {
			darkGlint = sec
		}
	}
	return map[string]any{
		"version":       1,
		"name":          "OHLAO 伴游精灵",
		"sprite":        "assets/ohlao-pet.png",
		"sheetLayout":   "single-5x8",
		"rendering":     "pixelated",
		"displaySize":   46,
		"narrowSize":    38,
		"facing":        "left",
		"groundOffsetY": 9,
		"palette": map[string]any{
			"light": map[string]string{
				"water": lightAccent,
				"glint": lightGlint,
				"paper": "#FFFFFF",
				"ink":   "#18181B",
			},
			"dark": map[string]string{
				"water": darkAccent,
				"glint": darkGlint,
				"paper": "#1B1C20",
				"ink":   "#E4E7EF",
			},
		},
		"effects": map[string]bool{
			"ripple":        true,
			"bubbles":       false,
			"subagentSquad": true,
		},
		"captions": map[string]any{
			"zh-CN": map[string]string{
				"sleep":        "小憩片刻…",
				"typing":       "准备开始这一轮？",
				"thinking":     "思考中…",
				"deepThinking": "深度思考 · {sec}s",
				"idea":         "思路清楚，开始执行",
				"replying":     "生成回复中…",
				"replySpeed":   "输出中 · {tps}",
				"replyTurbo":   "高速输出 · {tps}",
				"waitConfirm":  "等你确认一下",
				"compacting":   "整理上下文中…",
				"switching":    "切换节点重试中…",
				"switched":     "已切换节点继续",
				"toolFallback": "调用工具中",
				"working":      "处理中…",
				"retrying":     "重试中…",
				"errQuota":     "额度已用完",
				"errRate":      "触发限流 (429)",
				"errCtx":       "上下文已满",
				"errAuth":      "鉴权失效",
				"errBusy":      "上游服务繁忙",
				"errNet":       "网络连接中断",
				"errGeneric":   "请求出错",
			},
			"en": map[string]string{
				"sleep":        "Resting…",
				"typing":       "Ready for the next task?",
				"thinking":     "Thinking…",
				"deepThinking": "Deep thinking · {sec}s",
				"idea":         "Plan ready, moving on",
				"replying":     "Replying…",
				"replySpeed":   "Replying · {tps}",
				"replyTurbo":   "Fast output · {tps}",
				"waitConfirm":  "Needs your confirmation",
				"compacting":   "Compacting context…",
				"switching":    "Switching route…",
				"switched":     "Route switched",
				"toolFallback": "Running tool",
				"working":      "Working…",
				"retrying":     "Retrying…",
				"errQuota":     "Quota exhausted",
				"errRate":      "Rate limited (429)",
				"errCtx":       "Context full",
				"errAuth":      "Auth failed",
				"errBusy":      "Upstream busy",
				"errNet":       "Network lost",
				"errGeneric":   "Request failed",
			},
		},
	}
}

func SyncAntigravityNativeThemePlugin(pack CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet) error {
	if !scopes.Theme && !scopes.Wallpaper {
		return nil
	}
	pluginDir := AgNativeThemePluginDir()
	themesDir := filepath.Join(pluginDir, "themes")
	assetsDir := filepath.Join(pluginDir, "assets")
	themeFile := filepath.Join(themesDir, "ohlao-craft-active.json")
	manifestFile := filepath.Join(pluginDir, "plugin.json")

	// 读取已有插件主题 JSON，以便仅更新 wallpaper 时保留既有色板，或仅更新 theme 时保留既有壁纸
	var existingDoc map[string]any
	if raw, err := os.ReadFile(themeFile); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &existingDoc)
	}

	if err := os.MkdirAll(themesDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		return err
	}
	// 生成并落盘 512x320 (single-5x8) 透明像素精灵图 assets/ohlao-pet.png（体积 <= 64 KiB）
	if !diy.ComposerPetDisabled {
		petPNG := renderOhlaoComposerPetSpritePNG(pack)
		if len(petPNG) > 0 {
			_ = fsutil.AtomicWriteFile(filepath.Join(assetsDir, "ohlao-pet.png"), petPNG, 0o644)
		}
	} else {
		_ = os.Remove(filepath.Join(assetsDir, "ohlao-pet.png"))
	}

	tplMeta := buildOhlaoTemplateMetaMap(diy, pack.Mode)
	manifestDoc := map[string]any{
		"name":        "ohlao-craft-themes",
		"displayName": "OHLAO Craft Studio",
		"version":     host.Version(),
		"description": "OHLAO Craft Studio 主题、动态聊天列与输入框伴游精灵联动插件",
		"author": map[string]string{
			"name": "OHLAO Craft",
			"url":  "https://craft.ohlaoai.com",
		},
		"i18n": map[string]any{
			"zh-CN": map[string]any{
				"displayName": "OHLAO Craft 主题工坊",
				"description": "OHLAO Craft 主题配色、动态星轨聊天列与输入框像素伙伴联动插件。",
			},
			"en": map[string]any{
				"displayName": "OHLAO Craft Themes",
				"description": "OHLAO Craft palettes, animated chat column emblem, and composer pet.",
			},
		},
		"ohlaoTemplate": tplMeta,
	}
	if !diy.ComposerPetDisabled {
		manifestDoc["composerPet"] = buildOhlaoComposerPetManifestConfig(pack)
	}
	manifestBytes, err := fsutil.MarshalJSONPrettyNoEscape(manifestDoc)
	if err != nil {
		return err
	}
	if err := fsutil.AtomicWriteFile(manifestFile, manifestBytes, 0o644); err != nil {
		return err
	}

	safeLabel := ensureNonReservedAGThemeLabel("OHLAO Craft · "+pack.Name, pack.Mode)
	doc := map[string]any{
		"id": "ohlao-craft-active",
	}
	if scopes.Theme || existingDoc == nil {
		doc["label"] = safeLabel
		doc["mode"] = pack.Mode
		doc["seeds"] = buildAntigravityThemeSeeds(pack)
		doc["syntax"] = buildAntigravityPrismSyntax(pack)
		if scopes.Theme {
			doc["ohlaoThemeActive"] = true
		} else {
			doc["ohlaoThemeActive"] = false
		}
	} else {
		for _, k := range []string{"label", "mode", "seeds", "syntax", "ohlaoThemeActive"} {
			if v, ok := existingDoc[k]; ok {
				doc[k] = v
			}
		}
	}

	if scopes.Wallpaper {
		localWP, _ := resolveEffectiveWallpaperSource(diy)
		var localChatWP string
		if rawChat := strings.TrimSpace(diy.ChatWallpaperURL); rawChat != "" {
			if p, _, err := validateSafeLocalMediaFile(rawChat, false); err == nil && p != "" {
				localChatWP = p
			}
		}
		colStyle := sanitizeSkinChatColumnStyle(diy.ChatColumnStyle)
		opHome := 0.28
		if diy.BgOpacity > 0 && diy.BgOpacity < 100 {
			opHome = math.Max(0.22, math.Min(0.48, float64(100-diy.BgOpacity)/100.0+0.18))
		}
		opHome = math.Round(opHome*100) / 100
		opChat := math.Max(0.08, math.Min(0.14, math.Round((opHome*0.36)*100)/100))

		wallpapers := map[string]any{}
		var homeAssetName, chatAssetName string

		if localWP != "" && fsutil.Exists(localWP) {
			ext := strings.ToLower(filepath.Ext(localWP))
			// Antigravity 原生插件 wallpapers 严格支持 .webp/.png/.jpg/.jpeg/.svg 且光栅图 <= 4MiB（不支持 .gif）
			if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" {
				if st, serr := os.Stat(localWP); serr == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= 4*1024*1024 {
					assetName := "wallpaper" + ext
					assetDst := filepath.Join(assetsDir, assetName)
					if fsutil.CopyFile(localWP, assetDst) == nil {
						homeAssetName = assetName
						relSrc := "assets/" + assetName
						wallpapers["home"] = map[string]any{
							"src":       relSrc,
							"rendering": "auto",
							"opacity":   opHome,
						}
					}
				}
			}
		}

		// 若用户单独上传了独立对话背景图，直接用于 wallpapers.chat；否则沿用分离柔和底纹或低透明主图
		if localChatWP != "" && fsutil.Exists(localChatWP) {
			ext := strings.ToLower(filepath.Ext(localChatWP))
			if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" {
				if st, serr := os.Stat(localChatWP); serr == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= 4*1024*1024 {
					cName := "chat-wallpaper" + ext
					if fsutil.CopyFile(localChatWP, filepath.Join(assetsDir, cName)) == nil {
						chatAssetName = cName
						wallpapers["chat"] = map[string]any{
							"src":       "assets/" + cName,
							"rendering": "auto",
							"opacity":   opHome,
						}
					}
				}
			}
		}

		cleanAGPluginWallpaperAssets(assetsDir, homeAssetName)
		if chatAssetName != "" {
			// cleanAGPluginWallpaperAssets 只保留了 homeAssetName，若同时有 chatAssetName 需重新确保存在
			if !fsutil.Exists(filepath.Join(assetsDir, chatAssetName)) && localChatWP != "" {
				_ = fsutil.CopyFile(localChatWP, filepath.Join(assetsDir, chatAssetName))
			}
		}

		if homeAssetName != "" || chatAssetName != "" {
			if _, hasChat := wallpapers["chat"]; !hasChat && homeAssetName != "" {
				if diy.HomeChatSplit {
					chatBackdropSVG := BuildOhlaoChatBackdropSVG(pack, colStyle)
					_ = fsutil.AtomicWriteFile(filepath.Join(assetsDir, "chat-backdrop.svg"), []byte(chatBackdropSVG), 0o644)
					wallpapers["chat"] = map[string]any{
						"src":       "assets/chat-backdrop.svg",
						"rendering": "auto",
						"opacity":   0.92,
					}
				} else {
					wallpapers["chat"] = map[string]any{
						"src":       "assets/" + homeAssetName,
						"rendering": "auto",
						"opacity":   opChat,
					}
				}
			}
			// colStyle == "none" 时彻底关闭侧栏装饰，只保留纯净壁纸
			if colStyle != "none" {
				chatColSVG := BuildOhlaoChatColumnSVGWithTemplate(pack, colStyle, diy.BadgeCode, diy.BadgeLabel)
				_ = fsutil.AtomicWriteFile(filepath.Join(assetsDir, "chat-column.svg"), []byte(chatColSVG), 0o644)
				wallpapers["chatColumn"] = map[string]any{
					"src":       "assets/chat-column.svg",
					"rendering": "auto",
					"opacity":   0.92,
				}
			} else {
				_ = os.Remove(filepath.Join(assetsDir, "chat-column.svg"))
			}
			doc["wallpapers"] = wallpapers
		} else {
			cleanAGPluginWallpaperAssets(assetsDir, "")
		}
	} else if existingDoc != nil {
		if wpVal, hasWP := existingDoc["wallpapers"]; hasWP && wpVal != nil {
			doc["wallpapers"] = wpVal
		}
	}

	outBytes, err := fsutil.MarshalJSONPrettyNoEscape(doc)
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteFile(themeFile, outBytes, 0o644)
}

func removeAntigravityNativeThemePluginScopes(scopes skinScopeSet) bool {
	pluginDir := AgNativeThemePluginDir()
	if !fsutil.Exists(pluginDir) {
		return false
	}
	if scopes.All || (scopes.Theme && scopes.Wallpaper) {
		_ = os.RemoveAll(pluginDir)
		return true
	}
	themeFile := filepath.Join(pluginDir, "themes", "ohlao-craft-active.json")
	assetsDir := filepath.Join(pluginDir, "assets")
	raw, err := os.ReadFile(themeFile)
	if err != nil {
		if scopes.Theme || scopes.Wallpaper {
			_ = os.RemoveAll(pluginDir)
			return true
		}
		return false
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		_ = os.RemoveAll(pluginDir)
		return true
	}

	changed := false
	if scopes.Wallpaper {
		if _, has := doc["wallpapers"]; has {
			delete(doc, "wallpapers")
			changed = true
		}
		cleanAGPluginWallpaperAssets(assetsDir, "")
		_ = os.Remove(assetsDir)
		themeActive, _ := doc["ohlaoThemeActive"].(bool)
		if !themeActive {
			_ = os.RemoveAll(pluginDir)
			return true
		}
	}
	if scopes.Theme {
		doc["ohlaoThemeActive"] = false
		if _, hasWP := doc["wallpapers"]; !hasWP {
			_ = os.RemoveAll(pluginDir)
			return true
		}
		changed = true
	}
	if changed {
		if b, merr := fsutil.MarshalJSONPrettyNoEscape(doc); merr == nil {
			_ = fsutil.AtomicWriteFile(themeFile, b, 0o644)
		}
	}
	return changed
}

// ---------- E. Cursor & VS Code 原生 JSONC 无损换肤与手术还原 ----------

func detectCursorSettingsPath() string {
	if custom := strings.TrimSpace(os.Getenv("AG_SKIN_CURSOR_SETTINGS")); custom != "" {
		return custom
	}
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(host.AppDataDir(), "Cursor", "User", "settings.json")
	case "darwin":
		return filepath.Join(host.HomeDir(), "Library", "Application Support", "Cursor", "User", "settings.json")
	default:
		return filepath.Join(host.HomeDir(), ".config", "Cursor", "User", "settings.json")
	}
}

func detectVSCodeSettingsPath() string {
	if custom := strings.TrimSpace(os.Getenv("AG_SKIN_VSCODE_SETTINGS")); custom != "" {
		return custom
	}
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(host.AppDataDir(), "Code", "User", "settings.json")
	case "darwin":
		return filepath.Join(host.HomeDir(), "Library", "Application Support", "Code", "User", "settings.json")
	default:
		return filepath.Join(host.HomeDir(), ".config", "Code", "User", "settings.json")
	}
}

func detectEditorAppInstalled(targetID, cfgPath string) bool {
	if fsutil.Exists(cfgPath) || fsutil.Exists(filepath.Dir(cfgPath)) {
		return true
	}
	if textutil.IsRunningUnderGoTest() {
		return false
	}
	if runtime.GOOS == "windows" {
		lad := strings.TrimSpace(clientpaths.LocalAppDataRoot())
		pf := strings.TrimSpace(os.Getenv("ProgramFiles"))
		if targetID == "cursor" {
			return (lad != "" && fsutil.Exists(filepath.Join(lad, "Programs", "cursor", "Cursor.exe"))) ||
				(pf != "" && fsutil.Exists(filepath.Join(pf, "Cursor", "Cursor.exe")))
		}
		return (lad != "" && fsutil.Exists(filepath.Join(lad, "Programs", "Microsoft VS Code", "Code.exe"))) ||
			(pf != "" && fsutil.Exists(filepath.Join(pf, "Microsoft VS Code", "Code.exe")))
	}
	if runtime.GOOS == "darwin" {
		if targetID == "cursor" {
			return fsutil.Exists("/Applications/Cursor.app")
		}
		return fsutil.Exists("/Applications/Visual Studio Code.app")
	}
	return false
}

func buildVSCodeColorCustomizations(p CraftSkinPack) map[string]string {
	return map[string]string{
		"editor.background":                p.Background,
		"editor.foreground":                p.Foreground,
		"editor.selectionBackground":       p.SelectionBg,
		"editorCursor.foreground":          p.Accent,
		"sideBar.background":               p.Surface,
		"sideBar.foreground":               p.Foreground,
		"sideBar.border":                   p.Border,
		"activityBar.background":           p.Surface,
		"activityBar.foreground":           p.Accent,
		"titleBar.activeBackground":        p.Surface,
		"titleBar.activeForeground":        p.Foreground,
		"statusBar.background":             p.Card,
		"statusBar.foreground":             p.Foreground,
		"statusBar.border":                 p.Border,
		"panel.background":                 p.Surface,
		"panel.border":                     p.Border,
		"editorGroupHeader.tabsBackground": p.Surface,
		"tab.activeBackground":             p.Card,
		"tab.activeForeground":             p.Foreground,
		"tab.inactiveBackground":           p.Surface,
		"tab.inactiveForeground":           p.Muted,
		"terminal.background":              p.Background,
		"terminal.foreground":              p.Foreground,
		"terminalCursor.foreground":        p.Accent,
		"terminal.ansiBlack":               p.ANSI.Black,
		"terminal.ansiRed":                 p.ANSI.Red,
		"terminal.ansiGreen":               p.ANSI.Green,
		"terminal.ansiYellow":              p.ANSI.Yellow,
		"terminal.ansiBlue":                p.ANSI.Blue,
		"terminal.ansiMagenta":             p.ANSI.Magenta,
		"terminal.ansiCyan":                p.ANSI.Cyan,
		"terminal.ansiWhite":               p.ANSI.White,
		"terminal.ansiBrightBlack":         p.ANSI.BrightBlack,
		"terminal.ansiBrightRed":           p.ANSI.BrightRed,
		"terminal.ansiBrightGreen":         p.ANSI.BrightGreen,
		"terminal.ansiBrightYellow":        p.ANSI.BrightYellow,
		"terminal.ansiBrightBlue":          p.ANSI.BrightBlue,
		"terminal.ansiBrightMagenta":       p.ANSI.BrightMagenta,
		"terminal.ansiBrightCyan":          p.ANSI.BrightCyan,
		"terminal.ansiBrightWhite":         p.ANSI.BrightWhite,
	}
}

func collectVSCodeLikeTargetStatus(targetID, displayName string, mf skinBackupManifest) skinTargetStatus {
	cfgPath := detectVSCodeSettingsPath()
	if targetID == "cursor" {
		cfgPath = detectCursorSettingsPath()
	}
	inst := detectEditorAppInstalled(targetID, cfgPath)
	raw := fsutil.ReadFileString(cfgPath)
	cur, _ := SkinJSONCGetStringField(raw, "ohlao.skinPack")
	_, hasColors := skinJSONCGetRawField(raw, "workbench.colorCustomizations")
	_, hasBg := skinJSONCGetRawField(raw, "background.customImages")
	rec, hasRec := mf.Records[targetID]
	applied := cur != "" || (hasRec && (hasColors || hasBg || len(rec.AppliedScopes) > 0))
	grp, caps := targetCapabilitiesAndGroup(targetID)
	return skinTargetStatus{
		ID:           targetID,
		Name:         displayName,
		Layer:        "native",
		Group:        grp,
		Capabilities: caps,
		Installed:    inst,
		Applied:      applied,
		HasBackup:    hasRec || (cfgPath != "" && clientpaths.HasBackup(cfgPath)),
		CurrentTheme: cur,
		ConfigPath:   cfgPath,
		SafeToInject: true,
		Note:         "保注释更新 User/settings.json（色板定制 / 壁纸 / 丝滑光标 / 字体连字，含 .bak-ohlao 无损还原）",
	}
}

func EditorWallpaperCSSPath(targetID string) string {
	return filepath.Join(skinWallpapersDir(), targetID+"-wallpaper.css")
}

func applyVSCodeLikeSkinTarget(targetID string, pack CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet, mf *skinBackupManifest) (bool, string, error) {
	_, caps := targetCapabilitiesAndGroup(targetID)
	if !scopes.IntersectsCapabilities(caps) {
		return false, "当前所选模块不适用于该客户端", nil
	}
	cfgPath := detectVSCodeSettingsPath()
	if targetID == "cursor" {
		cfgPath = detectCursorSettingsPath()
	}
	raw := fsutil.ReadFileString(cfgPath)
	prevSHA := skinSHA256File(cfgPath)

	rec, berr := ensureSkinConfigBackup(mf, targetID, cfgPath)
	if berr != nil {
		return false, "", berr
	}
	if fsutil.Exists(cfgPath) {
		if err := clientpaths.BackupOnce(cfgPath); err != nil {
			return false, "", err
		}
	}
	wasCleanTracked := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)

	next := raw
	var err error

	if scopes.Theme {
		for _, k := range []string{"workbench.colorCustomizations", "ohlao.skinPack"} {
			recordOrigJSONCFieldOnce(&rec, "ed.", raw, k)
		}
		if next, err = SkinJSONCSetField(next, "workbench.colorCustomizations", buildVSCodeColorCustomizations(pack), "  "); err != nil {
			return false, "", err
		}
		if next, err = SkinJSONCSetField(next, "ohlao.skinPack", "ohlao-"+pack.ID, "  "); err != nil {
			return false, "", err
		}
	}

	if scopes.Editor {
		for _, k := range []string{"editor.cursorBlinking", "editor.cursorSmoothCaretAnimation", "editor.fontFamily", "editor.fontSize", "editor.fontLigatures"} {
			recordOrigJSONCFieldOnce(&rec, "ed.", raw, k)
		}
		if diy.SmoothCursor {
			if next, err = SkinJSONCSetField(next, "editor.cursorBlinking", "smooth", "  "); err != nil {
				return false, "", err
			}
			if next, err = SkinJSONCSetField(next, "editor.cursorSmoothCaretAnimation", "on", "  "); err != nil {
				return false, "", err
			}
		} else {
			next, _ = restoreOrDeleteRecordedJSONCField(next, rec, "ed.", "editor.cursorBlinking", "  ")
			next, _ = restoreOrDeleteRecordedJSONCField(next, rec, "ed.", "editor.cursorSmoothCaretAnimation", "  ")
		}
		if diy.FontFamily != "" {
			ff := fmt.Sprintf("'%s', Consolas, 'Courier New', monospace", diy.FontFamily)
			if next, err = SkinJSONCSetField(next, "editor.fontFamily", ff, "  "); err != nil {
				return false, "", err
			}
		}
		if diy.FontSize >= 12 && diy.FontSize <= 18 {
			if next, err = SkinJSONCSetField(next, "editor.fontSize", diy.FontSize, "  "); err != nil {
				return false, "", err
			}
		}
		if next, err = SkinJSONCSetField(next, "editor.fontLigatures", diy.FontLigatures, "  "); err != nil {
			return false, "", err
		}
	}

	if scopes.Wallpaper {
		for _, k := range []string{"background.enabled", "background.useDefault", "background.customImages", "background.style"} {
			recordOrigJSONCFieldOnce(&rec, "ed.", raw, k)
		}
		_, wpURI := resolveEffectiveWallpaperSource(diy)
		wpCSS := EditorWallpaperCSSPath(targetID)
		if wpURI != "" {
			op := 0.16
			if diy.BgOpacity > 0 && diy.BgOpacity < 100 {
				op = math.Max(0.08, math.Min(0.45, float64(100-diy.BgOpacity)/100.0))
			}
			bgSize, bgPos := wallpaperFitCSSRules(diy.WallpaperFit)
			cssDoc := fmt.Sprintf("/* OHLAO %s Wallpaper Sheet */\nbody::before {\n  content: '';\n  position: fixed;\n  inset: 0;\n  pointer-events: none;\n  z-index: 99999;\n  background-image: url(\"%s\");\n  background-size: %s;\n  background-position: %s;\n  background-repeat: no-repeat;\n  opacity: %.2f;\n}\n", targetID, wpURI, bgSize, bgPos, op)
			if werr := fsutil.AtomicWriteFile(wpCSS, []byte(cssDoc), 0o644); werr == nil {
				rec.CreatedFiles = AppendUniqueString(rec.CreatedFiles, wpCSS)
			}
			styleMap := map[string]any{
				"content":             "''",
				"pointer-events":      "none",
				"position":            "fixed",
				"z-index":             "99999",
				"width":               "100%",
				"height":              "100%",
				"background-position": bgPos,
				"background-size":     bgSize,
				"background-repeat":   "no-repeat",
				"opacity":             math.Round(op*100) / 100,
			}
			if next, err = SkinJSONCSetField(next, "background.enabled", true, "  "); err != nil {
				return false, "", err
			}
			if next, err = SkinJSONCSetField(next, "background.useDefault", false, "  "); err != nil {
				return false, "", err
			}
			if next, err = SkinJSONCSetField(next, "background.customImages", []string{wpURI}, "  "); err != nil {
				return false, "", err
			}
			if next, err = SkinJSONCSetField(next, "background.style", styleMap, "  "); err != nil {
				return false, "", err
			}
		} else {
			_ = os.Remove(wpCSS)
			for _, k := range []string{"background.enabled", "background.useDefault", "background.customImages", "background.style"} {
				next, _ = restoreOrDeleteRecordedJSONCField(next, rec, "ed.", k, "  ")
			}
		}
	}

	outBytes := []byte(next)
	if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
		return false, "", err
	}
	if wasCleanTracked {
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
	}
	markTargetScopesApplied(&rec, scopes, caps)
	mf.Records[targetID] = rec
	return true, "", nil
}

func restoreVSCodeLikeSkinTarget(targetID string, scopes skinScopeSet, mf *skinBackupManifest) (bool, error) {
	rec, hasRec := mf.Records[targetID]
	cfgPath := rec.ConfigPath
	if cfgPath == "" {
		if targetID == "cursor" {
			cfgPath = detectCursorSettingsPath()
		} else {
			cfgPath = detectVSCodeSettingsPath()
		}
	}
	changed := false

	if scopes.All || scopes.Wallpaper {
		wpCSS := EditorWallpaperCSSPath(targetID)
		if fsutil.Exists(wpCSS) {
			_ = os.Remove(wpCSS)
			changed = true
		}
	}

	stillHasScopes := markTargetScopesRemoved(&rec, scopes)
	if !stillHasScopes && scopes.All {
		for _, cf := range rec.CreatedFiles {
			if fsutil.Exists(cf) {
				_ = os.Remove(cf)
				changed = true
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
			if cfgPath != "" {
				_ = os.Remove(fsutil.BackupPath(cfgPath))
			}
			delete(mf.Records, targetID)
			return changed, nil
		}
	}

	if cfgPath != "" && fsutil.Exists(cfgPath) {
		raw := fsutil.ReadFileString(cfgPath)
		prevSHA := skinSHA256File(cfgPath)
		wasClean := hasRec && rec.LastWrittenSHA256 != "" && prevSHA == rec.LastWrittenSHA256
		next := raw
		var keysToRestore []string
		if scopes.All || scopes.Theme {
			keysToRestore = append(keysToRestore, "workbench.colorCustomizations", "ohlao.skinPack")
		}
		if scopes.All || scopes.Editor {
			keysToRestore = append(keysToRestore, "editor.cursorBlinking", "editor.cursorSmoothCaretAnimation", "editor.fontFamily", "editor.fontSize", "editor.fontLigatures")
		}
		if scopes.All || scopes.Wallpaper {
			keysToRestore = append(keysToRestore, "background.enabled", "background.useDefault", "background.customImages", "background.style")
		}
		for _, k := range keysToRestore {
			if updated, err := restoreOrDeleteRecordedJSONCField(next, rec, "ed.", k, "  "); err == nil {
				next = updated
			}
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
		// 若所有子模块均已逐项卸载且原文件本来不存在、剩余为空对象，自动清理空壳
		if hasRec && !rec.Existed && cfgPath != "" && fsutil.Exists(cfgPath) {
			if _, _, props, perr := skinJSONCParseObject(strings.TrimPrefix(fsutil.ReadFileString(cfgPath), "\xEF\xBB\xBF")); perr == nil && len(props) == 0 {
				_ = os.Remove(cfgPath)
				changed = true
			}
		}
		if rec.BackupFile != "" {
			_ = os.Remove(rec.BackupFile)
		}
		if cfgPath != "" {
			_ = os.Remove(fsutil.BackupPath(cfgPath))
		}
		delete(mf.Records, targetID)
	} else {
		mf.Records[targetID] = rec
	}
	return changed, nil
}

// ---------- F. Cherry Studio 桌面端玻璃与壁纸样式表生成 ----------

func cherryCraftCSSPath() string {
	if custom := strings.TrimSpace(os.Getenv("AG_SKIN_CHERRY_CSS")); custom != "" {
		return custom
	}
	return filepath.Join(skinWallpapersDir(), "cherry-studio-craft.css")
}

func extractCherryCSSSubBlock(doc, sec string) string {
	startTag := "/* [ohlao:cherry-" + sec + "] */"
	endTag := "/* [/ohlao:cherry-" + sec + "] */"
	sIdx := strings.Index(doc, startTag)
	if sIdx < 0 {
		return ""
	}
	rest := doc[sIdx:]
	eIdx := strings.Index(rest, endTag)
	if eIdx < 0 {
		return ""
	}
	return rest[:eIdx+len(endTag)]
}

func buildCherryStudioCraftCSS(existing string, p CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet) string {
	var sections []string

	if scopes.Theme {
		var tb strings.Builder
		tb.WriteString("/* [ohlao:cherry-theme] */\n")
		fmt.Fprintf(&tb, `/* OHLAO Craft for Cherry Studio: %s (%s) */
:root, body, body[theme-mode="dark"], body[theme-mode="light"], .dark {
  --ohlao-skin-id: "%s";
  --color-background: %s !important;
  --color-background-soft: %s !important;
  --color-background-mute: %s !important;
  --navbar-background: %s !important;
  --chat-background: %s !important;
  --chat-background-user: %s !important;
  --chat-background-assistant: %s !important;
  --color-text: %s !important;
  --color-text-1: %s !important;
  --color-text-2: %s !important;
  --color-primary: %s !important;
  --color-border: %s !important;
}
/* [/ohlao:cherry-theme] */`,
			p.ID, p.Name, p.ID,
			p.Background, p.Surface, p.Card,
			p.Surface, p.Background, p.Card, p.Surface,
			p.Foreground, p.Foreground, p.Muted,
			p.Accent, p.Border,
		)
		sections = append(sections, tb.String())
	} else if prev := extractCherryCSSSubBlock(existing, "theme"); prev != "" {
		sections = append(sections, prev)
	}

	if scopes.Wallpaper {
		_, wpURI := resolveEffectiveWallpaperSource(diy)
		if wpURI != "" {
			op := 0.20
			if diy.BgOpacity > 0 && diy.BgOpacity < 100 {
				op = math.Max(0.08, math.Min(0.50, float64(100-diy.BgOpacity)/100.0))
			}
			blurPx := clampSkinInt(diy.GlassBlur, 0, 24, 12)
			bgSize, bgPos := wallpaperFitCSSRules(diy.WallpaperFit)
			var wb strings.Builder
			wb.WriteString("/* [ohlao:cherry-wallpaper] */\n")
			fmt.Fprintf(&wb, `#root::before, #content-container::before {
  content: "";
  position: fixed;
  inset: 0;
  pointer-events: none;
  z-index: 0;
  background-image: url("%s");
  background-size: %s;
  background-position: %s;
  background-repeat: no-repeat;
  opacity: %.2f;
}
.message-content-container, #messages .message {
  backdrop-filter: blur(%dpx);
}
/* [/ohlao:cherry-wallpaper] */`, wpURI, bgSize, bgPos, op, blurPx)
			sections = append(sections, wb.String())
		}
	} else if prev := extractCherryCSSSubBlock(existing, "wallpaper"); prev != "" {
		sections = append(sections, prev)
	}

	if len(sections) == 0 {
		return ""
	}
	return strings.Join(sections, "\n\n") + "\n"
}

func collectCherryTargetStatus(mf skinBackupManifest) skinTargetStatus {
	cssPath := cherryCraftCSSPath()
	customEnv := strings.TrimSpace(os.Getenv("AG_SKIN_CHERRY_CSS")) != ""
	var inst bool
	if customEnv || textutil.IsRunningUnderGoTest() {
		inst = fsutil.Exists(cssPath) || fsutil.Exists(clientpaths.CherryUserDataDir())
	} else {
		inst = fsutil.Exists(cssPath) || fsutil.Exists(clientpaths.CherryUserDataDir()) || platforms.DetectCherryInstalled()
	}
	raw := fsutil.ReadFileString(cssPath)
	cur := skinExtractPackIDFromCSS(raw)
	// 诚实口径：助手只能生成 CSS 文件，无法检测用户是否已粘贴进 Cherry。
	// 生成文件存在只算「待手动粘贴」，绝不显示为已装/已应用。
	generated := fsutil.Exists(cssPath) && strings.TrimSpace(raw) != ""
	if generated && cur == "" && strings.Contains(raw, "[ohlao:cherry-wallpaper]") {
		cur = "wallpaper"
	}
	note := "生成玻璃壁纸与配色 CSS，需手动粘贴进 Cherry「外观 → 自定义 CSS」才生效"
	if generated {
		note = "CSS 已生成，待手动粘贴进 Cherry「外观 → 自定义 CSS」；粘贴前不算已装"
	}
	_, hasRec := mf.Records["cherry"]
	grp, caps := targetCapabilitiesAndGroup("cherry")
	return skinTargetStatus{
		ID:            "cherry",
		Name:          "Cherry Studio",
		Layer:         "native",
		Group:         grp,
		Capabilities:  caps,
		Installed:     inst,
		Applied:       false,
		PendingManual: generated,
		HasBackup:     hasRec || clientpaths.HasBackup(cssPath),
		CurrentTheme:  cur,
		ConfigPath:    cssPath,
		SafeToInject:  true,
		Note:          note,
	}
}

func applyCherrySkinTarget(pack CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet, mf *skinBackupManifest) (bool, string, error) {
	_, caps := targetCapabilitiesAndGroup("cherry")
	if !scopes.IntersectsCapabilities(caps) {
		return false, "当前所选模块不适用于该客户端", nil
	}
	cssPath := cherryCraftCSSPath()
	raw := fsutil.ReadFileString(cssPath)
	rec, berr := ensureSkinConfigBackup(mf, "cherry", cssPath)
	if berr != nil {
		return false, "", berr
	}
	if fsutil.Exists(cssPath) {
		_ = clientpaths.BackupOnce(cssPath)
	}
	nextCSS := buildCherryStudioCraftCSS(raw, pack, diy, scopes)
	if strings.TrimSpace(nextCSS) == "" {
		return false, "未配置可写入的主题或背景项", nil
	}
	outBytes := []byte(nextCSS)
	if err := fsutil.AtomicWriteFile(cssPath, outBytes, 0o644); err != nil {
		return false, "", err
	}
	rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
	markTargetScopesApplied(&rec, scopes, caps)
	mf.Records["cherry"] = rec
	return true, "", nil
}

func restoreCherrySkinTarget(scopes skinScopeSet, mf *skinBackupManifest) (bool, error) {
	rec, hasRec := mf.Records["cherry"]
	cssPath := rec.ConfigPath
	if cssPath == "" {
		cssPath = cherryCraftCSSPath()
	}
	if !fsutil.Exists(cssPath) && !hasRec {
		return false, nil
	}
	stillHas := markTargetScopesRemoved(&rec, scopes)
	if scopes.All || !stillHas {
		if hasRec && rec.Existed && rec.BackupFile != "" && fsutil.Exists(rec.BackupFile) {
			if orig, err := os.ReadFile(rec.BackupFile); err == nil {
				_ = fsutil.AtomicWriteFile(cssPath, orig, 0o644)
			}
		} else {
			_ = os.Remove(cssPath)
		}
		if rec.BackupFile != "" {
			_ = os.Remove(rec.BackupFile)
		}
		_ = os.Remove(fsutil.BackupPath(cssPath))
		delete(mf.Records, "cherry")
		return true, nil
	}

	raw := fsutil.ReadFileString(cssPath)
	var kept []string
	if !scopes.Theme {
		if tb := extractCherryCSSSubBlock(raw, "theme"); tb != "" {
			kept = append(kept, tb)
		}
	}
	if !scopes.Wallpaper {
		if wb := extractCherryCSSSubBlock(raw, "wallpaper"); wb != "" {
			kept = append(kept, wb)
		}
	}
	if len(kept) == 0 {
		_ = os.Remove(cssPath)
		if rec.BackupFile != "" {
			_ = os.Remove(rec.BackupFile)
		}
		_ = os.Remove(fsutil.BackupPath(cssPath))
		delete(mf.Records, "cherry")
		return true, nil
	}
	outBytes := []byte(strings.Join(kept, "\n\n") + "\n")
	if err := fsutil.AtomicWriteFile(cssPath, outBytes, 0o644); err != nil {
		return false, err
	}
	rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
	mf.Records["cherry"] = rec
	return true, nil
}

// ---------- G. Nisoo 桌面端外观联动 (ohlao-appearance.json) ----------

func nisooAppearanceConfigPath() string {
	if custom := strings.TrimSpace(os.Getenv("AG_SKIN_NISOO_CONFIG")); custom != "" {
		return custom
	}
	return filepath.Join(clientpaths.NisooDataDir(), "ohlao-appearance.json")
}

func collectNisooTargetStatus(mf skinBackupManifest) skinTargetStatus {
	cfgPath := nisooAppearanceConfigPath()
	customEnv := strings.TrimSpace(os.Getenv("AG_SKIN_NISOO_CONFIG")) != ""
	var inst bool
	if customEnv || textutil.IsRunningUnderGoTest() {
		inst = fsutil.Exists(cfgPath) || fsutil.Exists(clientpaths.NisooDataDir())
	} else {
		inst = fsutil.Exists(cfgPath) || fsutil.Exists(clientpaths.NisooDataDir()) || platforms.DetectNisooInstalled()
	}
	raw := fsutil.ReadFileString(cfgPath)
	cur, _ := SkinJSONCGetStringField(raw, "packId")
	_, hasWP := skinJSONCGetRawField(raw, "wallpaper")
	applied := cur != "" || hasWP
	if cur != "" {
		cur = "ohlao-" + cur
	} else if hasWP {
		cur = "wallpaper"
	}
	_, hasRec := mf.Records["nisoo"]
	grp, caps := targetCapabilitiesAndGroup("nisoo")
	return skinTargetStatus{
		ID:           "nisoo",
		Name:         "Nisoo",
		Layer:        "native",
		Group:        grp,
		Capabilities: caps,
		Installed:    inst,
		Applied:      applied,
		HasBackup:    hasRec || clientpaths.HasBackup(cfgPath),
		CurrentTheme: cur,
		ConfigPath:   cfgPath,
		SafeToInject: true,
		Note:         "无损同步 ohlao-appearance.json 外观色板与桌面壁纸（含一键还原）",
	}
}

func applyNisooSkinTarget(pack CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet, mf *skinBackupManifest) (bool, string, error) {
	_, caps := targetCapabilitiesAndGroup("nisoo")
	if !scopes.IntersectsCapabilities(caps) {
		return false, "当前所选模块不适用于该客户端", nil
	}
	cfgPath := nisooAppearanceConfigPath()
	raw := fsutil.ReadFileString(cfgPath)
	prevSHA := skinSHA256File(cfgPath)
	rec, berr := ensureSkinConfigBackup(mf, "nisoo", cfgPath)
	if berr != nil {
		return false, "", berr
	}
	if fsutil.Exists(cfgPath) {
		_ = clientpaths.BackupOnce(cfgPath)
	}
	wasClean := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)

	next := raw
	var err error
	if next, err = SkinJSONCSetField(next, "schema", "ohlao-nisoo-appearance-v1", "  "); err != nil {
		return false, "", err
	}
	if scopes.Theme {
		for _, k := range []string{"packId", "name", "mode", "palette"} {
			recordOrigJSONCFieldOnce(&rec, "ns.", raw, k)
		}
		pal := map[string]string{
			"background": pack.Background,
			"surface":    pack.Surface,
			"card":       pack.Card,
			"foreground": pack.Foreground,
			"muted":      pack.Muted,
			"accent":     pack.Accent,
			"secondary":  pack.Secondary,
			"border":     pack.Border,
		}
		if next, err = SkinJSONCSetField(next, "packId", pack.ID, "  "); err != nil {
			return false, "", err
		}
		if next, err = SkinJSONCSetField(next, "name", pack.Name, "  "); err != nil {
			return false, "", err
		}
		if next, err = SkinJSONCSetField(next, "mode", pack.Mode, "  "); err != nil {
			return false, "", err
		}
		if next, err = SkinJSONCSetField(next, "palette", pal, "  "); err != nil {
			return false, "", err
		}
	}
	if scopes.Wallpaper {
		recordOrigJSONCFieldOnce(&rec, "ns.", raw, "wallpaper")
		localWP, wpURI := resolveEffectiveWallpaperSource(diy)
		if wpURI != "" {
			wpObj := map[string]any{
				"preset":    diy.WallpaperPreset,
				"path":      localWP,
				"fileUri":   wpURI,
				"fit":       diy.WallpaperFit,
				"bgOpacity": diy.BgOpacity,
				"glassBlur": diy.GlassBlur,
			}
			if next, err = SkinJSONCSetField(next, "wallpaper", wpObj, "  "); err != nil {
				return false, "", err
			}
		} else {
			next, _ = restoreOrDeleteRecordedJSONCField(next, rec, "ns.", "wallpaper", "  ")
		}
	}

	outBytes := []byte(next)
	if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
		return false, "", err
	}
	if wasClean {
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
	}
	markTargetScopesApplied(&rec, scopes, caps)
	mf.Records["nisoo"] = rec
	return true, "", nil
}

func restoreNisooSkinTarget(scopes skinScopeSet, mf *skinBackupManifest) (bool, error) {
	rec, hasRec := mf.Records["nisoo"]
	cfgPath := rec.ConfigPath
	if cfgPath == "" {
		cfgPath = nisooAppearanceConfigPath()
	}
	if !fsutil.Exists(cfgPath) && !hasRec {
		return false, nil
	}
	stillHas := markTargetScopesRemoved(&rec, scopes)
	if scopes.All || (!stillHas && hasRec && !rec.Existed && skinSHA256File(cfgPath) == rec.LastWrittenSHA256) {
		if hasRec && rec.Existed && rec.BackupFile != "" && fsutil.Exists(rec.BackupFile) {
			if orig, err := os.ReadFile(rec.BackupFile); err == nil {
				_ = fsutil.AtomicWriteFile(cfgPath, orig, 0o600)
			}
		} else {
			_ = os.Remove(cfgPath)
		}
		if rec.BackupFile != "" {
			_ = os.Remove(rec.BackupFile)
		}
		_ = os.Remove(fsutil.BackupPath(cfgPath))
		delete(mf.Records, "nisoo")
		return true, nil
	}

	raw := fsutil.ReadFileString(cfgPath)
	next := raw
	if scopes.Theme {
		for _, k := range []string{"packId", "name", "mode", "palette"} {
			next, _ = restoreOrDeleteRecordedJSONCField(next, rec, "ns.", k, "  ")
		}
	}
	if scopes.Wallpaper {
		next, _ = restoreOrDeleteRecordedJSONCField(next, rec, "ns.", "wallpaper", "  ")
	}
	if !stillHas && hasRec && !rec.Existed {
		_, hasPal := skinJSONCGetRawField(next, "palette")
		_, hasWP := skinJSONCGetRawField(next, "wallpaper")
		if !hasPal && !hasWP {
			_ = os.Remove(cfgPath)
			if rec.BackupFile != "" {
				_ = os.Remove(rec.BackupFile)
			}
			_ = os.Remove(fsutil.BackupPath(cfgPath))
			delete(mf.Records, "nisoo")
			return true, nil
		}
	}
	if next != raw {
		outBytes := []byte(next)
		if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
			return false, err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
	}
	if !stillHas {
		if rec.BackupFile != "" {
			_ = os.Remove(rec.BackupFile)
		}
		_ = os.Remove(fsutil.BackupPath(cfgPath))
		delete(mf.Records, "nisoo")
	} else {
		mf.Records["nisoo"] = rec
	}
	return true, nil
}

// ---------- H. Windows Terminal 按模块无损合并与手术还原 ----------

var wtDefaultsTrackedKeys = []string{
	"colorScheme",
	"font",
	"opacity",
	"useAcrylic",
	"backgroundImage",
	"backgroundImageOpacity",
	"backgroundImageStretchMode",
	"backgroundImageAlignment",
	"cursorShape",
	"experimental.retroTerminalEffect",
}

func captureWindowsTerminalOrigFields(raw string, rec *skinBackupRecord, keys []string) {
	defRaw := "{}"
	if profRaw, ok := skinJSONCGetRawField(raw, "profiles"); ok {
		if d, okD := skinJSONCGetRawField(profRaw, "defaults"); okD && strings.TrimSpace(d) != "" {
			defRaw = d
		}
	}
	for _, k := range keys {
		recordOrigJSONCFieldOnce(rec, "wt.def.", defRaw, k)
	}
}

func patchWindowsTerminalSettingsJSONCWithScopes(raw string, pack CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet, rec *skinBackupRecord) (string, error) {
	next := raw
	var err error

	if scopes.Theme {
		if rec != nil {
			captureWindowsTerminalOrigFields(raw, rec, []string{"colorScheme"})
		}
		schemeObj := buildWindowsTerminalSchemeObject(pack)
		schemeName, _ := schemeObj["name"].(string)

		var schemes []any
		if schemesRaw, ok := skinJSONCGetRawField(next, "schemes"); ok && strings.TrimSpace(schemesRaw) != "" {
			cleanArr := skinNormalizeJSONCToJSON(schemesRaw)
			var parsed []any
			if err := json.Unmarshal([]byte(cleanArr), &parsed); err == nil {
				for _, item := range parsed {
					if m, okM := item.(map[string]any); okM {
						n, _ := m["name"].(string)
						if strings.HasPrefix(n, "OHLAO Craft - ") {
							continue
						}
					}
					schemes = append(schemes, item)
				}
			}
		}
		schemes = append(schemes, schemeObj)
		schemesJSON, merr := skinMarshalInlineValue(schemes, "  ")
		if merr != nil {
			return "", merr
		}
		if next, err = skinJSONCSetRawField(next, "schemes", schemesJSON, "  "); err != nil {
			return "", err
		}

		profRaw, hasProf := skinJSONCGetRawField(next, "profiles")
		if !hasProf || strings.TrimSpace(profRaw) == "" {
			profRaw = "{}"
		}
		defRaw, hasDef := skinJSONCGetRawField(profRaw, "defaults")
		if !hasDef || strings.TrimSpace(defRaw) == "" {
			defRaw = "{}"
		}
		if defRaw, err = SkinJSONCSetField(defRaw, "colorScheme", schemeName, "      "); err != nil {
			return "", err
		}
		if profRaw, err = skinJSONCSetRawField(profRaw, "defaults", defRaw, "    "); err != nil {
			return "", err
		}
		if next, err = skinJSONCSetRawField(next, "profiles", profRaw, "  "); err != nil {
			return "", err
		}
	}

	if scopes.Wallpaper || scopes.Editor {
		if rec != nil {
			if scopes.Wallpaper {
				captureWindowsTerminalOrigFields(raw, rec, []string{"backgroundImage", "backgroundImageOpacity", "backgroundImageStretchMode", "backgroundImageAlignment"})
			}
			if scopes.Editor {
				captureWindowsTerminalOrigFields(raw, rec, []string{"font", "opacity", "useAcrylic", "cursorShape", "experimental.retroTerminalEffect"})
			}
		}
		profRaw, hasProf := skinJSONCGetRawField(next, "profiles")
		if !hasProf || strings.TrimSpace(profRaw) == "" {
			profRaw = "{}"
		}
		defRaw, hasDef := skinJSONCGetRawField(profRaw, "defaults")
		if !hasDef || strings.TrimSpace(defRaw) == "" {
			defRaw = "{}"
		}

		if scopes.Wallpaper {
			localWP, wpURI := resolveEffectiveWallpaperSource(diy)
			bgImg := localWP
			if bgImg == "" && strings.HasPrefix(strings.ToLower(wpURI), "https://") {
				bgImg = wpURI
			}
			if bgImg != "" {
				bgOp := 0.18
				if diy.BgOpacity > 0 && diy.BgOpacity < 100 {
					bgOp = math.Max(0.08, math.Min(0.45, float64(100-diy.BgOpacity)/100.0))
				}
				bgOp = math.Round(bgOp*100) / 100
				stretch := "uniformToFill"
				switch diy.WallpaperFit {
				case "contain":
					stretch = "uniform"
				case "bottom-right":
					stretch = "none"
				}
				if defRaw, err = SkinJSONCSetField(defRaw, "backgroundImage", bgImg, "      "); err != nil {
					return "", err
				}
				if defRaw, err = SkinJSONCSetField(defRaw, "backgroundImageOpacity", bgOp, "      "); err != nil {
					return "", err
				}
				if defRaw, err = SkinJSONCSetField(defRaw, "backgroundImageStretchMode", stretch, "      "); err != nil {
					return "", err
				}
				if diy.WallpaperFit == "bottom-right" {
					if defRaw, err = SkinJSONCSetField(defRaw, "backgroundImageAlignment", "bottomRight", "      "); err != nil {
						return "", err
					}
				} else if rec != nil {
					defRaw, _ = restoreOrDeleteRecordedJSONCField(defRaw, *rec, "wt.def.", "backgroundImageAlignment", "      ")
				}
			} else if rec != nil {
				for _, k := range []string{"backgroundImage", "backgroundImageOpacity", "backgroundImageStretchMode", "backgroundImageAlignment"} {
					defRaw, _ = restoreOrDeleteRecordedJSONCField(defRaw, *rec, "wt.def.", k, "      ")
				}
			}
		}

		if scopes.Editor {
			if diy.FontFamily != "" {
				fontObj := map[string]any{"face": diy.FontFamily}
				if diy.FontSize >= 12 && diy.FontSize <= 18 {
					fontObj["size"] = diy.FontSize
				}
				if updatedDef, ferr := SkinJSONCSetField(defRaw, "font", fontObj, "      "); ferr == nil {
					defRaw = updatedDef
				}
			}
			if diy.BgOpacity >= 50 && diy.BgOpacity < 100 {
				if updatedDef, oerr := SkinJSONCSetField(defRaw, "opacity", diy.BgOpacity, "      "); oerr == nil {
					defRaw = updatedDef
				}
			}
			if diy.WindowAcrylic || (diy.BgOpacity >= 50 && diy.BgOpacity < 100 && diy.GlassBlur > 0) {
				if updatedDef, aerr := SkinJSONCSetField(defRaw, "useAcrylic", true, "      "); aerr == nil {
					defRaw = updatedDef
				}
			}
			if diy.CursorShape != "" && diy.CursorShape != "bar" {
				if updatedDef, cerr := SkinJSONCSetField(defRaw, "cursorShape", diy.CursorShape, "      "); cerr == nil {
					defRaw = updatedDef
				}
			} else if rec != nil {
				defRaw, _ = restoreOrDeleteRecordedJSONCField(defRaw, *rec, "wt.def.", "cursorShape", "      ")
			}
			if diy.RetroCRT {
				if updatedDef, rerr := SkinJSONCSetField(defRaw, "experimental.retroTerminalEffect", true, "      "); rerr == nil {
					defRaw = updatedDef
				}
			} else if rec != nil {
				defRaw, _ = restoreOrDeleteRecordedJSONCField(defRaw, *rec, "wt.def.", "experimental.retroTerminalEffect", "      ")
			}
		}

		if profRaw, err = skinJSONCSetRawField(profRaw, "defaults", defRaw, "    "); err != nil {
			return "", err
		}
		if next, err = skinJSONCSetRawField(next, "profiles", profRaw, "  "); err != nil {
			return "", err
		}
	}

	return next, nil
}

func revertWindowsTerminalSettingsJSONCWithScopes(raw string, rec skinBackupRecord, scopes skinScopeSet) string {
	next := raw
	if scopes.All || scopes.Theme {
		next = revertWindowsTerminalSettingsJSONC(next, rec.OrigTheme, rec.OrigHadTheme)
	}
	profRaw, ok := skinJSONCGetRawField(next, "profiles")
	if !ok {
		return next
	}
	defRaw, okD := skinJSONCGetRawField(profRaw, "defaults")
	if !okD {
		return next
	}
	var keys []string
	if scopes.All || scopes.Wallpaper {
		keys = append(keys, "backgroundImage", "backgroundImageOpacity", "backgroundImageStretchMode", "backgroundImageAlignment")
	}
	if scopes.All || scopes.Editor {
		keys = append(keys, "font", "opacity", "useAcrylic", "cursorShape", "experimental.retroTerminalEffect")
	}
	for _, k := range keys {
		if updated, err := restoreOrDeleteRecordedJSONCField(defRaw, rec, "wt.def.", k, "      "); err == nil {
			defRaw = updated
		}
	}
	if updatedProf, perr := skinJSONCSetRawField(profRaw, "defaults", defRaw, "    "); perr == nil {
		if updatedRoot, rerr := skinJSONCSetRawField(next, "profiles", updatedProf, "  "); rerr == nil {
			next = updatedRoot
		}
	}
	return next
}

// ---------- I. Claude Code 自定义主题文件与模块化无损同步 ----------

func buildClaudeThemeJSON(p CraftSkinPack) ([]byte, error) {
	doc := map[string]any{
		"name":       "ohlao-" + p.ID,
		"label":      "OHLAO Craft · " + p.Name,
		"mode":       p.Mode,
		"background": p.Background,
		"surface":    p.Surface,
		"card":       p.Card,
		"foreground": p.Foreground,
		"muted":      p.Muted,
		"accent":     p.Accent,
		"secondary":  p.Secondary,
		"border":     p.Border,
		"success":    p.Success,
		"warning":    p.Warning,
		"error":      p.Error,
		"ansi":       p.ANSI,
		"syntax":     p.Syntax,
	}
	return fsutil.MarshalJSONPrettyNoEscape(doc)
}

func applyClaudeSkinTarget(pack CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet, mf *skinBackupManifest) (bool, string, error) {
	_, caps := targetCapabilitiesAndGroup("claude")
	if !scopes.IntersectsCapabilities(caps) {
		return false, "当前所选模块不适用于该客户端", nil
	}
	cfgPath := clientpaths.ClaudeSettingsPath()
	raw := fsutil.ReadFileString(cfgPath)
	prevSHA := skinSHA256File(cfgPath)
	origTheme, hadTheme := SkinJSONCGetStringField(raw, "theme")

	rec, berr := ensureSkinConfigBackup(mf, "claude", cfgPath)
	if berr != nil {
		return false, "", berr
	}
	wasClean := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)
	if rec.LastWrittenSHA256 == "" {
		rec.OrigTheme, rec.OrigHadTheme = origTheme, hadTheme
	}

	next := raw
	var err error

	if scopes.Theme {
		claudeMode := "dark"
		if pack.Mode == "light" {
			claudeMode = "light"
		}
		if next, err = SkinJSONCSetField(next, "theme", claudeMode, "  "); err != nil {
			return false, "", err
		}
		themeFile := filepath.Join(filepath.Dir(cfgPath), "themes", "ohlao-"+pack.ID+".json")
		if tBytes, terr := buildClaudeThemeJSON(pack); terr == nil {
			if fsutil.AtomicWriteFile(themeFile, tBytes, 0o644) == nil {
				rec.CreatedFiles = AppendUniqueString(rec.CreatedFiles, themeFile)
			}
		}
	}

	// 读取已有 ohlaoSkin 元数据，按生效的 scopes 增量更新，绝不冲掉其他模块已存配置
	meta := map[string]any{}
	if existingMetaRaw, hasM := skinJSONCGetRawField(next, "ohlaoSkin"); hasM && strings.TrimSpace(existingMetaRaw) != "" {
		_ = json.Unmarshal([]byte(skinNormalizeJSONCToJSON(existingMetaRaw)), &meta)
	}
	if scopes.Theme {
		meta["packId"] = pack.ID
		meta["packName"] = pack.Name
		meta["category"] = pack.Category
		meta["mode"] = pack.Mode
		meta["accent"] = pack.Accent
	}
	if scopes.Terminal {
		meta["statuslineStyle"] = diy.StatuslineStyle
		meta["statuslineModules"] = diy.StatuslineModules
	}
	if scopes.Sound {
		meta["soundEnabled"] = diy.SoundEnabled
		meta["soundPack"] = diy.SoundPack
		meta["soundEvents"] = diy.SoundEvents
	}
	if scopes.Splash {
		meta["splashPreset"] = diy.SplashPreset
		meta["splashHero"] = diy.SplashHero
		meta["cliBannerStyle"] = diy.CliBannerStyle
		if diy.CLIBannerEnabled || (diy.CliBannerStyle != "" && diy.CliBannerStyle != "none") {
			bannerText := fmt.Sprintf("✦ %s · OHLAO Multi-Terminal Studio (%s)\n", diy.SplashTitle, FirstNonEmptyStr(diy.PackID, pack.ID))
			_ = fsutil.AtomicWriteFile(filepath.Join(SkinDataRootDir(), "cli-banner.txt"), []byte(bannerText), 0o600)
		}
	}
	if len(meta) > 0 {
		if next, err = SkinJSONCSetField(next, "ohlaoSkin", meta, "  "); err != nil {
			return false, "", err
		}
	}

	outBytes := []byte(next)
	if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
		return false, "", err
	}
	if wasClean {
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
	}
	markTargetScopesApplied(&rec, scopes, caps)
	mf.Records["claude"] = rec
	return true, "", nil
}

func restoreClaudeScopedMeta(raw string, rec skinBackupRecord, scopes skinScopeSet) (string, error) {
	next := raw
	var err error
	if scopes.Theme {
		if rec.OrigHadTheme {
			next, err = SkinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
		} else {
			next, err = skinJSONCDeleteField(next, "theme")
		}
		if err != nil {
			return "", err
		}
	}
	if existingMetaRaw, hasM := skinJSONCGetRawField(next, "ohlaoSkin"); hasM && strings.TrimSpace(existingMetaRaw) != "" {
		meta := map[string]any{}
		if json.Unmarshal([]byte(skinNormalizeJSONCToJSON(existingMetaRaw)), &meta) == nil {
			if scopes.Theme {
				for _, k := range []string{"packId", "packName", "category", "mode", "accent"} {
					delete(meta, k)
				}
			}
			if scopes.Terminal {
				delete(meta, "statuslineStyle")
				delete(meta, "statuslineModules")
			}
			if scopes.Sound {
				delete(meta, "soundEnabled")
				delete(meta, "soundPack")
				delete(meta, "soundEvents")
			}
			if scopes.Splash {
				delete(meta, "splashPreset")
				delete(meta, "splashHero")
				delete(meta, "cliBannerStyle")
			}
			if len(meta) == 0 {
				next, err = skinJSONCDeleteField(next, "ohlaoSkin")
			} else {
				next, err = SkinJSONCSetField(next, "ohlaoSkin", meta, "  ")
			}
		}
	}
	return next, err
}

// ---------- J. POST /api/workshop/uninstall 创意工坊单品一键卸载 ----------

func HandleWorkshopUninstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID      string    `json:"id"`
		Kind    string    `json:"kind"`
		Scopes  []string  `json:"scopes"`
		Targets *[]string `json:"targets"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&body)
	}
	if body.Targets != nil && len(*body.Targets) == 0 {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":       false,
			"error":    "请至少勾选 1 个要卸载的目标客户端",
			"errors":   []string{"请至少勾选 1 个要卸载的目标客户端"},
			"restored": []string{},
		})
		return
	}
	wantID := strings.TrimSpace(body.ID)
	if wantID == "" {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "errors": []string{"缺少待卸载的工坊作品 id"}})
		return
	}

	// Fast-path uninstall for modular catalog extensions (theme-pack:*, wallpaper-pack:*, mascot-pack:*)
	removeFromSlice := func(xs []string, target string) []string {
		out := make([]string, 0, len(xs))
		for _, x := range xs {
			if x != target {
				out = append(out, x)
			}
		}
		return out
	}

	if strings.HasPrefix(wantID, "theme-pack:") {
		packID := strings.TrimPrefix(wantID, "theme-pack:")
		SkinMu.Lock()
		st := LoadSkinPersistedState()
		st.InstalledSkinPackIDs = removeFromSlice(st.InstalledSkinPackIDs, packID)
		st.InstalledWorkshopIDs = removeFromSlice(st.InstalledWorkshopIDs, wantID)
		if st.ActivePack == packID {
			st.ActivePack = CoreBuiltinSkinPackIDs[0]
		}
		_ = saveSkinPersistedState(st)
		diy := LoadSkinDIYConfig()
		if diy.PackID == packID {
			diy.PackID = CoreBuiltinSkinPackIDs[0]
			diy, _ = SaveSkinDIYConfig(diy)
		}
		snap := buildSkinsStateMap()
		SkinMu.Unlock()
		host.EmitLog(fmt.Sprintf("已卸载工坊配色主题「%s」", packID), "ok")
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":            true,
			"uninstalledId": wantID,
			"diy":           diy,
			"state":         snap,
		})
		return
	}

	if strings.HasPrefix(wantID, "wallpaper-pack:") {
		wpID := strings.TrimPrefix(wantID, "wallpaper-pack:")
		SkinMu.Lock()
		st := LoadSkinPersistedState()
		st.InstalledWallpaperIDs = removeFromSlice(st.InstalledWallpaperIDs, wpID)
		st.InstalledWorkshopIDs = removeFromSlice(st.InstalledWorkshopIDs, wantID)
		if st.ActiveWallpaperID == wpID {
			st.ActiveWallpaperID = ""
		}
		_ = saveSkinPersistedState(st)
		diy := LoadSkinDIYConfig()
		if diy.WallpaperPreset == wpID {
			diy.WallpaperPreset = ""
			diy, _ = SaveSkinDIYConfig(diy)
		}
		snap := buildSkinsStateMap()
		SkinMu.Unlock()
		host.EmitLog(fmt.Sprintf("已卸载工坊壁纸「%s」", wpID), "ok")
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":            true,
			"uninstalledId": wantID,
			"diy":           diy,
			"state":         snap,
		})
		return
	}

	if strings.HasPrefix(wantID, "mascot-pack:") {
		memberID := strings.TrimPrefix(wantID, "mascot-pack:")
		SkinMu.Lock()
		st := LoadSkinPersistedState()
		st.InstalledMascotIDs = removeFromSlice(st.InstalledMascotIDs, memberID)
		st.InstalledWorkshopIDs = removeFromSlice(st.InstalledWorkshopIDs, wantID)
		_ = saveSkinPersistedState(st)
		diy := LoadSkinDIYConfig()
		switchedFallback := false
		if strings.EqualFold(diy.MascotMember, memberID) {
			diy.MascotMember = CoreBuiltinMascotIDs[0]
			diy, _ = SaveSkinDIYConfig(diy)
			switchedFallback = true
		}
		snap := buildSkinsStateMap()
		SkinMu.Unlock()
		if switchedFallback && deps.SyncPetOverlayWithDIY != nil {
			deps.SyncPetOverlayWithDIY(diy)
		}
		host.EmitLog(fmt.Sprintf("已卸载工坊桌宠「%s」", memberID), "ok")
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":            true,
			"uninstalledId": wantID,
			"diy":           diy,
			"state":         snap,
		})
		return
	}

	SkinMu.Lock()
	st := LoadSkinPersistedState()
	effScopes := body.Scopes
	if len(effScopes) == 0 && st.WorkshopItemScopes != nil {
		if savedSc, ok := st.WorkshopItemScopes[wantID]; ok && len(savedSc) > 0 {
			effScopes = append([]string(nil), savedSc...)
		}
	}
	if len(effScopes) == 0 && body.Kind != "" {
		effScopes = defaultScopesForWorkshopKind(body.Kind)
	}
	if len(effScopes) == 0 {
		for _, b := range BuiltinFeaturedWorkshopItems() {
			if b.ID == wantID {
				if len(b.DefaultScopes) > 0 {
					effScopes = append([]string(nil), b.DefaultScopes...)
				} else {
					effScopes = defaultScopesForWorkshopKind(b.Kind)
				}
				break
			}
		}
	}
	if len(effScopes) == 0 {
		effScopes = []string{"all"}
	}
	SkinMu.Unlock()

	var rawTargets []string
	if body.Targets != nil {
		rawTargets = *body.Targets
	}
	restRes := executeSkinsRestoreWithScopes(rawTargets, effScopes)

	SkinMu.Lock()
	st = LoadSkinPersistedState()
	var keptIDs []string
	for _, x := range st.InstalledWorkshopIDs {
		if x != wantID {
			keptIDs = append(keptIDs, x)
		}
	}
	st.InstalledWorkshopIDs = keptIDs
	if st.WorkshopItemScopes != nil {
		delete(st.WorkshopItemScopes, wantID)
	}
	_ = saveSkinPersistedState(st)

	diy := LoadSkinDIYConfig()
	if diy.InstalledWorkshopID == wantID {
		if len(keptIDs) > 0 {
			diy.InstalledWorkshopID = keptIDs[len(keptIDs)-1]
		} else {
			diy.InstalledWorkshopID = ""
		}
		diy, _ = SaveSkinDIYConfig(diy)
	}
	stateSnapshot := buildSkinsStateMap()
	SkinMu.Unlock()

	host.EmitLog(fmt.Sprintf("已卸载创意工坊作品「%s」并清理关联客户端配置", wantID), "ok")
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            restRes["ok"],
		"uninstalledId": wantID,
		"scopes":        ParseSkinScopes(effScopes).List,
		"restored":      restRes["restored"],
		"errors":        restRes["errors"],
		"diy":           diy,
		"state":         stateSnapshot,
	})
}
