package skins

import (
	"encoding/json"
	"fmt"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// ---------- 5. 各客户端主题与 DIY 样式生成器 (OpenCode / Pi / WT / Codex / AG / CSS) ----------

func buildOpenCodeThemeJSON(p CraftSkinPack, diy SkinDIYConfig) ([]byte, error) {
	themeName := "ohlao-" + p.ID
	defs := map[string]any{
		"bg":          p.Background,
		"surface":     p.Surface,
		"card":        p.Card,
		"fg":          p.Foreground,
		"muted":       p.Muted,
		"primary":     p.Accent,
		"secondary":   p.Secondary,
		"border":      p.Border,
		"selection":   p.SelectionBg,
		"success":     p.Success,
		"warning":     p.Warning,
		"error":       p.Error,
		"synComment":  p.Syntax.Comment,
		"synKeyword":  p.Syntax.Keyword,
		"synString":   p.Syntax.String,
		"synNumber":   p.Syntax.Number,
		"synFunction": p.Syntax.Function,
		"synType":     p.Syntax.Type,
		"synVariable": p.Syntax.Variable,
		"synConstant": p.Syntax.Constant,
		"synOperator": p.Syntax.Operator,
		"synPunct":    p.Syntax.Punctuation,
		"synTag":      p.Syntax.Tag,
		"synProperty": p.Syntax.Property,
	}
	if diy.FontFamily != "" {
		defs["ohlaoFontFamily"] = diy.FontFamily
	}
	doc := map[string]any{
		"$schema": "https://opencode.ai/theme.json",
		"defs":    defs,
		"theme": map[string]any{
			"name":                    themeName,
			"primary":                 "primary",
			"secondary":               "secondary",
			"accent":                  "primary",
			"error":                   "error",
			"warning":                 "warning",
			"success":                 "success",
			"info":                    "secondary",
			"text":                    "fg",
			"textMuted":               "muted",
			"background":              "bg",
			"backgroundPanel":         "surface",
			"backgroundElement":       "card",
			"border":                  "border",
			"borderActive":            "primary",
			"borderSubtle":            "border",
			"diffAdded":               p.Syntax.DiffAdded,
			"diffRemoved":             p.Syntax.DiffRemoved,
			"diffContext":             "muted",
			"diffHunkHeader":          "secondary",
			"diffHighlightAdded":      p.Syntax.DiffAdded,
			"diffHighlightRemoved":    p.Syntax.DiffRemoved,
			"diffAddedBg":             "surface",
			"diffRemovedBg":           "surface",
			"diffContextBg":           "bg",
			"diffLineNumber":          "muted",
			"diffAddedLineNumberBg":   "surface",
			"diffRemovedLineNumberBg": "surface",
			"markdownText":            "fg",
			"markdownHeading":         "primary",
			"markdownLink":            "secondary",
			"markdownLinkText":        "primary",
			"markdownCode":            "synFunction",
			"markdownBlockQuote":      "muted",
			"markdownEmph":            "synKeyword",
			"markdownStrong":          "fg",
			"markdownHorizontalRule":  "border",
			"markdownListItem":        "primary",
			"markdownListEnumeration": "secondary",
			"markdownImage":           "secondary",
			"markdownImageText":       "muted",
			"markdownCodeBlock":       "fg",
			"syntaxComment":           "synComment",
			"syntaxKeyword":           "synKeyword",
			"syntaxFunction":          "synFunction",
			"syntaxVariable":          "synVariable",
			"syntaxString":            "synString",
			"syntaxNumber":            "synNumber",
			"syntaxType":              "synType",
			"syntaxOperator":          "synOperator",
			"syntaxPunctuation":       "synPunct",
		},
	}
	return fsutil.MarshalJSONPrettyNoEscape(doc)
}

func buildPiThemeJSON(p CraftSkinPack) ([]byte, error) {
	themeName := "ohlao-" + p.ID
	doc := map[string]any{
		"$schema": "https://pi.dev/schemas/theme.schema.json",
		"name":    themeName,
		"vars": map[string]any{
			"bg":        p.Background,
			"surface":   p.Surface,
			"card":      p.Card,
			"fg":        p.Foreground,
			"muted":     p.Muted,
			"primary":   p.Accent,
			"secondary": p.Secondary,
			"border":    p.Border,
			"selection": p.SelectionBg,
			"success":   p.Success,
			"warning":   p.Warning,
			"error":     p.Error,
		},
		"colors": map[string]any{
			"accent":             "primary",
			"border":             "border",
			"borderAccent":       "primary",
			"borderMuted":        "border",
			"success":            "success",
			"error":              "error",
			"warning":            "warning",
			"muted":              "muted",
			"dim":                "muted",
			"text":               "fg",
			"thinkingText":       "muted",
			"selectedBg":         "selection",
			"userMessageBg":      "surface",
			"userMessageText":    "fg",
			"customMessageBg":    "card",
			"customMessageText":  "fg",
			"customMessageLabel": "primary",
			"toolPendingBg":      "surface",
			"toolSuccessBg":      "surface",
			"toolErrorBg":        "surface",
			"toolTitle":          "primary",
			"toolOutput":         "fg",
			"mdHeading":          "primary",
			"mdLink":             "secondary",
			"mdLinkUrl":          "muted",
			"mdCode":             p.Syntax.Function,
			"mdCodeBlock":        "fg",
			"mdCodeBlockBorder":  "border",
			"mdQuote":            "muted",
			"mdQuoteBorder":      "border",
			"mdHr":               "border",
			"mdListBullet":       "primary",
			"toolDiffAdded":      p.Syntax.DiffAdded,
			"toolDiffRemoved":    p.Syntax.DiffRemoved,
			"toolDiffContext":    "muted",
			"syntaxComment":      p.Syntax.Comment,
			"syntaxKeyword":      p.Syntax.Keyword,
			"syntaxFunction":     p.Syntax.Function,
			"syntaxVariable":     p.Syntax.Variable,
			"syntaxString":       p.Syntax.String,
			"syntaxNumber":       p.Syntax.Number,
			"syntaxType":         p.Syntax.Type,
			"syntaxOperator":     p.Syntax.Operator,
			"syntaxPunctuation":  p.Syntax.Punctuation,
			"thinkingOff":        "muted",
			"thinkingMinimal":    "secondary",
			"thinkingLow":        "secondary",
			"thinkingMedium":     "primary",
			"thinkingHigh":       p.Syntax.Type,
			"thinkingXhigh":      "warning",
			"bashMode":           "primary",
		},
	}
	return fsutil.MarshalJSONPrettyNoEscape(doc)
}

func buildWindowsTerminalSchemeObject(p CraftSkinPack) map[string]any {
	return map[string]any{
		"name":                "OHLAO Craft - " + p.Name,
		"background":          p.Background,
		"foreground":          p.Foreground,
		"cursorColor":         p.Accent,
		"selectionBackground": p.SelectionBg,
		"black":               p.ANSI.Black,
		"red":                 p.ANSI.Red,
		"green":               p.ANSI.Green,
		"yellow":              p.ANSI.Yellow,
		"blue":                p.ANSI.Blue,
		"purple":              p.ANSI.Magenta,
		"cyan":                p.ANSI.Cyan,
		"white":               p.ANSI.White,
		"brightBlack":         p.ANSI.BrightBlack,
		"brightRed":           p.ANSI.BrightRed,
		"brightGreen":         p.ANSI.BrightGreen,
		"brightYellow":        p.ANSI.BrightYellow,
		"brightBlue":          p.ANSI.BrightBlue,
		"brightPurple":        p.ANSI.BrightMagenta,
		"brightCyan":          p.ANSI.BrightCyan,
		"brightWhite":         p.ANSI.BrightWhite,
	}
}

func buildGeminiCustomThemeObject(p CraftSkinPack) map[string]any {
	themeName := "ohlao-" + p.ID
	return map[string]any{
		"name":           themeName,
		"type":           "custom",
		"Background":     p.Background,
		"Foreground":     p.Foreground,
		"LightBlue":      p.Secondary,
		"AccentBlue":     p.Accent,
		"AccentPurple":   p.Syntax.Type,
		"AccentCyan":     p.Syntax.Property,
		"AccentGreen":    p.Success,
		"AccentYellow":   p.Warning,
		"AccentRed":      p.Error,
		"Comment":        p.Syntax.Comment,
		"Gray":           p.Muted,
		"DiffAdded":      p.Syntax.DiffAdded,
		"DiffRemoved":    p.Syntax.DiffRemoved,
		"DiffModified":   p.Secondary,
		"GradientColors": []string{p.Accent, p.Secondary, p.Syntax.Type},
	}
}

func buildAntigravityThemeVars(p CraftSkinPack, diy SkinDIYConfig) map[string]string {
	vars := map[string]string{
		"--background":         p.Background,
		"--content":            p.Background,
		"--foreground":         p.Foreground,
		"--sidebar":            p.Surface,
		"--card":               p.Card,
		"--primary":            p.Accent,
		"--primary-foreground": p.AccentForeground,
		"--accent":             p.Accent,
		"--border":             p.Border,
		"--card-border":        p.Border,
		"--muted-foreground":   p.Muted,
		"--syntax-comment":     p.Syntax.Comment,
		"--syntax-keyword":     p.Syntax.Keyword,
		"--syntax-string":      p.Syntax.String,
		"--syntax-number":      p.Syntax.Number,
		"--syntax-function":    p.Syntax.Function,
		"--syntax-variable":    p.Syntax.Variable,
		"--syntax-constant":    p.Syntax.Constant,
		"--syntax-operator":    p.Syntax.Operator,
		"--syntax-punctuation": p.Syntax.Punctuation,
		"--syntax-tag":         p.Syntax.Tag,
		"--syntax-property":    p.Syntax.Property,
	}
	if diy.FontFamily != "" {
		vars["--editor-font-family"] = fmt.Sprintf("'%s', ui-monospace, Consolas, monospace", diy.FontFamily)
		vars["--font-mono"] = vars["--editor-font-family"]
	}
	if diy.FontSize >= 12 && diy.FontSize <= 18 {
		vars["--ag-chat-font-size"] = fmt.Sprintf("%dpx", diy.FontSize)
	}
	return vars
}

func buildCodexTmThemeXML(p CraftSkinPack) []byte {
	themeName := "ohlao-" + p.ID
	xml := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>name</key>
  <string>%s (%s)</string>
  <key>settings</key>
  <array>
    <dict>
      <key>settings</key>
      <dict>
        <key>background</key><string>%s</string>
        <key>foreground</key><string>%s</string>
        <key>caret</key><string>%s</string>
        <key>selection</key><string>%s</string>
        <key>lineHighlight</key><string>%s</string>
      </dict>
    </dict>
    <dict><key>name</key><string>Comment</string><key>scope</key><string>comment</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>Keyword</string><key>scope</key><string>keyword, storage</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>String</string><key>scope</key><string>string</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>Number</string><key>scope</key><string>constant.numeric</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>Function</string><key>scope</key><string>entity.name.function, support.function</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>Type</string><key>scope</key><string>entity.name.type, entity.name.class, support.type</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>Variable</string><key>scope</key><string>variable</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
  </array>
</dict>
</plist>
`, themeName, p.Name, p.Background, p.Foreground, p.Accent, p.SelectionBg, p.Surface,
		p.Syntax.Comment, p.Syntax.Keyword, p.Syntax.String, p.Syntax.Number,
		p.Syntax.Function, p.Syntax.Type, p.Syntax.Variable)
	return []byte(xml)
}

const (
	skinCSSMarkerStart = "/* __OHLAO_CRAFT_SKIN_START__ */"
	skinCSSMarkerEnd   = "/* __OHLAO_CRAFT_SKIN_END__ */"
)

func wallpaperURLForCSS(raw string) string {
	clean := SanitizeSkinWallpaperURL(raw)
	if clean == "" {
		return ""
	}
	low := strings.ToLower(clean)
	if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "file://") {
		return clean
	}
	slash := filepath.ToSlash(clean)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return "file://" + slash
}

func buildElectronCraftCSSBlock(p CraftSkinPack, diy SkinDIYConfig) string {
	return strings.TrimSuffix(injectOrReplaceScopedSkinCSS("", p, diy, AllSkinScopeSet()), "\n")
}

func injectOrReplaceSkinCSS(orig string, p CraftSkinPack, diy SkinDIYConfig) string {
	return injectOrReplaceScopedSkinCSS(orig, p, diy, AllSkinScopeSet())
}

func stripSkinCSSBlock(s string) string {
	for {
		start := strings.Index(s, skinCSSMarkerStart)
		if start < 0 {
			break
		}
		end := strings.Index(s[start:], skinCSSMarkerEnd)
		if end < 0 {
			s = s[:start]
			break
		}
		endPos := start + end + len(skinCSSMarkerEnd)
		for endPos < len(s) && (s[endPos] == '\r' || s[endPos] == '\n') {
			endPos++
		}
		for start > 0 && (s[start-1] == '\r' || s[start-1] == '\n') {
			start--
		}
		if start > 0 {
			s = s[:start] + "\n" + s[endPos:]
		} else {
			s = s[endPos:]
		}
	}
	return s
}

func diyHasCustomDesktopEffects(diy SkinDIYConfig) bool {
	return diy.FontFamily != "" ||
		(diy.FontSize > 0 && diy.FontSize != 14) ||
		!diy.FontLigatures ||
		(diy.BorderRadius > 0 && diy.BorderRadius != 10) ||
		(diy.GlassBlur > 0 && diy.GlassBlur != 12) ||
		(diy.BgOpacity > 0 && diy.BgOpacity < 100) ||
		diy.WallpaperPreset != "" ||
		diy.WallpaperURL != "" ||
		diy.SmoothCursor ||
		diy.WindowAcrylic ||
		diy.RetroCRT ||
		diy.CustomCSS != ""
}

// ---------- 6. Windows Terminal settings.json 无损合并与还原 ----------

func detectWindowsTerminalSettingsPath() string {
	if custom := strings.TrimSpace(os.Getenv("AG_SKIN_WT_SETTINGS")); custom != "" {
		return custom
	}
	lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if lad == "" {
		return ""
	}
	if matches, _ := filepath.Glob(filepath.Join(lad, "Packages", "Microsoft.WindowsTerminal*", "LocalState", "settings.json")); len(matches) > 0 {
		sort.Strings(matches)
		return matches[0]
	}
	unpackaged := filepath.Join(lad, "Microsoft", "Windows Terminal", "settings.json")
	if fsutil.Exists(unpackaged) || fsutil.Exists(filepath.Dir(unpackaged)) {
		return unpackaged
	}
	return ""
}

func extractWindowsTerminalColorScheme(content string) (string, bool) {
	profRaw, ok := skinJSONCGetRawField(content, "profiles")
	if !ok {
		return "", false
	}
	defRaw, ok := skinJSONCGetRawField(profRaw, "defaults")
	if !ok {
		return "", false
	}
	return SkinJSONCGetStringField(defRaw, "colorScheme")
}

func patchWindowsTerminalSettingsJSONC(raw string, pack CraftSkinPack, diy SkinDIYConfig) (string, error) {
	schemeObj := buildWindowsTerminalSchemeObject(pack)
	schemeName, _ := schemeObj["name"].(string)

	var schemes []any
	if schemesRaw, ok := skinJSONCGetRawField(raw, "schemes"); ok && strings.TrimSpace(schemesRaw) != "" {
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

	schemesJSON, err := skinMarshalInlineValue(schemes, "  ")
	if err != nil {
		return "", err
	}
	next, err := skinJSONCSetRawField(raw, "schemes", schemesJSON, "  ")
	if err != nil {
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
	defRaw, err = SkinJSONCSetField(defRaw, "colorScheme", schemeName, "      ")
	if err != nil {
		return "", err
	}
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
		if diy.GlassBlur > 0 {
			if updatedDef, aerr := SkinJSONCSetField(defRaw, "useAcrylic", true, "      "); aerr == nil {
				defRaw = updatedDef
			}
		}
	}
	profRaw, err = skinJSONCSetRawField(profRaw, "defaults", defRaw, "    ")
	if err != nil {
		return "", err
	}
	return skinJSONCSetRawField(next, "profiles", profRaw, "  ")
}

func revertWindowsTerminalSettingsJSONC(raw string, origScheme string, origHadScheme bool) string {
	next := raw
	if schemesRaw, ok := skinJSONCGetRawField(next, "schemes"); ok && strings.TrimSpace(schemesRaw) != "" {
		cleanArr := skinNormalizeJSONCToJSON(schemesRaw)
		var parsed []any
		if json.Unmarshal([]byte(cleanArr), &parsed) == nil {
			kept := make([]any, 0, len(parsed))
			for _, item := range parsed {
				if m, okM := item.(map[string]any); okM {
					if n, _ := m["name"].(string); strings.HasPrefix(n, "OHLAO Craft - ") {
						continue
					}
				}
				kept = append(kept, item)
			}
			if schemesJSON, err := skinMarshalInlineValue(kept, "  "); err == nil {
				if updated, uerr := skinJSONCSetRawField(next, "schemes", schemesJSON, "  "); uerr == nil {
					next = updated
				}
			}
		}
	}
	if profRaw, ok := skinJSONCGetRawField(next, "profiles"); ok {
		if defRaw, okD := skinJSONCGetRawField(profRaw, "defaults"); okD {
			var err error
			if origHadScheme {
				defRaw, err = SkinJSONCSetField(defRaw, "colorScheme", origScheme, "      ")
			} else if cur, _ := SkinJSONCGetStringField(defRaw, "colorScheme"); strings.HasPrefix(cur, "OHLAO Craft - ") {
				defRaw, err = skinJSONCDeleteField(defRaw, "colorScheme")
			}
			if err == nil {
				if updatedProf, perr := skinJSONCSetRawField(profRaw, "defaults", defRaw, "    "); perr == nil {
					if updatedRoot, rerr := skinJSONCSetRawField(next, "profiles", updatedProf, "  "); rerr == nil {
						next = updatedRoot
					}
				}
			}
		}
	}
	return next
}

// ---------- 7. Codex TOML `[tui]` 保注释无损编辑器 ----------

var skinTomlThemeLineRe = regexp.MustCompile(`^(\s*)theme\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)

func isTomlSectionHeader(trim string) bool {
	return strings.HasPrefix(trim, "[") && !strings.HasPrefix(trim, "#")
}

func isTomlTUISectionHeader(trim string) bool {
	if !strings.HasPrefix(trim, "[tui]") {
		return false
	}
	rest := strings.TrimSpace(trim[len("[tui]"):])
	return rest == "" || strings.HasPrefix(rest, "#")
}

func skinExtractCodexTUITheme(content string) (string, bool) {
	norm := strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n")
	inTUI := false
	for _, line := range strings.Split(norm, "\n") {
		trim := strings.TrimSpace(line)
		if isTomlSectionHeader(trim) {
			inTUI = isTomlTUISectionHeader(trim)
			continue
		}
		if !inTUI || trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if m := skinTomlThemeLineRe.FindStringSubmatch(line); len(m) == 4 {
			return strings.Trim(m[2], `"'`), true
		}
	}
	return "", false
}

func skinPatchCodexTUITOML(content, themeVal string) string {
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	raw := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(raw, "\r\n") {
		nl = "\r\n"
	}
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	if strings.TrimSpace(norm) == "" {
		out := fmt.Sprintf("[tui]%stheme = %q%s", nl, themeVal, nl)
		if hasBOM {
			out = "\xEF\xBB\xBF" + out
		}
		return out
	}

	lines := strings.Split(norm, "\n")
	hadTrailingNL := false
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		hadTrailingNL = true
		lines = lines[:len(lines)-1]
	}

	tuiIdx := -1
	tuiEnd := len(lines)
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if isTomlSectionHeader(trim) {
			if tuiIdx < 0 && isTomlTUISectionHeader(trim) {
				tuiIdx = i
				continue
			}
			if tuiIdx >= 0 {
				tuiEnd = i
				break
			}
		}
	}

	var outLines []string
	if tuiIdx < 0 {
		outLines = append(outLines, lines...)
		if len(outLines) > 0 && strings.TrimSpace(outLines[len(outLines)-1]) != "" {
			outLines = append(outLines, "")
		}
		outLines = append(outLines, "[tui]", fmt.Sprintf("theme = %q", themeVal))
		hadTrailingNL = true
	} else {
		replaced := false
		for i := tuiIdx + 1; i < tuiEnd; i++ {
			trim := strings.TrimSpace(lines[i])
			if trim == "" || strings.HasPrefix(trim, "#") {
				continue
			}
			if m := skinTomlThemeLineRe.FindStringSubmatch(lines[i]); len(m) == 4 {
				lines[i] = fmt.Sprintf("%stheme = %q%s", m[1], themeVal, m[3])
				replaced = true
				break
			}
		}
		if replaced {
			outLines = lines
		} else {
			outLines = append(outLines, lines[:tuiIdx+1]...)
			outLines = append(outLines, fmt.Sprintf("theme = %q", themeVal))
			outLines = append(outLines, lines[tuiIdx+1:]...)
		}
	}

	res := strings.Join(outLines, nl)
	if hadTrailingNL {
		res += nl
	}
	if hasBOM {
		res = "\xEF\xBB\xBF" + res
	}
	return res
}

func skinRevertCodexTUITOML(content string, origTheme string, origHadTheme bool) string {
	if origHadTheme {
		return skinPatchCodexTUITOML(content, origTheme)
	}
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	raw := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(raw, "\r\n") {
		nl = "\r\n"
	}
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	hadTrailingNL := len(lines) > 0 && lines[len(lines)-1] == ""
	if hadTrailingNL {
		lines = lines[:len(lines)-1]
	}

	tuiIdx := -1
	tuiEnd := len(lines)
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if isTomlSectionHeader(trim) {
			if tuiIdx < 0 && isTomlTUISectionHeader(trim) {
				tuiIdx = i
				continue
			}
			if tuiIdx >= 0 {
				tuiEnd = i
				break
			}
		}
	}
	if tuiIdx < 0 {
		return content
	}

	keptTUI := make([]string, 0, tuiEnd-tuiIdx)
	hasNonEmptyInTUI := false
	for i := tuiIdx + 1; i < tuiEnd; i++ {
		trim := strings.TrimSpace(lines[i])
		if trim != "" && !strings.HasPrefix(trim, "#") {
			if m := skinTomlThemeLineRe.FindStringSubmatch(lines[i]); len(m) == 4 {
				val := strings.Trim(m[2], `"'`)
				if strings.HasPrefix(val, "ohlao-") {
					continue
				}
			}
			hasNonEmptyInTUI = true
		} else if strings.HasPrefix(trim, "#") {
			hasNonEmptyInTUI = true
		}
		keptTUI = append(keptTUI, lines[i])
	}

	var outLines []string
	outLines = append(outLines, lines[:tuiIdx]...)
	if hasNonEmptyInTUI {
		outLines = append(outLines, lines[tuiIdx])
		outLines = append(outLines, keptTUI...)
	} else if len(outLines) > 0 && strings.TrimSpace(outLines[len(outLines)-1]) == "" {
		outLines = outLines[:len(outLines)-1]
	}
	outLines = append(outLines, lines[tuiEnd:]...)
	res := strings.Join(outLines, nl)
	if hadTrailingNL && res != "" {
		res += nl
	}
	if hasBOM {
		res = "\xEF\xBB\xBF" + res
	}
	return res
}

// ---------- 7b. 终端提示符配色同步与无损手术还原 (PowerShell / Starship / Oh-My-Posh) ----------

const (
	PsPromptMarkerStart       = "# >>> OHLAO-PROMPT-START >>>"
	psPromptMarkerEnd         = "# <<< OHLAO-PROMPT-END <<<"
	ompPromptMarkerStart      = "# >>> OHLAO-OMP-START >>>"
	ompPromptMarkerEnd        = "# <<< OHLAO-OMP-END <<<"
	StarshipPromptMarkerStart = "# >>> OHLAO-STARSHIP-START >>>"
	starshipPromptMarkerEnd   = "# <<< OHLAO-STARSHIP-END <<<"
)

var (
	skinStarshipPaletteLineRe = regexp.MustCompile(`^(\s*)palette\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)
	skinOMPCommandSegRe       = regexp.MustCompile(`(?i)"type"\s*:\s*"command"`)
	skinLookPathFn            = exec.LookPath
)

func SetSkinLookPathForTest(fn func(string) (string, error)) func() {
	skinHookMu.Lock()
	prev := skinLookPathFn
	skinLookPathFn = fn
	skinHookMu.Unlock()
	return func() {
		skinHookMu.Lock()
		skinLookPathFn = prev
		skinHookMu.Unlock()
	}
}

func getSkinLookPathFn() func(string) (string, error) {
	skinHookMu.RLock()
	fn := skinLookPathFn
	skinHookMu.RUnlock()
	if fn == nil {
		return exec.LookPath
	}
	return fn
}

func sanitizePromptSafeSlug(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "craft"
	}
	return out
}

func skinHexToRGBInts(rawHex, fallbackHex string) (int, int, int, string) {
	clean := SanitizeSkinHexColor(rawHex)
	if clean == "" {
		clean = SanitizeSkinHexColor(fallbackHex)
	}
	if clean == "" {
		clean = "#38BDF8"
	}
	rv, _ := strconv.ParseInt(clean[1:3], 16, 32)
	gv, _ := strconv.ParseInt(clean[3:5], 16, 32)
	bv, _ := strconv.ParseInt(clean[5:7], 16, 32)
	return int(rv), int(gv), int(bv), clean
}

func isSafeShellLiteralPath(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	return !strings.ContainsAny(p, "'\"`$;&|<>()\r\n\x00")
}

func isPathWithinAllowedRoot(cand, root string) bool {
	if cand == "" || root == "" {
		return false
	}
	cClean := filepath.Clean(cand)
	rClean := filepath.Clean(root)
	if runtime.GOOS == "windows" {
		cClean = strings.ToLower(cClean)
		rClean = strings.ToLower(rClean)
	}
	if cClean == rClean {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(rClean, sep) {
		rClean += sep
	}
	return strings.HasPrefix(cClean, rClean)
}

// validateSafePromptPath 严格校验终端提示符配置路径，阻断路径穿越(..)、UNC 网络路径、符号链接逃逸与命令注入元字符。
func ValidateSafePromptPath(rawPath string, allowedExts ...string) (string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", fmt.Errorf("提示符配置路径为空")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n`$;&|<>\"'") {
		return "", fmt.Errorf("提示符路径包含非法控制字符或命令元字符")
	}
	if strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, "//") {
		return "", fmt.Errorf("禁止使用 UNC 网络共享路径作为提示符配置")
	}
	for _, seg := range strings.FieldsFunc(trimmed, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return "", fmt.Errorf("禁止路径穿越 (..)")
		}
	}
	abs, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(abs, `\\`) {
		return "", fmt.Errorf("禁止访问设备或网络路径")
	}

	if len(allowedExts) > 0 {
		ext := strings.ToLower(filepath.Ext(abs))
		extOK := false
		for _, allow := range allowedExts {
			if ext == strings.ToLower(allow) {
				extOK = true
				break
			}
		}
		if !extOK {
			return "", fmt.Errorf("不支持的提示符配置文件扩展名: %s", ext)
		}
	}

	rawRoots := []string{
		host.HomeDir(),
		host.AppDataDir(),
		os.Getenv("LOCALAPPDATA"),
	}
	allowedRoots := make([]string, 0, len(rawRoots)*2)
	for _, r := range rawRoots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if rAbs, aerr := filepath.Abs(filepath.Clean(r)); aerr == nil {
			allowedRoots = append(allowedRoots, rAbs)
			if rReal, rerr := filepath.EvalSymlinks(rAbs); rerr == nil {
				allowedRoots = append(allowedRoots, rReal)
			}
		}
	}

	// 严禁将提示符配置指向系统或用户临时目录（如 /tmp 或 %LOCALAPPDATA%\Temp）；
	// 仅当单元测试将 HOME/USERPROFILE 沙箱置于 os.TempDir() 子目录内时，才按沙箱 HOME 边界精确放行。
	var blockedTempRoots []string
	if sysTmp := strings.TrimSpace(os.TempDir()); sysTmp != "" {
		if tAbs, terr := filepath.Abs(filepath.Clean(sysTmp)); terr == nil {
			homeAbs, _ := filepath.Abs(filepath.Clean(host.HomeDir()))
			if !isPathWithinAllowedRoot(homeAbs, tAbs) {
				blockedTempRoots = append(blockedTempRoots, tAbs)
				if tReal, rerr := filepath.EvalSymlinks(tAbs); rerr == nil {
					blockedTempRoots = append(blockedTempRoots, tReal)
				}
			}
		}
	}

	checkCandidate := func(target string) bool {
		for _, bt := range blockedTempRoots {
			if isPathWithinAllowedRoot(target, bt) {
				return false
			}
		}
		for _, root := range allowedRoots {
			if isPathWithinAllowedRoot(target, root) {
				return true
			}
		}
		return false
	}
	if !checkCandidate(abs) {
		return "", fmt.Errorf("路径超出当前用户安全配置目录范围: %s", abs)
	}

	// 向上查找最深已存在祖先目录并解析符号链接，防止目录级软链接越界写入系统区
	anc := abs
	var relParts []string
	for {
		if _, stErr := os.Lstat(anc); stErr == nil {
			break
		}
		parent := filepath.Dir(anc)
		if parent == anc {
			break
		}
		relParts = append([]string{filepath.Base(anc)}, relParts...)
		anc = parent
	}
	if realAnc, evalErr := filepath.EvalSymlinks(anc); evalErr == nil {
		realFull := realAnc
		if len(relParts) > 0 {
			realFull = filepath.Join(append([]string{realAnc}, relParts...)...)
		}
		if !checkCandidate(realFull) {
			return "", fmt.Errorf("检测到符号链接逃逸，已拒绝写入受保护路径")
		}
	}
	if fi, lerr := os.Lstat(abs); lerr == nil && (fi.Mode()&os.ModeSymlink != 0) {
		realTarget, evalErr := filepath.EvalSymlinks(abs)
		if evalErr != nil || !checkCandidate(realTarget) {
			return "", fmt.Errorf("检测到提示符配置文件符号链接越界，已拒绝写入")
		}
	}
	return abs, nil
}

func ResolvePromptTargetPath(engine string) (string, error) {
	home := host.HomeDir()
	switch engine {
	case "powershell":
		if override := strings.TrimSpace(os.Getenv("AG_SKIN_POWERSHELL_PROFILE")); override != "" {
			return ValidateSafePromptPath(override, ".ps1")
		}
		var cand string
		if runtime.GOOS == "windows" {
			pwsh7 := filepath.Join(home, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1")
			winps := filepath.Join(home, "Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1")
			lookFn := getSkinLookPathFn()
			if fsutil.Exists(winps) && !fsutil.Exists(pwsh7) {
				cand = winps
			} else if fsutil.Exists(pwsh7) && !fsutil.Exists(winps) {
				cand = pwsh7
			} else if _, lookErr := lookFn("pwsh"); lookErr == nil {
				cand = pwsh7
			} else {
				cand = winps
			}
		} else {
			cand = filepath.Join(home, ".config", "powershell", "Microsoft.PowerShell_profile.ps1")
		}
		return ValidateSafePromptPath(cand, ".ps1")

	case "starship":
		if override := strings.TrimSpace(os.Getenv("AG_SKIN_STARSHIP_CONFIG")); override != "" {
			return ValidateSafePromptPath(override, ".toml")
		}
		if envCfg := strings.TrimSpace(os.Getenv("STARSHIP_CONFIG")); envCfg != "" {
			return ValidateSafePromptPath(envCfg, ".toml")
		}
		return ValidateSafePromptPath(filepath.Join(home, ".config", "starship.toml"), ".toml")

	case "oh-my-posh":
		if override := strings.TrimSpace(os.Getenv("AG_SKIN_OMP_CONFIG")); override != "" {
			return ValidateSafePromptPath(override, ".json")
		}
		userOMP := filepath.Join(home, ".config", "oh-my-posh", "config.omp.json")
		if fsutil.Exists(userOMP) {
			return ValidateSafePromptPath(userOMP, ".json")
		}
		return ValidateSafePromptPath(filepath.Join(home, ".config", "oh-my-posh", "themes", "ohlao-craft.omp.json"), ".json")
	}
	return "", fmt.Errorf("未知提示符引擎: %s", engine)
}

func injectOrReplaceMarkedBlock(existing, block, startMarker, endMarker string) string {
	hasBOM := strings.HasPrefix(existing, "\xEF\xBB\xBF")
	body := strings.TrimPrefix(existing, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(body, "\r\n") {
		nl = "\r\n"
	}
	normBlock := strings.ReplaceAll(strings.TrimSpace(block), "\r\n", "\n")
	if nl == "\r\n" {
		normBlock = strings.ReplaceAll(normBlock, "\n", "\r\n")
	}
	sIdx := strings.Index(body, startMarker)
	eIdx := strings.Index(body, endMarker)
	var out string
	if sIdx >= 0 && eIdx > sIdx {
		out = body[:sIdx] + normBlock + body[eIdx+len(endMarker):]
	} else if strings.TrimSpace(body) == "" {
		out = normBlock + nl
	} else {
		out = strings.TrimRight(body, "\r\n") + nl + nl + normBlock + nl
	}
	if hasBOM {
		out = "\xEF\xBB\xBF" + out
	}
	return out
}

func stripMarkedPromptBlock(existing, startMarker, endMarker string) string {
	hasBOM := strings.HasPrefix(existing, "\xEF\xBB\xBF")
	body := strings.TrimPrefix(existing, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(body, "\r\n") {
		nl = "\r\n"
	}
	sIdx := strings.Index(body, startMarker)
	eIdx := strings.Index(body, endMarker)
	if sIdx < 0 || eIdx <= sIdx {
		return existing
	}
	before := strings.TrimRight(body[:sIdx], " \t\r\n")
	after := strings.TrimLeft(body[eIdx+len(endMarker):], "\r\n")
	var out string
	switch {
	case before == "" && after == "":
		out = ""
	case before == "":
		out = after
	case after == "":
		out = before + nl
	default:
		out = before + nl + nl + after
	}
	if hasBOM && out != "" {
		out = "\xEF\xBB\xBF" + out
	}
	return out
}

func buildPowerShellPromptBlock(pack CraftSkinPack) string {
	ar, ag, ab, accentHex := skinHexToRGBInts(pack.Accent, "#38BDF8")
	sr, sg, sb, secHex := skinHexToRGBInts(pack.Secondary, "#818CF8")
	gr, gg, gb, okHex := skinHexToRGBInts(pack.Success, "#34D399")
	er, eg, eb, errHex := skinHexToRGBInts(pack.Error, "#FB7185")
	_, _, _, strHex := skinHexToRGBInts(pack.Syntax.String, okHex)
	_, _, _, opHex := skinHexToRGBInts(pack.Syntax.Operator, accentHex)
	_, _, _, cmtHex := skinHexToRGBInts(pack.Muted, "#64748B")
	slug := sanitizePromptSafeSlug(pack.ID)

	var b strings.Builder
	b.WriteString(PsPromptMarkerStart + "\n")
	fmt.Fprintf(&b, "# Managed by OHLAO Studio (pack: %s) - lossless surgical block\n", slug)
	b.WriteString("if (Get-Module -ListAvailable -Name PSReadLine) {\n")
	b.WriteString("    try {\n")
	b.WriteString("        Set-PSReadLineOption -Colors @{\n")
	fmt.Fprintf(&b, "            Command   = '%s'\n", accentHex)
	fmt.Fprintf(&b, "            Parameter = '%s'\n", secHex)
	fmt.Fprintf(&b, "            String    = '%s'\n", strHex)
	fmt.Fprintf(&b, "            Operator  = '%s'\n", opHex)
	fmt.Fprintf(&b, "            Comment   = '%s'\n", cmtHex)
	fmt.Fprintf(&b, "            Error     = '%s'\n", errHex)
	b.WriteString("        } -ErrorAction SilentlyContinue\n")
	b.WriteString("    } catch {}\n")
	b.WriteString("}\n")
	b.WriteString("function global:prompt {\n")
	b.WriteString("    $lastOk = $?\n")
	b.WriteString("    $esc = [char]27\n")
	b.WriteString("    $cwd = $executionContext.SessionState.Path.CurrentLocation.Path\n")
	b.WriteString("    if ($HOME -and $cwd.StartsWith($HOME, [System.StringComparison]::OrdinalIgnoreCase)) {\n")
	b.WriteString("        $cwd = '~' + $cwd.Substring($HOME.Length)\n")
	b.WriteString("    }\n")
	fmt.Fprintf(&b, "    $symColor = if ($lastOk) { \"$esc[38;2;%d;%d;%dm\" } else { \"$esc[38;2;%d;%d;%dm\" }\n", gr, gg, gb, er, eg, eb)
	fmt.Fprintf(&b, "    return \"$esc[38;2;%d;%d;%dm✦ OHLAO$esc[0m $esc[38;2;%d;%d;%dm$cwd$esc[0m $symColor❯$esc[0m \"\n", ar, ag, ab, sr, sg, sb)
	b.WriteString("}\n")
	b.WriteString(psPromptMarkerEnd)
	return b.String()
}

// ompJSONHasCommandSegment 递归扫描目标 Oh-My-Posh 配置，拦截任何包含 "type": "command" 的命令执行型段落。
func ompJSONHasCommandSegment(raw string) (bool, error) {
	if strings.TrimSpace(raw) == "" {
		return false, nil
	}
	if skinOMPCommandSegRe.MatchString(raw) {
		return true, nil
	}
	cleanJSON := skinNormalizeJSONCToJSON(raw)
	var doc any
	if err := json.Unmarshal([]byte(cleanJSON), &doc); err != nil {
		return false, fmt.Errorf("Oh-My-Posh 配置 JSON 语法无效: %w", err)
	}
	var walk func(v any, depth int) bool
	walk = func(v any, depth int) bool {
		if depth > 24 || v == nil {
			return false
		}
		switch node := v.(type) {
		case map[string]any:
			if tStr, ok := node["type"].(string); ok && strings.EqualFold(strings.TrimSpace(tStr), "command") {
				return true
			}
			for _, sub := range node {
				if walk(sub, depth+1) {
					return true
				}
			}
		case []any:
			for _, elem := range node {
				if walk(elem, depth+1) {
					return true
				}
			}
		}
		return false
	}
	return walk(doc, 0), nil
}

func skinExtractStarshipTopPalette(content string) (string, bool) {
	norm := strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n")
	for _, line := range strings.Split(norm, "\n") {
		trim := strings.TrimSpace(line)
		if isTomlSectionHeader(trim) {
			break
		}
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if m := skinStarshipPaletteLineRe.FindStringSubmatch(line); len(m) == 4 {
			return strings.Trim(m[2], `"'`), true
		}
	}
	return "", false
}

func patchStarshipTOML(content string, pack CraftSkinPack) (next string, origPalette string, hadOrig bool) {
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	base := stripMarkedPromptBlock(strings.TrimPrefix(content, "\xEF\xBB\xBF"), StarshipPromptMarkerStart, starshipPromptMarkerEnd)
	origPalette, hadOrig = skinExtractStarshipTopPalette(base)

	nl := "\n"
	if strings.Contains(base, "\r\n") {
		nl = "\r\n"
	}
	palName := "ohlao_" + strings.ReplaceAll(sanitizePromptSafeSlug(pack.ID), "-", "_")

	norm := strings.ReplaceAll(base, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	if len(lines) == 1 && lines[0] == "" {
		lines = nil
	}

	firstSec := len(lines)
	replaced := false
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if isTomlSectionHeader(trim) {
			firstSec = i
			break
		}
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if m := skinStarshipPaletteLineRe.FindStringSubmatch(line); len(m) == 4 {
			lines[i] = fmt.Sprintf("%spalette = %q%s", m[1], palName, m[3])
			replaced = true
			break
		}
	}
	if !replaced {
		insertAt := 0
		for insertAt < firstSec {
			t := strings.TrimSpace(lines[insertAt])
			if strings.HasPrefix(t, "#") {
				insertAt++
				continue
			}
			break
		}
		newLines := make([]string, 0, len(lines)+2)
		newLines = append(newLines, lines[:insertAt]...)
		newLines = append(newLines, fmt.Sprintf("palette = %q", palName))
		if insertAt < len(lines) && strings.TrimSpace(lines[insertAt]) != "" && isTomlSectionHeader(strings.TrimSpace(lines[insertAt])) {
			newLines = append(newLines, "")
		}
		newLines = append(newLines, lines[insertAt:]...)
		lines = newLines
	}

	safeHex := func(v, fb string) string {
		if c := SanitizeSkinHexColor(v); c != "" {
			return c
		}
		return fb
	}
	var blk strings.Builder
	blk.WriteString(StarshipPromptMarkerStart + "\n")
	fmt.Fprintf(&blk, "[palettes.%s]\n", palName)
	fmt.Fprintf(&blk, "background = %q\n", safeHex(pack.Background, "#1E1E2E"))
	fmt.Fprintf(&blk, "surface = %q\n", safeHex(pack.Surface, "#181825"))
	fmt.Fprintf(&blk, "card = %q\n", safeHex(pack.Card, "#313244"))
	fmt.Fprintf(&blk, "foreground = %q\n", safeHex(pack.Foreground, "#CDD6F4"))
	fmt.Fprintf(&blk, "muted = %q\n", safeHex(pack.Muted, "#6C7086"))
	fmt.Fprintf(&blk, "accent = %q\n", safeHex(pack.Accent, "#CBA6F7"))
	fmt.Fprintf(&blk, "secondary = %q\n", safeHex(pack.Secondary, "#89B4FA"))
	fmt.Fprintf(&blk, "success = %q\n", safeHex(pack.Success, "#A6E3A1"))
	fmt.Fprintf(&blk, "warning = %q\n", safeHex(pack.Warning, "#F9E2AF"))
	fmt.Fprintf(&blk, "error = %q\n", safeHex(pack.Error, "#F38BA8"))
	fmt.Fprintf(&blk, "black = %q\n", safeHex(pack.ANSI.Black, "#11111B"))
	fmt.Fprintf(&blk, "red = %q\n", safeHex(pack.ANSI.Red, "#F38BA8"))
	fmt.Fprintf(&blk, "green = %q\n", safeHex(pack.ANSI.Green, "#A6E3A1"))
	fmt.Fprintf(&blk, "yellow = %q\n", safeHex(pack.ANSI.Yellow, "#F9E2AF"))
	fmt.Fprintf(&blk, "blue = %q\n", safeHex(pack.ANSI.Blue, "#89B4FA"))
	fmt.Fprintf(&blk, "purple = %q\n", safeHex(pack.ANSI.Magenta, "#CBA6F7"))
	fmt.Fprintf(&blk, "cyan = %q\n", safeHex(pack.ANSI.Cyan, "#94E2D5"))
	fmt.Fprintf(&blk, "white = %q\n", safeHex(pack.ANSI.White, "#BAC2DE"))
	blk.WriteString(starshipPromptMarkerEnd)

	rebuilt := strings.Join(lines, nl)
	out := injectOrReplaceMarkedBlock(rebuilt, blk.String(), StarshipPromptMarkerStart, starshipPromptMarkerEnd)
	if hasBOM && !strings.HasPrefix(out, "\xEF\xBB\xBF") {
		out = "\xEF\xBB\xBF" + out
	}
	return out, origPalette, hadOrig
}

func revertStarshipTOML(content, origPalette string, origHadPalette bool) string {
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	stripped := stripMarkedPromptBlock(strings.TrimPrefix(content, "\xEF\xBB\xBF"), StarshipPromptMarkerStart, starshipPromptMarkerEnd)
	nl := "\n"
	if strings.Contains(stripped, "\r\n") {
		nl = "\r\n"
	}
	norm := strings.ReplaceAll(stripped, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	hadTrailingNL := len(lines) > 0 && lines[len(lines)-1] == ""
	if hadTrailingNL {
		lines = lines[:len(lines)-1]
	}

	outLines := make([]string, 0, len(lines))
	inTop := true
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if inTop && isTomlSectionHeader(trim) {
			inTop = false
		}
		if inTop && trim != "" && !strings.HasPrefix(trim, "#") {
			if m := skinStarshipPaletteLineRe.FindStringSubmatch(line); len(m) == 4 {
				curVal := strings.Trim(m[2], `"'`)
				if origHadPalette {
					outLines = append(outLines, fmt.Sprintf("%spalette = %q%s", m[1], origPalette, m[3]))
					continue
				}
				if strings.HasPrefix(curVal, "ohlao_") {
					continue
				}
			}
		}
		outLines = append(outLines, line)
	}
	// 清理顶部因删除 palette 行遗留的前置空行
	for len(outLines) > 0 && strings.TrimSpace(outLines[0]) == "" {
		outLines = outLines[1:]
	}
	res := strings.Join(outLines, nl)
	if hadTrailingNL && res != "" {
		res += nl
	}
	if hasBOM && res != "" {
		res = "\xEF\xBB\xBF" + res
	}
	return res
}

func buildOMPPaletteMap(pack CraftSkinPack) map[string]string {
	safeHex := func(v, fb string) string {
		if c := SanitizeSkinHexColor(v); c != "" {
			return c
		}
		return fb
	}
	return map[string]string{
		"background": safeHex(pack.Background, "#1E1E2E"),
		"surface":    safeHex(pack.Surface, "#181825"),
		"card":       safeHex(pack.Card, "#313244"),
		"foreground": safeHex(pack.Foreground, "#CDD6F4"),
		"muted":      safeHex(pack.Muted, "#6C7086"),
		"accent":     safeHex(pack.Accent, "#CBA6F7"),
		"accentFg":   safeHex(pack.AccentForeground, "#11111B"),
		"secondary":  safeHex(pack.Secondary, "#89B4FA"),
		"success":    safeHex(pack.Success, "#A6E3A1"),
		"warning":    safeHex(pack.Warning, "#F9E2AF"),
		"error":      safeHex(pack.Error, "#F38BA8"),
	}
}

// buildOhMyPoshThemeJSON 生成纯声明式 Oh-My-Posh v3 主题（严禁包含任何 command 执行型段落，根绝命令注入）。
func buildOhMyPoshThemeJSON(pack CraftSkinPack) ([]byte, error) {
	doc := map[string]any{
		"$schema":     "https://raw.githubusercontent.com/JanDeDobbeleer/oh-my-posh/main/themes/schema.json",
		"version":     3,
		"final_space": true,
		"palette":     buildOMPPaletteMap(pack),
		"blocks": []map[string]any{
			{
				"type":      "prompt",
				"alignment": "left",
				"segments": []map[string]any{
					{
						"type":       "path",
						"style":      "pill",
						"foreground": "p:accentFg",
						"background": "p:accent",
						"template":   " ✦ {{ .Path }} ",
						"properties": map[string]any{"style": "agnoster_short", "max_depth": 3},
					},
					{
						"type":       "git",
						"style":      "pill",
						"foreground": "p:foreground",
						"background": "p:card",
						"template":   " {{ .HEAD }} ",
						"properties": map[string]any{"fetch_status": false},
					},
					{
						"type":       "executiontime",
						"style":      "plain",
						"foreground": "p:muted",
						"template":   " {{ .FormattedMs }}",
						"properties": map[string]any{"threshold": 500},
					},
					{
						"type":                 "status",
						"style":                "plain",
						"foreground":           "p:success",
						"foreground_templates": []string{"{{ if gt .Code 0 }}p:error{{ end }}"},
						"template":             " ❯",
						"properties":           map[string]any{"always_enabled": true},
					},
				},
			},
		},
	}
	return fsutil.MarshalJSONPrettyNoEscape(doc)
}

func collectPromptEnginesState() []skinTargetStatus {
	mf := LoadSkinBackupManifest()
	diy := LoadSkinDIYConfig()
	specs := []struct {
		id   string
		name string
		note string
	}{
		{"powershell", "PowerShell 提示符", "无损标记块同步 PSReadLine 语法色与 24-bit 提示符（支持手术级还原）"},
		{"starship", "Starship 提示符", "保注释同步 ~/.config/starship.toml 顶层 palette 与 [palettes.ohlao_*]"},
		{"oh-my-posh", "Oh-My-Posh 主题", "纯声明式生成 .omp.json 调色板并无损保留用户自定义段落"},
	}
	out := make([]skinTargetStatus, 0, len(specs))
	for _, sp := range specs {
		cfgPath, pathErr := ResolvePromptTargetPath(sp.id)
		_, hasRec := mf.Records[sp.id]
		inst := pathErr == nil && (fsutil.Exists(cfgPath) || fsutil.Exists(filepath.Dir(cfgPath)))
		applied := hasRec || diy.PromptEngine == sp.id
		note := sp.note
		if pathErr != nil {
			note = "路径安全门禁阻断: " + pathErr.Error()
		}
		_, caps := targetCapabilitiesAndGroup(sp.id)
		out = append(out, skinTargetStatus{
			ID:           sp.id,
			Name:         sp.name,
			Layer:        "prompt",
			Group:        "cli",
			Capabilities: caps,
			Installed:    inst,
			Applied:      applied,
			HasBackup:    hasRec,
			CurrentTheme: diy.PromptEngine,
			ConfigPath:   cfgPath,
			SafeToInject: pathErr == nil,
			Note:         note,
		})
	}
	return out
}

// SyncSkinPromptEngine 导出安全无损的终端提示符配色同步入口。
func SyncSkinPromptEngine(basePack CraftSkinPack, diy SkinDIYProfile) (string, error) {
	SkinMu.Lock()
	defer SkinMu.Unlock()
	mf := LoadSkinBackupManifest()
	normDIY := NormalizeSkinDIYConfig(diy)
	if normDIY.PromptEngine == "" || normDIY.PromptEngine == "off" {
		for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
			if _, has := mf.Records[pe]; has {
				_, _ = restoreSkinSingleTarget(pe, &mf)
			}
		}
		_ = saveSkinBackupManifest(mf)
		return "", nil
	}
	for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
		if pe != normDIY.PromptEngine {
			if _, has := mf.Records[pe]; has {
				_, _ = restoreSkinSingleTarget(pe, &mf)
			}
		}
	}
	applied, _, err := applySkinToSingleTarget(basePack, normDIY, normDIY.PromptEngine, false, &mf)
	_ = saveSkinBackupManifest(mf)
	if err != nil {
		return "", err
	}
	if applied {
		return normDIY.PromptEngine, nil
	}
	return "", nil
}

// RestoreSkinPromptEngines 导出终端提示符配置一键无损还原入口。
func RestoreSkinPromptEngines() ([]string, error) {
	SkinMu.Lock()
	defer SkinMu.Unlock()
	mf := LoadSkinBackupManifest()
	var restored []string
	var firstErr error
	for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
		did, err := restoreSkinSingleTarget(pe, &mf)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if did {
			restored = append(restored, pe)
		}
	}
	_ = saveSkinBackupManifest(mf)
	return restored, firstErr
}
