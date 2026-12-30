package skins

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/clientpaths"
	"github.com/margetrp-hub/tomodesk/internal/core/fsutil"
	"github.com/margetrp-hub/tomodesk/internal/features/platforms"
)

// ---------- Zed / Qwen Code / Kimi Code 官方主题接口 ----------
//
// 三端都是官方主题接口，与现有 OpenCode/Pi/Gemini 生成器同构：
//   - Zed：官方本地主题目录 themes/*.json（theme family）+ settings.json theme 字段
//     https://zed.dev/docs/themes
//   - Qwen Code：~/.qwen/settings.json ui.customThemes + ui.theme（与 Gemini 同格式）
//   - Kimi Code：~/.kimi-code/themes/*.json（文件名即主题名）+ tui.toml theme 字段
//     https://github.com/MoonshotAI/kimi-code/blob/main/docs/en/customization/themes.md

// ----- 生成器 -----

func buildZedThemeFamilyJSON(p CraftSkinPack) ([]byte, error) {
	themeName := "ohlao-" + p.ID
	appearance := "dark"
	if p.Mode == "light" {
		appearance = "light"
	}
	syn := func(color string) map[string]any { return map[string]any{"color": color} }
	doc := map[string]any{
		"$schema": "https://zed.dev/schema/themes/v0.2.0.json",
		"name":    "OHLAO Craft",
		"author":  "OHLAO",
		"themes": []map[string]any{
			{
				"name":       themeName,
				"appearance": appearance,
				"style": map[string]any{
					"background":                    p.Background,
					"background.appearance":         "opaque",
					"surface.background":            p.Surface,
					"elevated_surface.background":   p.Card,
					"panel.background":              p.Surface,
					"editor.background":             p.Background,
					"editor.foreground":             p.Foreground,
					"editor.line_number":            p.Muted,
					"editor.active_line_number":     p.Accent,
					"editor.active_line.background": p.Surface,
					"editor.selection.background":   p.SelectionBg,
					"text":                          p.Foreground,
					"text.muted":                    p.Muted,
					"text.accent":                   p.Accent,
					"border":                        p.Border,
					"border.focused":                p.Accent,
					"accent":                        p.Accent,
					"link_text.hover":               p.Secondary,
					"success":                       p.Success,
					"warning":                       p.Warning,
					"error":                         p.Error,
					"created":                       p.Success,
					"modified":                      p.Warning,
					"deleted":                       p.Error,
					"terminal.background":           p.Background,
					"terminal.foreground":           p.Foreground,
					"terminal.ansi.black":           p.ANSI.Black,
					"terminal.ansi.red":             p.ANSI.Red,
					"terminal.ansi.green":           p.ANSI.Green,
					"terminal.ansi.yellow":          p.ANSI.Yellow,
					"terminal.ansi.blue":            p.ANSI.Blue,
					"terminal.ansi.magenta":         p.ANSI.Magenta,
					"terminal.ansi.cyan":            p.ANSI.Cyan,
					"terminal.ansi.white":           p.ANSI.White,
					"terminal.ansi.bright_black":    p.ANSI.BrightBlack,
					"terminal.ansi.bright_red":      p.ANSI.BrightRed,
					"terminal.ansi.bright_green":    p.ANSI.BrightGreen,
					"terminal.ansi.bright_yellow":   p.ANSI.BrightYellow,
					"terminal.ansi.bright_blue":     p.ANSI.BrightBlue,
					"terminal.ansi.bright_magenta":  p.ANSI.BrightMagenta,
					"terminal.ansi.bright_cyan":     p.ANSI.BrightCyan,
					"terminal.ansi.bright_white":    p.ANSI.BrightWhite,
					"accents":                       []string{p.Accent, p.Secondary, p.Syntax.Type, p.Success, p.Warning, p.Error},
					"syntax": map[string]any{
						"comment":     syn(p.Syntax.Comment),
						"comment.doc": syn(p.Syntax.Comment),
						"keyword":     syn(p.Syntax.Keyword),
						"string":      syn(p.Syntax.String),
						"number":      syn(p.Syntax.Number),
						"function":    syn(p.Syntax.Function),
						"type":        syn(p.Syntax.Type),
						"variable":    syn(p.Syntax.Variable),
						"constant":    syn(p.Syntax.Constant),
						"operator":    syn(p.Syntax.Operator),
						"punctuation": syn(p.Syntax.Punctuation),
						"tag":         syn(p.Syntax.Tag),
						"property":    syn(p.Syntax.Property),
					},
				},
			},
		},
	}
	return fsutil.MarshalJSONPrettyNoEscape(doc)
}

var kimiHexRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// kimiColor Kimi 官方只接受 6 位 hex，非法值会被静默跳过；生成时先过滤，
// 避免写出看似完整实则半失效的主题。
func kimiColor(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if len(v) == 9 && v[0] == '#' { // #RRGGBBAA -> #RRGGBB
		v = v[:7]
	}
	return v, kimiHexRe.MatchString(v)
}

func buildKimiThemeJSON(p CraftSkinPack) ([]byte, error) {
	themeName := "ohlao-" + p.ID
	base := "dark"
	if p.Mode == "light" {
		base = "light"
	}
	raw := map[string]string{
		"primary":           p.Accent,
		"accent":            p.Secondary,
		"text":              p.Foreground,
		"textStrong":        p.Foreground,
		"textDim":           p.Muted,
		"textMuted":         p.Muted,
		"border":            p.Border,
		"borderFocus":       p.Accent,
		"success":           p.Success,
		"warning":           p.Warning,
		"error":             p.Error,
		"diffAdded":         p.Syntax.DiffAdded,
		"diffRemoved":       p.Syntax.DiffRemoved,
		"diffAddedStrong":   p.Syntax.DiffAdded,
		"diffRemovedStrong": p.Syntax.DiffRemoved,
		"diffGutter":        p.Muted,
		"diffMeta":          p.Muted,
		"roleUser":          p.Accent,
		"shellMode":         p.Syntax.Type,
	}
	colors := map[string]any{}
	for k, v := range raw {
		if c, ok := kimiColor(v); ok {
			colors[k] = c
		}
	}
	doc := map[string]any{
		"name":        themeName,
		"displayName": "OHLAO Craft · " + p.Name,
		"base":        base,
		"colors":      colors,
	}
	return fsutil.MarshalJSONPrettyNoEscape(doc)
}

// Qwen 与 Gemini 同为 ui.customThemes 格式，直接复用 Gemini 对象生成器。

// ----- 路径（env 覆盖供测试隔离） -----

func zedSettingsPath() string {
	if v := skinEnvOverride("AG_SKIN_ZED_SETTINGS"); v != "" {
		return v
	}
	return clientpaths.ZedSettingsPath()
}

func zedThemesDir() string {
	if v := skinEnvOverride("AG_SKIN_ZED_THEMES_DIR"); v != "" {
		return v
	}
	return filepath.Join(clientpaths.ZedConfigDir(), "themes")
}

func qwenSettingsPath() string {
	if v := skinEnvOverride("AG_SKIN_QWEN_SETTINGS"); v != "" {
		return v
	}
	return clientpaths.QwenSettingsPath()
}

func kimiCodeHomeDir() string {
	if v := skinEnvOverride("AG_SKIN_KIMI_CODE_HOME"); v != "" {
		return v
	}
	return clientpaths.KimiCodeHomeDir()
}

// ----- 状态采集 -----

// zedCurrentThemeName settings.json theme 可能是字符串，也可能是
// {mode, light, dark} 对象；两种都读。
func zedCurrentThemeName(raw string) string {
	if v, ok := SkinJSONCGetStringField(raw, "theme"); ok {
		return v
	}
	if objRaw, ok := skinJSONCGetRawField(raw, "theme"); ok {
		dark, _ := SkinJSONCGetStringField(objRaw, "dark")
		light, _ := SkinJSONCGetStringField(objRaw, "light")
		mode, _ := SkinJSONCGetStringField(objRaw, "mode")
		if strings.HasPrefix(dark, "ohlao-") {
			return dark
		}
		if strings.HasPrefix(light, "ohlao-") {
			return light
		}
		if mode == "light" {
			return light
		}
		return dark
	}
	return ""
}

func collectZedTargetStatus(mf skinBackupManifest) skinTargetStatus {
	p := zedSettingsPath()
	inst := platforms.DetectPlatformInstalled("zed") || fsutil.Exists(filepath.Dir(p)) || fsutil.Exists(p)
	cur := zedCurrentThemeName(fsutil.ReadFileString(p))
	_, hasRec := mf.Records["zed"]
	grp, caps := targetCapabilitiesAndGroup("zed")
	st := skinTargetStatus{
		ID:           "zed",
		Name:         "Zed",
		Layer:        "native",
		Group:        grp,
		Capabilities: caps,
		Installed:    inst,
		Applied:      strings.HasPrefix(cur, "ohlao-"),
		HasBackup:    hasRec,
		CurrentTheme: cur,
		ConfigPath:   p,
		SafeToInject: true,
		Note:         "官方本地主题目录 themes/ohlao-<pack>.json + settings.json theme 字段",
	}
	attachSkinTargetMeta(&st)
	return st
}

func collectQwenTargetStatus(mf skinBackupManifest) skinTargetStatus {
	p := qwenSettingsPath()
	inst := platforms.DetectPlatformInstalled("qwen") || fsutil.Exists(filepath.Dir(p)) || fsutil.Exists(p)
	raw := fsutil.ReadFileString(p)
	cur := ""
	if uiRaw, ok := skinJSONCGetRawField(raw, "ui"); ok {
		cur, _ = SkinJSONCGetStringField(uiRaw, "theme")
	}
	if cur == "" {
		cur, _ = SkinJSONCGetStringField(raw, "theme")
	}
	_, hasRec := mf.Records["qwen"]
	grp, caps := targetCapabilitiesAndGroup("qwen")
	st := skinTargetStatus{
		ID:           "qwen",
		Name:         "Qwen Code",
		Layer:        "native",
		Group:        grp,
		Capabilities: caps,
		Installed:    inst,
		Applied:      strings.HasPrefix(cur, "ohlao-"),
		HasBackup:    hasRec,
		CurrentTheme: cur,
		ConfigPath:   p,
		SafeToInject: true,
		Note:         "无损更新 ~/.qwen/settings.json ui.theme 与 ui.customThemes（官方格式）",
	}
	attachSkinTargetMeta(&st)
	return st
}

var kimiTuiThemeRe = regexp.MustCompile(`(?m)^[ \t]*theme[ \t]*=[ \t]*"([^"]*)"`)

func kimiCurrentThemeName(home string) string {
	raw := fsutil.ReadFileString(filepath.Join(home, "tui.toml"))
	if mt := kimiTuiThemeRe.FindStringSubmatch(raw); len(mt) == 2 {
		return mt[1]
	}
	return ""
}

func collectKimiTargetStatus(mf skinBackupManifest) skinTargetStatus {
	home := kimiCodeHomeDir()
	p := filepath.Join(home, "tui.toml")
	inst := platforms.DetectPlatformInstalled("kimi") || fsutil.Exists(home) || fsutil.Exists(clientpaths.KimiHomeDir())
	cur := kimiCurrentThemeName(home)
	_, hasRec := mf.Records["kimi"]
	grp, caps := targetCapabilitiesAndGroup("kimi")
	st := skinTargetStatus{
		ID:           "kimi",
		Name:         "Kimi Code",
		Layer:        "native",
		Group:        grp,
		Capabilities: caps,
		Installed:    inst,
		Applied:      strings.HasPrefix(cur, "ohlao-"),
		HasBackup:    hasRec,
		CurrentTheme: cur,
		ConfigPath:   p,
		SafeToInject: true,
		Note:         "官方 ~/.kimi-code/themes/ohlao-<pack>.json + tui.toml theme 字段",
	}
	attachSkinTargetMeta(&st)
	return st
}

// ----- 下发 -----

func applyZedSkinTarget(pack CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet, mf *skinBackupManifest) (bool, string, error) {
	themeName := "ohlao-" + pack.ID
	cfgPath := zedSettingsPath()
	raw := fsutil.ReadFileString(cfgPath)
	prevSHA := skinSHA256File(cfgPath)

	rec, berr := ensureSkinConfigBackup(mf, "zed", cfgPath)
	if berr != nil {
		return false, "", berr
	}
	wasClean := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)
	// theme 可能是对象，原样快照整段，还原时整段写回。
	recordOrigJSONCFieldOnce(&rec, "zed.", raw, "theme")
	recordOrigJSONCFieldOnce(&rec, "zed.", raw, "buffer_font_family")
	recordOrigJSONCFieldOnce(&rec, "zed.", raw, "ui_font_family")

	next := raw
	var err error
	if scopes.Theme {
		themeJSON, terr := buildZedThemeFamilyJSON(pack)
		if terr != nil {
			return false, "", terr
		}
		themePath := filepath.Join(zedThemesDir(), themeName+".json")
		if err := fsutil.AtomicWriteFile(themePath, themeJSON, 0o644); err != nil {
			return false, "", err
		}
		rec.CreatedFiles = AppendUniqueString(rec.CreatedFiles, themePath)
		// 保留用户原有 light/dark 双主题结构：只替换对应 mode 的一侧。
		if objRaw, ok := skinJSONCGetRawField(next, "theme"); ok && strings.HasPrefix(strings.TrimSpace(objRaw), "{") {
			side := "dark"
			if pack.Mode == "light" {
				side = "light"
			}
			nextObj, oerr := SkinJSONCSetField(objRaw, side, themeName, "    ")
			if oerr != nil {
				return false, "", oerr
			}
			if next, err = skinJSONCSetRawField(next, "theme", nextObj, "  "); err != nil {
				return false, "", err
			}
		} else if next, err = SkinJSONCSetField(next, "theme", themeName, "  "); err != nil {
			return false, "", err
		}
	}
	if scopes.Editor && diy.FontFamily != "" {
		if next, err = SkinJSONCSetField(next, "buffer_font_family", diy.FontFamily, "  "); err != nil {
			return false, "", err
		}
		if next, err = SkinJSONCSetField(next, "ui_font_family", diy.FontFamily, "  "); err != nil {
			return false, "", err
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
	_, caps := targetCapabilitiesAndGroup("zed")
	markTargetScopesApplied(&rec, scopes, caps)
	mf.Records["zed"] = rec
	return true, "", nil
}

func applyQwenSkinTarget(pack CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet, mf *skinBackupManifest) (bool, string, error) {
	themeName := "ohlao-" + pack.ID
	cfgPath := qwenSettingsPath()
	raw := fsutil.ReadFileString(cfgPath)

	rec, berr := ensureSkinConfigBackup(mf, "qwen", cfgPath)
	if berr != nil {
		return false, "", berr
	}
	recordOrigJSONCFieldOnce(&rec, "qwen.", raw, "ui")

	next := raw
	uiRaw, hasUI := skinJSONCGetRawField(next, "ui")
	if !hasUI || strings.TrimSpace(uiRaw) == "" {
		uiRaw = "{}"
	}
	ctRaw, hasCT := skinJSONCGetRawField(uiRaw, "customThemes")
	if !hasCT || strings.TrimSpace(ctRaw) == "" {
		ctRaw = "{}"
	}
	ctObjJSON, err := skinMarshalInlineValue(buildGeminiCustomThemeObject(pack), "      ")
	if err != nil {
		return false, "", err
	}
	nextCT, cerr := skinJSONCSetRawField(ctRaw, themeName, ctObjJSON, "      ")
	if cerr != nil {
		return false, "", cerr
	}
	nextUI, uerr := skinJSONCSetRawField(uiRaw, "customThemes", nextCT, "    ")
	if uerr != nil {
		return false, "", uerr
	}
	if nextUI, uerr = SkinJSONCSetField(nextUI, "theme", themeName, "    "); uerr != nil {
		return false, "", uerr
	}
	if next, err = skinJSONCSetRawField(next, "ui", nextUI, "  "); err != nil {
		return false, "", err
	}
	outBytes := []byte(next)
	if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
		return false, "", err
	}
	rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
	markTargetScopesApplied(&rec, scopes, []string{"theme"})
	mf.Records["qwen"] = rec
	return true, "", nil
}

// patchKimiTuiTheme 顶层 theme = "..." 一行替换/追加，不动其它段。
func patchKimiTuiTheme(raw, themeName string) string {
	line := `theme = "` + themeName + `"`
	if kimiTuiThemeRe.MatchString(raw) {
		return kimiTuiThemeRe.ReplaceAllString(raw, line)
	}
	if strings.TrimSpace(raw) == "" {
		return line + "\n"
	}
	// 顶层键必须在任何 [section] 之前，插到文件头。
	return line + "\n" + raw
}

func revertKimiTuiTheme(raw, origTheme string, origHadTheme bool) string {
	if origHadTheme {
		return patchKimiTuiTheme(raw, origTheme)
	}
	// 原本没有 theme 行：删掉我们写的那行（仅 ohlao- 前缀才删，不碰用户手写）。
	lines := strings.Split(raw, "\n")
	out := lines[:0]
	for _, ln := range lines {
		if mt := kimiTuiThemeRe.FindStringSubmatch(ln); len(mt) == 2 && strings.HasPrefix(mt[1], "ohlao-") {
			continue
		}
		out = append(out, ln)
	}
	return strings.Join(out, "\n")
}

func applyKimiSkinTarget(pack CraftSkinPack, diy SkinDIYConfig, scopes skinScopeSet, mf *skinBackupManifest) (bool, string, error) {
	themeName := "ohlao-" + pack.ID
	home := kimiCodeHomeDir()
	cfgPath := filepath.Join(home, "tui.toml")
	raw := fsutil.ReadFileString(cfgPath)
	origTheme := kimiCurrentThemeName(home)

	rec, berr := ensureSkinConfigBackup(mf, "kimi", cfgPath)
	if berr != nil {
		return false, "", berr
	}
	if rec.LastWrittenSHA256 == "" {
		rec.OrigTheme, rec.OrigHadTheme = origTheme, origTheme != ""
	}

	themeJSON, terr := buildKimiThemeJSON(pack)
	if terr != nil {
		return false, "", terr
	}
	themePath := filepath.Join(home, "themes", themeName+".json")
	if err := fsutil.AtomicWriteFile(themePath, themeJSON, 0o644); err != nil {
		return false, "", err
	}
	rec.CreatedFiles = AppendUniqueString(rec.CreatedFiles, themePath)

	outBytes := []byte(patchKimiTuiTheme(raw, themeName))
	if err := fsutil.AtomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
		return false, "", err
	}
	rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
	markTargetScopesApplied(&rec, scopes, []string{"theme"})
	mf.Records["kimi"] = rec
	return true, "", nil
}

// ----- 按模块还原（全量还原走 engine 通用备份路径 + 下面的字段级兜底） -----

func restoreZedSkinTarget(scopes skinScopeSet, mf *skinBackupManifest) (bool, error) {
	rec, hasRec := mf.Records["zed"]
	cfgPath := rec.ConfigPath
	if cfgPath == "" {
		cfgPath = zedSettingsPath()
	}
	stillHas := markTargetScopesRemoved(&rec, scopes)
	changed := false
	if scopes.Theme {
		cleanOhlaoThemeArtifacts(zedThemesDir(), "ohlao-", ".json")
		changed = true
	}
	if fsutil.Exists(cfgPath) {
		raw := fsutil.ReadFileString(cfgPath)
		next := raw
		var err error
		if scopes.Theme {
			next, err = restoreOrDeleteRecordedJSONCField(next, rec, "zed.", "theme", "  ")
		}
		if err == nil && scopes.Editor {
			next, err = restoreOrDeleteRecordedJSONCField(next, rec, "zed.", "buffer_font_family", "  ")
			if err == nil {
				next, err = restoreOrDeleteRecordedJSONCField(next, rec, "zed.", "ui_font_family", "  ")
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
	if !stillHas {
		if rec.BackupFile != "" {
			_ = removeFileQuiet(rec.BackupFile)
		}
		delete(mf.Records, "zed")
	} else if hasRec {
		mf.Records["zed"] = rec
	}
	return changed, nil
}

func restoreQwenSkinTarget(scopes skinScopeSet, mf *skinBackupManifest) (bool, error) {
	rec, hasRec := mf.Records["qwen"]
	cfgPath := rec.ConfigPath
	if cfgPath == "" {
		cfgPath = qwenSettingsPath()
	}
	stillHas := markTargetScopesRemoved(&rec, scopes)
	changed := false
	if fsutil.Exists(cfgPath) {
		raw := fsutil.ReadFileString(cfgPath)
		next := raw
		var err error
		if scopes.Theme {
			// ui 整段有原值快照就整段写回；没有则只摘 ohlao 主题与引用。
			if rec.OrigPresentFields != nil && rec.OrigPresentFields["qwen.ui"] {
				next, err = restoreOrDeleteRecordedJSONCField(next, rec, "qwen.", "ui", "  ")
			} else if uiRaw, ok := skinJSONCGetRawField(next, "ui"); ok {
				nextUI := uiRaw
				if uiTheme, _ := SkinJSONCGetStringField(nextUI, "theme"); strings.HasPrefix(uiTheme, "ohlao-") {
					nextUI, err = skinJSONCDeleteField(nextUI, "theme")
				}
				if err == nil {
					if ctRaw, hasCT := skinJSONCGetRawField(nextUI, "customThemes"); hasCT {
						nextCT := ctRaw
						// 删掉所有 ohlao- 自定义主题条目
						for {
							removed := false
							for _, name := range jsoncObjectKeys(nextCT) {
								if strings.HasPrefix(name, "ohlao-") {
									if d, derr := skinJSONCDeleteField(nextCT, name); derr == nil {
										nextCT = d
										removed = true
									}
								}
							}
							if !removed {
								break
							}
						}
						nextUI, err = skinJSONCSetRawField(nextUI, "customThemes", nextCT, "    ")
					}
				}
				if err == nil {
					next, err = skinJSONCSetRawField(next, "ui", nextUI, "  ")
				}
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
	if !stillHas {
		if rec.BackupFile != "" {
			_ = removeFileQuiet(rec.BackupFile)
		}
		delete(mf.Records, "qwen")
	} else if hasRec {
		mf.Records["qwen"] = rec
	}
	return changed, nil
}

func restoreKimiSkinTarget(scopes skinScopeSet, mf *skinBackupManifest) (bool, error) {
	rec, hasRec := mf.Records["kimi"]
	home := kimiCodeHomeDir()
	cfgPath := rec.ConfigPath
	if cfgPath == "" {
		cfgPath = filepath.Join(home, "tui.toml")
	}
	stillHas := markTargetScopesRemoved(&rec, scopes)
	changed := false
	if scopes.Theme {
		cleanOhlaoThemeArtifacts(filepath.Join(home, "themes"), "ohlao-", ".json")
		changed = true
		if fsutil.Exists(cfgPath) {
			raw := fsutil.ReadFileString(cfgPath)
			next := revertKimiTuiTheme(raw, rec.OrigTheme, rec.OrigHadTheme)
			if next != raw {
				if err := fsutil.AtomicWriteFile(cfgPath, []byte(next), 0o600); err != nil {
					return false, err
				}
				changed = true
			}
		}
	}
	if !stillHas {
		if rec.BackupFile != "" {
			_ = removeFileQuiet(rec.BackupFile)
		}
		delete(mf.Records, "kimi")
	} else if hasRec {
		mf.Records["kimi"] = rec
	}
	return changed, nil
}

func jsoncObjectKeys(doc string) []string {
	_, _, props, err := skinJSONCParseObject(strings.TrimSpace(doc))
	if err != nil {
		return nil
	}
	keys := make([]string, 0, len(props))
	for _, p := range props {
		keys = append(keys, p.Key)
	}
	return keys
}

func removeFileQuiet(path string) error {
	if path == "" {
		return nil
	}
	return os.Remove(path)
}
