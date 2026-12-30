package skins

import (
	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// configureTestHost 注入最小 Host，避免 SkinDataRootDir 等走 nil 函数字段。
func configureTestHost(t *testing.T, home string) {
	t.Helper()
	prev := host
	host = &appctx.Host{
		AppName:    func() string { return "tomodesk-test" },
		AppDataDir: func() string { return home },
		HomeDir:    func() string { return home },
	}
	t.Cleanup(func() { host = prev })
	t.Setenv("HOME", home)
}

func testPack(t *testing.T) CraftSkinPack {
	t.Helper()
	p, ok := FindCraftSkinPack(CraftSkinPacks[0].ID)
	if !ok {
		t.Fatalf("no builtin pack")
	}
	return p
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestZedApplyRestorePreservesThemeObject(t *testing.T) {
	home := t.TempDir()
	configureTestHost(t, home)
	settings := filepath.Join(home, "zed", "settings.json")
	themesDir := filepath.Join(home, "zed", "themes")
	t.Setenv("AG_SKIN_ZED_SETTINGS", settings)
	t.Setenv("AG_SKIN_ZED_THEMES_DIR", themesDir)
	writeFile(t, settings, "{\n  // keep me\n  \"theme\": { \"mode\": \"system\", \"light\": \"One Light\", \"dark\": \"One Dark\" },\n  \"buffer_font_size\": 14\n}\n")

	pack := testPack(t)
	mf := skinBackupManifest{Records: map[string]skinBackupRecord{}}
	diy := NormalizeSkinDIYConfig(SkinDIYConfig{PackID: pack.ID, FontFamily: "JetBrains Mono"})
	applied, skip, err := applyZedSkinTarget(pack, diy, AllSkinScopeSet(), &mf)
	if err != nil || !applied {
		t.Fatalf("apply zed: applied=%v skip=%q err=%v", applied, skip, err)
	}
	themeFile := filepath.Join(themesDir, "ohlao-"+pack.ID+".json")
	if _, err := os.Stat(themeFile); err != nil {
		t.Fatalf("zed theme file missing: %v", err)
	}
	raw, _ := os.ReadFile(settings)
	if !strings.Contains(string(raw), "ohlao-"+pack.ID) || !strings.Contains(string(raw), "JetBrains Mono") || !strings.Contains(string(raw), "keep me") {
		t.Fatalf("zed settings not patched as expected:\n%s", raw)
	}
	st := collectZedTargetStatus(mf)
	if !st.Applied || st.Support != "full" || len(st.Methods) == 0 {
		t.Fatalf("zed status wrong: %+v", st)
	}

	restored, err := restoreZedSkinTarget(AllSkinScopeSet(), &mf)
	if err != nil || !restored {
		t.Fatalf("restore zed: %v %v", restored, err)
	}
	raw, _ = os.ReadFile(settings)
	if strings.Contains(string(raw), "ohlao-") || !strings.Contains(string(raw), "One Dark") || !strings.Contains(string(raw), "keep me") {
		t.Fatalf("zed settings not restored:\n%s", raw)
	}
	if _, err := os.Stat(themeFile); !os.IsNotExist(err) {
		t.Fatalf("zed theme file should be removed, stat err=%v", err)
	}
}

func TestQwenApplyRestore(t *testing.T) {
	home := t.TempDir()
	configureTestHost(t, home)
	settings := filepath.Join(home, ".qwen", "settings.json")
	t.Setenv("AG_SKIN_QWEN_SETTINGS", settings)
	writeFile(t, settings, "{\n  \"model\": \"qwen-max\",\n  \"ui\": { \"theme\": \"default\" }\n}\n")

	pack := testPack(t)
	mf := skinBackupManifest{Records: map[string]skinBackupRecord{}}
	diy := NormalizeSkinDIYConfig(SkinDIYConfig{PackID: pack.ID})
	applied, skip, err := applyQwenSkinTarget(pack, diy, AllSkinScopeSet(), &mf)
	if err != nil || !applied {
		t.Fatalf("apply qwen: applied=%v skip=%q err=%v", applied, skip, err)
	}
	raw, _ := os.ReadFile(settings)
	if !strings.Contains(string(raw), "ohlao-"+pack.ID) || !strings.Contains(string(raw), "customThemes") || !strings.Contains(string(raw), "qwen-max") {
		t.Fatalf("qwen settings not patched:\n%s", raw)
	}
	if st := collectQwenTargetStatus(mf); !st.Applied {
		t.Fatalf("qwen status should be applied: %+v", st)
	}
	if _, err := restoreQwenSkinTarget(AllSkinScopeSet(), &mf); err != nil {
		t.Fatalf("restore qwen: %v", err)
	}
	raw, _ = os.ReadFile(settings)
	if strings.Contains(string(raw), "ohlao-") || !strings.Contains(string(raw), "\"default\"") {
		t.Fatalf("qwen settings not restored:\n%s", raw)
	}
}

func TestKimiApplyRestore(t *testing.T) {
	home := t.TempDir()
	configureTestHost(t, home)
	kimiHome := filepath.Join(home, ".kimi-code")
	t.Setenv("AG_SKIN_KIMI_CODE_HOME", kimiHome)
	writeFile(t, filepath.Join(kimiHome, "tui.toml"), "theme = \"dark\"\n\n[editor]\nvim = true\n")

	pack := testPack(t)
	mf := skinBackupManifest{Records: map[string]skinBackupRecord{}}
	diy := NormalizeSkinDIYConfig(SkinDIYConfig{PackID: pack.ID})
	applied, skip, err := applyKimiSkinTarget(pack, diy, AllSkinScopeSet(), &mf)
	if err != nil || !applied {
		t.Fatalf("apply kimi: applied=%v skip=%q err=%v", applied, skip, err)
	}
	themeFile := filepath.Join(kimiHome, "themes", "ohlao-"+pack.ID+".json")
	body, err := os.ReadFile(themeFile)
	if err != nil {
		t.Fatalf("kimi theme missing: %v", err)
	}
	if !strings.Contains(string(body), "\"name\": \"ohlao-"+pack.ID+"\"") {
		t.Fatalf("kimi theme name mismatch:\n%s", body)
	}
	raw, _ := os.ReadFile(filepath.Join(kimiHome, "tui.toml"))
	if !strings.Contains(string(raw), `theme = "ohlao-`+pack.ID+`"`) || !strings.Contains(string(raw), "vim = true") {
		t.Fatalf("kimi tui.toml not patched:\n%s", raw)
	}
	if st := collectKimiTargetStatus(mf); !st.Applied {
		t.Fatalf("kimi status should be applied: %+v", st)
	}
	if _, err := restoreKimiSkinTarget(AllSkinScopeSet(), &mf); err != nil {
		t.Fatalf("restore kimi: %v", err)
	}
	raw, _ = os.ReadFile(filepath.Join(kimiHome, "tui.toml"))
	if !strings.Contains(string(raw), `theme = "dark"`) || strings.Contains(string(raw), "ohlao-") {
		t.Fatalf("kimi tui.toml not restored:\n%s", raw)
	}
	if _, err := os.Stat(themeFile); !os.IsNotExist(err) {
		t.Fatalf("kimi theme file should be removed")
	}
}

// P0 诚实性：Cherry 生成文件存在只算待手动粘贴，绝不显示已装。
func TestCherryGeneratedIsNotApplied(t *testing.T) {
	home := t.TempDir()
	configureTestHost(t, home)
	css := filepath.Join(home, "cherry-studio-craft.css")
	t.Setenv("AG_SKIN_CHERRY_CSS", css)
	writeFile(t, css, "/* ohlao pack: liquid */\nbody { color: red; }\n")

	st := collectCherryTargetStatus(skinBackupManifest{Records: map[string]skinBackupRecord{}})
	if st.Applied {
		t.Fatalf("cherry generated CSS must not count as applied: %+v", st)
	}
	if !st.PendingManual {
		t.Fatalf("cherry should be pendingManual: %+v", st)
	}
	attachSkinTargetMeta(&st)
	if st.Support != "manual" {
		t.Fatalf("cherry support should be manual, got %q", st.Support)
	}
}

// P0 诚实性：Claude 只宣称 theme 能力，状态栏/音效/开屏在说明书标 nominal。
func TestClaudeHonestCapabilities(t *testing.T) {
	_, caps := targetCapabilitiesAndGroup("claude")
	if len(caps) != 1 || caps[0] != "theme" {
		t.Fatalf("claude caps should be [theme] only, got %v", caps)
	}
	meta := skinTargetMetas["claude"]
	nominal := 0
	for _, md := range meta.Methods {
		if md.Status == "nominal" {
			nominal++
		}
	}
	if nominal != 3 {
		t.Fatalf("claude should have 3 nominal methods, got %d", nominal)
	}
}

// 19 端 + 宿主每端都有方法说明书；说明卡端下发时给人话原因而非未知目标。
func TestTargetMethodMetadataCoverage(t *testing.T) {
	ids := []string{
		"nisoo", "cherry", "chatbox",
		"antigravity", "codex", "opencode", "zed", "roo-code",
		"claude", "gemini", "openclaw", "droid", "qwen", "codebuddy", "kimi", "aider", "dsh", "magpie", "pi",
		"cursor", "vscode", "windows-terminal", "powershell", "starship", "oh-my-posh",
	}
	for _, id := range ids {
		meta, ok := skinTargetMetas[id]
		if !ok || len(meta.Methods) == 0 || meta.Category == "" || meta.Support == "" {
			t.Fatalf("target %s missing method metadata: %+v", id, meta)
		}
		for _, md := range meta.Methods {
			if md.Method == "" || md.Intrusion == "" || md.Official == "" || md.Restore == "" || md.Status == "" {
				t.Fatalf("target %s method incomplete: %+v", id, md)
			}
		}
	}
	// Cursor/VS Code 壁纸必须标 nominal + 依赖扩展。
	for _, id := range []string{"cursor", "vscode"} {
		found := false
		for _, md := range skinTargetMetas[id].Methods {
			if md.Scope == "wallpaper" && md.Status == "nominal" && strings.Contains(md.Note, "扩展") {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s wallpaper must be nominal with extension note", id)
		}
	}
	// 说明卡端显式下发：跳过并说明，不报错、不写文件。
	pack := testPack(t)
	mf := skinBackupManifest{Records: map[string]skinBackupRecord{}}
	diy := NormalizeSkinDIYConfig(SkinDIYConfig{PackID: pack.ID})
	applied, skip, err := applySkinToSingleTargetWithScopes(pack, diy, "chatbox", false, AllSkinScopeSet(), &mf)
	if err != nil || applied || skip == "" {
		t.Fatalf("guide target apply should skip with reason: applied=%v skip=%q err=%v", applied, skip, err)
	}
}
