package runtime

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

func setupSkinTestEnv(t *testing.T) string {
	t.Helper()
	tmp := resetTestState(t)
	t.Setenv("CODEX_HOME", filepath.Join(tmp, ".codex"))
	t.Setenv("DSH_HOME", filepath.Join(tmp, ".dsh"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(tmp, ".pi", "agent"))
	t.Setenv("AG_SKIN_DSH_RESOURCES", filepath.Join(tmp, "Programs", "DSH NEXT", "resources"))
	t.Setenv("AG_SKIN_OPENCODE_RESOURCES", filepath.Join(tmp, "Programs", "@opencode-aidesktop", "resources"))
	t.Setenv("AG_SKIN_CODEX_RESOURCES", filepath.Join(tmp, "Programs", "Codex", "resources"))
	t.Setenv("AG_SKIN_WT_SETTINGS", filepath.Join(tmp, "AppData", "Local", "Packages", "Microsoft.WindowsTerminal_8wekyb3d8bbwe", "LocalState", "settings.json"))
	t.Setenv("AG_INSTALL_DIR", filepath.Join(tmp, "Programs", "Antigravity"))
	t.Setenv("STARSHIP_CONFIG", "")
	t.Setenv("AG_SKIN_POWERSHELL_PROFILE", "")
	t.Setenv("AG_SKIN_STARSHIP_CONFIG", "")
	t.Setenv("AG_SKIN_OMP_CONFIG", "")
	t.Setenv("AG_SKIN_WALLPAPER_DIR", filepath.Join(tmp, "AppData", "Local", "OHLAO", "wallpapers"))
	t.Setenv("AG_SKIN_CURSOR_SETTINGS", filepath.Join(tmp, "AppData", "Roaming", "Cursor", "User", "settings.json"))
	t.Setenv("AG_SKIN_VSCODE_SETTINGS", filepath.Join(tmp, "AppData", "Roaming", "Code", "User", "settings.json"))
	t.Setenv("AG_SKIN_CHERRY_CSS", filepath.Join(tmp, "AppData", "Local", "OHLAO", "wallpapers", "cherry-studio-craft.css"))
	t.Setenv("AG_SKIN_NISOO_CONFIG", filepath.Join(tmp, "AppData", "Roaming", "Nisoo", "ohlao-appearance.json"))
	t.Setenv("AG_SKIN_AG_PLUGIN_DIR", filepath.Join(tmp, ".gemini", "config", "plugins", "ohlao-craft-themes"))
	return tmp
}

func buildTestASAR(t *testing.T, path string, files map[string][]byte) []byte {
	t.Helper()
	root := map[string]any{"files": map[string]any{}}
	var payload bytes.Buffer

	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	for _, rel := range keys {
		data := files[rel]
		parts := strings.Split(strings.Trim(rel, "/"), "/")
		cur := root["files"].(map[string]any)
		for i := 0; i < len(parts)-1; i++ {
			dirNode, ok := cur[parts[i]].(map[string]any)
			if !ok {
				dirNode = map[string]any{"files": map[string]any{}}
				cur[parts[i]] = dirNode
			}
			cur = dirNode["files"].(map[string]any)
		}
		leaf := parts[len(parts)-1]
		off := payload.Len()
		payload.Write(data)
		cur[leaf] = map[string]any{
			"offset":    jsonNumberStr(off),
			"size":      len(data),
			"integrity": skinComputeASARIntegrity(data),
		}
	}

	hdrJSON, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	jLen := uint32(len(hdrJSON))
	aligned := (jLen + 3) & ^uint32(3)

	var out bytes.Buffer
	var pre [16]byte
	binary.LittleEndian.PutUint32(pre[0:4], 4)
	binary.LittleEndian.PutUint32(pre[4:8], aligned+8)
	binary.LittleEndian.PutUint32(pre[8:12], aligned+4)
	binary.LittleEndian.PutUint32(pre[12:16], jLen)
	out.Write(pre[:])
	out.Write(hdrJSON)
	if pad := int(aligned - jLen); pad > 0 {
		out.Write(make([]byte, pad))
	}
	out.Write(payload.Bytes())

	raw := out.Bytes()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return raw
}

func jsonNumberStr(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestCraftAndOpenSourceSkinPacks13Integrity(t *testing.T) {
	wantIDs := []string{
		"muse", "carbon-element",
		"liquid", "bento", "tonal", "frost-gold", "obsidian",
		"catppuccin-mocha", "catppuccin-latte", "tokyo-night", "dracula",
		"gruvbox-dark", "nord", "rose-pine", "kanagawa",
	}
	if len(craftSkinPacks) != len(wantIDs) {
		t.Fatalf("expected %d skin packs, got %d", len(wantIDs), len(craftSkinPacks))
	}
	craftCount, osCount := 0, 0
	for i, want := range wantIDs {
		p := craftSkinPacks[i]
		if p.ID != want {
			t.Fatalf("pack[%d]: got id=%q want %q", i, p.ID, want)
		}
		switch p.Category {
		case "craft":
			craftCount++
		case "opensource":
			osCount++
		default:
			t.Fatalf("pack %s invalid category %q", p.ID, p.Category)
		}
		if p.Background == "" || p.Surface == "" || p.Card == "" || p.Foreground == "" || p.Accent == "" || p.Border == "" {
			t.Fatalf("pack %s missing core 24-bit surface/text/accent/border color", p.ID)
		}
		if len(p.ANSI.Palette) != 16 {
			t.Fatalf("pack %s expected 16 ANSI colors, got %d", p.ID, len(p.ANSI.Palette))
		}
		for idx, c := range p.ANSI.Palette {
			if !strings.HasPrefix(c, "#") || len(c) != 7 {
				t.Fatalf("pack %s ansi[%d] invalid hex: %q", p.ID, idx, c)
			}
		}
		if p.Syntax.Comment == "" || p.Syntax.Keyword == "" || p.Syntax.String == "" || p.Syntax.Function == "" || p.Syntax.DiffAdded == "" || p.Syntax.DiffRemoved == "" {
			t.Fatalf("pack %s missing syntax/diff highlighting colors", p.ID)
		}
	}
	if craftCount != 7 || osCount != 8 {
		t.Fatalf("expected 7 craft + 8 opensource packs, got craft=%d opensource=%d", craftCount, osCount)
	}
}

func TestNativeMultiClientSkinApplySwitchAndLosslessRestore(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	agCfgPath := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user", "config.json")
	ocCfgPath := filepath.Join(tmp, ".config", "opencode", "opencode.json")
	piCfgPath := filepath.Join(tmp, ".pi", "agent", "settings.json")
	gemCfgPath := filepath.Join(tmp, ".gemini", "settings.json")
	claudeCfgPath := filepath.Join(tmp, ".claude", "settings.json")
	codexTomlPath := filepath.Join(tmp, ".codex", "config.toml")
	codexGlobalStatePath := filepath.Join(tmp, ".codex", ".codex-global-state.json")
	codexLockPath := filepath.Join(tmp, ".codex", ".codex-global-state.json.lock")

	origFiles := map[string]string{
		agCfgPath: `{
  "enabled": true,
  "preset": "craft-material-light",
  "darkPreset": "craft-geist-dark",
  "splashVideoDir": "g:/custom/videos",
  "modules": {
    "i18n": true,
    "mascotPet": true
  }
}
`,
		ocCfgPath: `// user top comment in opencode.json
{
  "$schema": "https://opencode.ai/config.json",
  /* preserve my MCP servers */
  "mcp": {
    "fast": { "enabled": true }
  },
  "theme": "tokyonight", // inline theme comment
  "customUnknownField": "keep-me-100%"
}
`,
		piCfgPath: `// pi coding agent user config
{
  "customPiFlag": 123,
  "theme": "dracula"
}
`,
		gemCfgPath: `{
  // gemini cli user comment
  "security": {
    "auth": { "selectedType": "gemini-api-key" }
  },
  "mcpServers": {
    "demo": { "command": "node" }
  },
  "theme": "Default"
}
`,
		claudeCfgPath: `{
  "permissions": { "allow": ["Read", "Edit"] },
  "env": {
    "ANTHROPIC_BASE_URL": "https://api.ohlaoai.com",
    "CUSTOM_ENV": "alive"
  },
  "theme": "dark",
  "unknownUserPref": true
}
`,
		codexTomlPath: `# Codex top-level comment
model = "gpt-5.4"
model_provider = "ohlao"

[mcp_servers.fast]
command = "node"

[tui]
# keep tui comment
notifications = true
theme = "nord" # inline toml comment

[model_providers.ohlao]
name = "OHLAO"
base_url = "https://api.ohlaoai.com/v1"
`,
	}

	for p, content := range origFiles {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	origGS := `{"active-host":"local","keep":true}`
	_ = os.WriteFile(codexGlobalStatePath, []byte(origGS), 0o600)
	_ = os.WriteFile(codexLockPath, []byte("locked"), 0o600)

	// 1. 首次应用浅色主题 liquid
	applyBody := `{"packId":"liquid","targets":["antigravity","opencode","pi","gemini","claude","codex"],"includeElectron":false}`
	req1 := httptest.NewRequest(http.MethodPost, "/api/skins/apply", strings.NewReader(applyBody))
	w1 := httptest.NewRecorder()
	apiSkinsApply(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("apiSkinsApply(liquid) status=%d body=%s", w1.Code, w1.Body.String())
	}

	// 2. 切换开源经典深色主题 catppuccin-mocha（验证开源色板同步至全端且不覆盖原备份）
	req2 := httptest.NewRequest(http.MethodPost, "/api/skins/apply",
		strings.NewReader(`{"packId":"catppuccin-mocha","targets":["antigravity","opencode","pi","gemini","claude","codex"]}`))
	w2 := httptest.NewRecorder()
	apiSkinsApply(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("apiSkinsApply(catppuccin-mocha) failed: %s", w2.Body.String())
	}

	if !strings.Contains(readFileString(ocCfgPath), `"theme": "ohlao-catppuccin-mocha"`) ||
		!strings.Contains(readFileString(ocCfgPath), "// user top comment in opencode.json") {
		t.Fatalf("opencode.json missing catppuccin-mocha or lost comment:\n%s", readFileString(ocCfgPath))
	}
	if !strings.Contains(readFileString(claudeCfgPath), `"theme": "dark"`) ||
		!strings.Contains(readFileString(claudeCfgPath), `"catppuccin-mocha"`) {
		t.Fatalf("claude settings.json unexpected:\n%s", readFileString(claudeCfgPath))
	}
	if !strings.Contains(readFileString(agCfgPath), `"darkThemeVars"`) ||
		!strings.Contains(readFileString(agCfgPath), `"#1E1E2E"`) {
		t.Fatalf("antigravity user/config.json missing 24-bit darkThemeVars for opensource pack:\n%s", readFileString(agCfgPath))
	}
	if readFileString(codexGlobalStatePath) != origGS {
		t.Fatalf("locked .codex-global-state.json should not be modified")
	}

	// 3. 执行 Restore：验证全部 6 端配置文件 100% 字节级无损还原
	wRestore := httptest.NewRecorder()
	apiSkinsRestore(wRestore, httptest.NewRequest(http.MethodPost, "/api/skins/restore", strings.NewReader(`{}`)))
	if wRestore.Code != http.StatusOK {
		t.Fatalf("apiSkinsRestore failed: %s", wRestore.Body.String())
	}

	for p, want := range origFiles {
		got := readFileString(p)
		if got != want {
			t.Fatalf("file %s was not 100%% byte-for-byte restored!\n--- GOT ---\n%s\n--- WANT ---\n%s", p, got, want)
		}
	}
	for _, shouldRemove := range []string{
		filepath.Join(tmp, ".config", "opencode", "themes", "ohlao-liquid.json"),
		filepath.Join(tmp, ".config", "opencode", "themes", "ohlao-catppuccin-mocha.json"),
		filepath.Join(tmp, ".pi", "agent", "themes", "ohlao-catppuccin-mocha.json"),
		filepath.Join(tmp, ".codex", "themes", "ohlao-catppuccin-mocha.tmTheme"),
	} {
		if exists(shouldRemove) {
			t.Fatalf("expected generated theme artifact %s cleaned up on restore", shouldRemove)
		}
	}
}

func TestWindowsTerminalLosslessSchemeSyncAndRestore(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	wtPath := filepath.Join(tmp, "AppData", "Local", "Packages", "Microsoft.WindowsTerminal_8wekyb3d8bbwe", "LocalState", "settings.json")
	_ = os.MkdirAll(filepath.Dir(wtPath), 0o755)

	origWT := `// Windows Terminal User Config with JSONC comments & trailing comma
{
  "$schema": "https://aka.ms/terminal-profiles-schema",
  "defaultProfile": "{61c54bbd-c2c6-5271-96e7-009a87ff44bf}",
  // Keep profiles.list 100% untouched
  "profiles": {
    "defaults": {
      "elevate": false
    },
    "list": [
      {
        "guid": "{61c54bbd-c2c6-5271-96e7-009a87ff44bf}",
        "name": "PowerShell"
      }
    ]
  },
  "schemes": [
    {
      "name": "Campbell",
      "background": "#0C0C0C",
      "foreground": "#CCCCCC",
    },
  ]
}
`
	if err := os.WriteFile(wtPath, []byte(origWT), 0o600); err != nil {
		t.Fatal(err)
	}

	// 应用 DIY 字体 + 透明度 + Tokyo Night 16 色方案到 windows-terminal
	diyPayload := `{
		"packId": "tokyo-night",
		"targets": ["windows-terminal"],
		"diy": {
			"fontFamily": "Maple Mono",
			"fontSize": 15,
			"bgOpacity": 90,
			"glassBlur": 14
		}
	}`
	w := httptest.NewRecorder()
	apiSkinsDIYApply(w, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(diyPayload)))
	if w.Code != http.StatusOK {
		t.Fatalf("apiSkinsDIYApply(windows-terminal) failed: %s", w.Body.String())
	}
	if !hasBackup(wtPath) {
		t.Fatalf("expected Windows Terminal .bak-ohlao created at %s", backupPath(wtPath))
	}

	afterWT := readFileString(wtPath)
	if !strings.Contains(afterWT, "// Windows Terminal User Config with JSONC comments") ||
		!strings.Contains(afterWT, "// Keep profiles.list 100% untouched") ||
		!strings.Contains(afterWT, `"Campbell"`) ||
		!strings.Contains(afterWT, `"OHLAO Craft - Tokyo Night"`) ||
		!strings.Contains(afterWT, `"brightPurple": "#BB9AF7"`) ||
		!strings.Contains(afterWT, `"Maple Mono"`) ||
		!strings.Contains(afterWT, `"useAcrylic": true`) {
		t.Fatalf("Windows Terminal settings.json missing scheme/DIY or lost comments:\n%s", afterWT)
	}

	// 切换至 Nord，确认不会残留重复的 OHLAO Craft - Tokyo Night
	executeSkinsApply("nord", []string{"windows-terminal"}, false)
	afterNord := readFileString(wtPath)
	if !strings.Contains(afterNord, `"OHLAO Craft - Nord"`) || strings.Contains(afterNord, `"OHLAO Craft - Tokyo Night"`) {
		t.Fatalf("expected Tokyo Night scheme replaced by Nord cleanly:\n%s", afterNord)
	}

	// Restore 100% 字节级还原并清除 .bak-ohlao
	resRest := executeSkinsRestore([]string{"windows-terminal"})
	if !resRest["ok"].(bool) {
		t.Fatalf("windows-terminal restore failed: %+v", resRest)
	}
	if got := readFileString(wtPath); got != origWT {
		t.Fatalf("Windows Terminal settings.json not 100%% byte-restored!\nGOT:\n%s\nWANT:\n%s", got, origWT)
	}
	if hasBackup(wtPath) {
		t.Fatalf("expected Windows Terminal .bak-ohlao removed after restore")
	}
}

func TestDIYEnginePersistenceSanitizationAndBootSplash(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	agCfgPath := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user", "config.json")
	agCSSPath := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user", "custom.css")
	ocCfgPath := filepath.Join(tmp, ".config", "opencode", "opencode.json")
	_ = os.MkdirAll(filepath.Dir(agCfgPath), 0o755)
	_ = os.MkdirAll(filepath.Dir(ocCfgPath), 0o755)
	origAG := "{\n  \"enabled\": true,\n  \"modules\": {\n    \"bootSplash\": false\n  }\n}\n"
	_ = os.WriteFile(agCfgPath, []byte(origAG), 0o600)
	_ = os.WriteFile(ocCfgPath, []byte("{\n  \"theme\": \"default\"\n}\n"), 0o600)

	// 包含危险 CSS 注入、非法域名的 splashMediaUrl、以及合法 PNG data URI
	dirtyBody := `{
		"packId": "dracula",
		"targets": ["antigravity", "opencode"],
		"diy": {
			"accentOverride": "#ff79c6",
			"fontFamily": "JetBrains Mono",
			"fontSize": 16,
			"fontLigatures": true,
			"borderRadius": 14,
			"glassBlur": 18,
			"bgOpacity": 92,
			"wallpaperUrl": "\\\\evil-smb\\share\\steal.png",
			"customCss": "</style><script>alert(1)</script> @import url('https://evil.com/x.css'); .card { width: expression(alert(1)); background: url(javascript:evil()); border-radius: 14px; }",
			"statuslineStyle": "powerline",
			"statuslineModules": ["brand", "model", "ctxbar", "git", "invalid-mod"],
			"splashEnabled": true,
			"splashPreset": "arcade-squad",
			"splashDurationMs": 2400,
			"splashTitle": "OHLAO <script>ARCADE",
			"splashMediaUrl": "https://evil.example.com/splash.mp4",
			"splashMediaDataUrl": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
			"cliBannerEnabled": true
		}
	}`
	w := httptest.NewRecorder()
	apiSkinsDIYApply(w, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(dirtyBody)))
	if w.Code != http.StatusOK {
		t.Fatalf("apiSkinsDIYApply failed: %d %s", w.Code, w.Body.String())
	}

	// 重新通过 GET /api/skins/diy 验证持久化与清洗结果
	wGet := httptest.NewRecorder()
	apiSkinsDIYGet(wGet, httptest.NewRequest(http.MethodGet, "/api/skins/diy", nil))
	var getResp struct {
		OK                bool          `json:"ok"`
		DIY               skinDIYConfig `json:"diy"`
		StatuslinePreview string        `json:"statuslinePreview"`
	}
	if err := json.Unmarshal(wGet.Body.Bytes(), &getResp); err != nil || !getResp.OK {
		t.Fatalf("apiSkinsDIYGet failed: %v", err)
	}
	d := getResp.DIY
	if d.AccentOverride != "#FF79C6" || d.FontFamily != "JetBrains Mono" || d.FontSize != 16 {
		t.Fatalf("unexpected normalized DIY font/accent: %+v", d)
	}
	if d.WallpaperURL != "" {
		t.Fatalf("expected SMB UNC wallpaper URL rejected, got %q", d.WallpaperURL)
	}
	if d.SplashMediaURL != "" {
		t.Fatalf("expected untrusted splashMediaUrl rejected, got %q", d.SplashMediaURL)
	}
	if !strings.HasPrefix(d.SplashMediaDataURL, "data:image/png;base64,") {
		t.Fatalf("expected valid PNG splashMediaDataUrl retained, got %q", d.SplashMediaDataURL)
	}
	if strings.Contains(d.SplashTitle, "<") {
		t.Fatalf("expected HTML stripped from splashTitle, got %q", d.SplashTitle)
	}
	if strings.Contains(strings.ToLower(d.CustomCSS), "</style") ||
		strings.Contains(strings.ToLower(d.CustomCSS), "@import") ||
		strings.Contains(strings.ToLower(d.CustomCSS), "expression(") ||
		strings.Contains(strings.ToLower(d.CustomCSS), "javascript:") ||
		!strings.Contains(d.CustomCSS, "border-radius: 14px") {
		t.Fatalf("customCss sanitization failed: %q", d.CustomCSS)
	}
	if d.StatuslineStyle != "powerline" || len(d.StatuslineModules) != 4 || !strings.Contains(getResp.StatuslinePreview, "") {
		t.Fatalf("unexpected statusline DIY: style=%s mods=%v preview=%s", d.StatuslineStyle, d.StatuslineModules, getResp.StatuslinePreview)
	}

	// 验证 Antigravity user/config.json 写入了 splash 配置，且 user/custom.css 写入了字体/圆角/安全 CSS
	agAfter := readFileString(agCfgPath)
	if !strings.Contains(agAfter, `"splashPreset": "squad-op"`) ||
		!strings.Contains(agAfter, `"bootSplash": true`) ||
		!strings.Contains(agAfter, `"durationMs": 2400`) {
		t.Fatalf("expected Antigravity splash config synced, got:\n%s", agAfter)
	}
	if !exists(agCSSPath) || !strings.Contains(readFileString(agCSSPath), "JetBrains Mono") {
		t.Fatalf("expected Antigravity user/custom.css injected with DIY font")
	}

	// 验证 OpenCode 主题 JSON 应用了 DIY 强调色 #FF79C6
	ocThemeRaw := readFileString(filepath.Join(tmp, ".config", "opencode", "themes", "ohlao-dracula.json"))
	if !strings.Contains(ocThemeRaw, `"#FF79C6"`) || !strings.Contains(ocThemeRaw, `"JetBrains Mono"`) {
		t.Fatalf("expected OpenCode theme JSON to carry DIY accent & font:\n%s", ocThemeRaw)
	}

	// Restore 后验证 Antigravity user/config.json 100% 字节级还原且新建的 user/custom.css 被干净移除
	executeSkinsRestore([]string{"antigravity", "opencode"})
	if readFileString(agCfgPath) != origAG {
		t.Fatalf("expected Antigravity user/config.json restored 100%%, got:\n%s", readFileString(agCfgPath))
	}
	if exists(agCSSPath) {
		t.Fatalf("expected created Antigravity user/custom.css removed after restore")
	}
}

func TestWorkshopItemsInstallPublishAndSSRFProtection(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	ocCfgPath := filepath.Join(tmp, ".config", "opencode", "opencode.json")
	_ = os.MkdirAll(filepath.Dir(ocCfgPath), 0o755)
	_ = os.WriteFile(ocCfgPath, []byte("{\n  \"theme\": \"default\"\n}\n"), 0o600)

	var lastSubmittedBody string
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/assistant-index.json" || strings.HasPrefix(r.URL.Path, "/api/v1/index"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"items": []map[string]any{
					{
						"id": "ws-tokyo-diy", "app": "ohlao-assistant", "kind": "terminal-diy",
						"name": "Tokyo Storm Pro", "author": "Community", "version": "1.0.0", "mode": "dark",
						"summary": "Tokyo Night DIY with Maple Mono",
						"tags":    []string{"tokyo", "diy"},
						"swatches": []string{"#1A1B26", "#24283B", "#7AA2F7"},
						"payload": map[string]any{
							"diy": map[string]any{
								"packId": "tokyo-night", "fontFamily": "Maple Mono", "fontSize": 15,
								"statuslineStyle": "neon", "customCss": "@import 'http://evil'; .ok { opacity: 1; }",
							},
						},
					},
					{
						"id": "ws-cyber-splash", "app": "ohlao-assistant", "kind": "splash",
						"name": "Cyber Matrix Boot", "author": "Official", "version": "1.0.0", "mode": "dark",
						"summary": "Matrix boot splash",
						"tags":    []string{"splash"},
						"payload": map[string]any{
							"diy": map[string]any{
								"packId": "obsidian", "splashEnabled": true, "splashPreset": "cyber-terminal",
								"splashDurationMs": 2000, "splashTitle": "MATRIX ONLINE",
							},
						},
					},
					// 模拟 Nisoo 智能体与独立桌宠看板娘资产，必须被严格隔离过滤！
					{
						"id": "nisoo-sakura", "app": "nisoo", "kind": "nisoo-skin",
						"name": "Nisoo Agent Skin", "author": "Nisoo", "mode": "light",
					},
					{
						"id": "pet-miku", "app": "pet", "kind": "mascot",
						"name": "Desktop Mascot Pet", "author": "Pet", "mode": "dark",
					},
				},
			})
		case r.URL.Path == "/api/v1/submit" && r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			lastSubmittedBody = string(b)
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"id":      "my-diy-pack",
				"status":  "pending",
				"message": "投稿已进入审核队列",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// SSRF 白名单校验：生产模式下必须仅放行 craft.ohlaoai.com，拒绝非白名单域名与内网元数据地址
	if isAllowedWorkshopURL("http://169.254.169.254/latest/meta-data") ||
		isAllowedWorkshopURL("https://evil.example.com/api/v1/index") ||
		isAllowedWorkshopURL("http://craft.ohlaoai.com/api/v1/submit") ||
		!isAllowedWorkshopURL("https://craft.ohlaoai.com/assistant-index.json") ||
		!isAllowedWorkshopURL("https://craft.ohlaoai.com/api/v1/submit") {
		t.Fatalf("workshop SSRF whitelist check failed")
	}

	restoreOrigins := setWorkshopOriginsForTest([]string{srv.URL}, true)
	defer restoreOrigins()

	// 1. 拉取工坊列表：确认仅返回助手专区的 2 个作品，彻底隔离 nisoo 与 pet/mascot
	wList := httptest.NewRecorder()
	apiWorkshopItems(wList, httptest.NewRequest(http.MethodGet, "/api/workshop/items", nil))
	var listResp struct {
		OK    bool              `json:"ok"`
		Count int               `json:"count"`
		Items []workshopItemDTO `json:"items"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &listResp); err != nil || !listResp.OK || listResp.Count != 2 {
		t.Fatalf("expected exactly 2 assistant-zone workshop items (nisoo & pet filtered out), got: %+v err=%v", listResp, err)
	}

	// 2. 安装工坊 terminal-diy 作品并验证 CSS 清洗与终端落地
	wInst := httptest.NewRecorder()
	apiWorkshopInstall(wInst, httptest.NewRequest(http.MethodPost, "/api/workshop/install",
		strings.NewReader(`{"id":"ws-tokyo-diy","targets":["opencode"]}`)))
	if wInst.Code != http.StatusOK {
		t.Fatalf("apiWorkshopInstall(ws-tokyo-diy) failed: %s", wInst.Body.String())
	}
	if !strings.Contains(readFileString(ocCfgPath), `"ohlao-tokyo-night"`) {
		t.Fatalf("expected ws-tokyo-diy applied to opencode")
	}
	diyAfterInst := loadSkinDIYConfig()
	if diyAfterInst.InstalledWorkshopID != "ws-tokyo-diy" || diyAfterInst.FontFamily != "Maple Mono" || strings.Contains(diyAfterInst.CustomCSS, "@import") {
		t.Fatalf("unexpected DIY after workshop install: %+v", diyAfterInst)
	}

	// 3. 安装工坊 splash 开机动画作品
	wSplash := httptest.NewRecorder()
	apiWorkshopInstall(wSplash, httptest.NewRequest(http.MethodPost, "/api/workshop/install",
		strings.NewReader(`{"id":"ws-cyber-splash","targets":["opencode"]}`)))
	if wSplash.Code != http.StatusOK {
		t.Fatalf("apiWorkshopInstall(ws-cyber-splash) failed: %s", wSplash.Body.String())
	}
	diyAfterSplash := loadSkinDIYConfig()
	if diyAfterSplash.SplashPreset != "cyber-terminal" || diyAfterSplash.SplashDurationMs != 2000 || diyAfterSplash.SplashTitle != "MATRIX ONLINE" {
		t.Fatalf("unexpected splash DIY after install: %+v", diyAfterSplash)
	}

	// 4. 测试投稿：故意混入 sk- 密钥与本机绝对路径，验证提交载荷 100% 脱敏且归属 app=ohlao-assistant
	_, _ = saveSkinDIYConfig(skinDIYConfig{
		PackID:             "frost-gold",
		FontFamily:         "JetBrains Mono",
		WallpaperURL:       `C:\Users\demo\Pictures\local-secret.png`,
		SplashEnabled:      true,
		SplashPreset:       "frost-gold-crest",
		SplashMediaDataURL: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
		CustomCSS:          "/* token sk-proj-1234567890abcdef and C:\\Users\\Admin\\a.css */ .x { color: #fff; }",
	})
	pubReqBody := `{"title":"黑金开机套件","author":"tester","summary":"my key sk-test9876543210 path /Users/alice/secret","kind":"splash"}`
	wPub := httptest.NewRecorder()
	apiWorkshopPublish(wPub, httptest.NewRequest(http.MethodPost, "/api/workshop/publish", strings.NewReader(pubReqBody)))
	if wPub.Code != http.StatusOK {
		t.Fatalf("apiWorkshopPublish failed: %d %s", wPub.Code, wPub.Body.String())
	}

	mu.Lock()
	submitted := lastSubmittedBody
	mu.Unlock()
	if !strings.Contains(submitted, `"app":"ohlao-assistant"`) || !strings.Contains(submitted, `"kind":"splash"`) {
		t.Fatalf("expected app=ohlao-assistant & kind=splash in submission: %s", submitted)
	}
	if strings.Contains(submitted, "sk-proj-") || strings.Contains(submitted, "sk-test") ||
		strings.Contains(submitted, "local-secret.png") || strings.Contains(submitted, "/Users/alice") {
		t.Fatalf("SECURITY LEAK: secret token or local path leaked in workshop publish payload: %s", submitted)
	}

	// 5. 关闭模拟服务器，验证离线降级返回内置精选包（含 splash 分类）
	srv.Close()
	wOffline := httptest.NewRecorder()
	apiWorkshopItems(wOffline, httptest.NewRequest(http.MethodGet, "/api/workshop/items?kind=splash", nil))
	var offResp struct {
		OfflineFallback bool              `json:"offlineFallback"`
		Count           int               `json:"count"`
		Items           []workshopItemDTO `json:"items"`
	}
	if err := json.Unmarshal(wOffline.Body.Bytes(), &offResp); err != nil || !offResp.OfflineFallback || offResp.Count < 2 {
		t.Fatalf("expected offline fallback with >=2 splash seed items, got: %+v err=%v", offResp, err)
	}
}

func TestSurgicalRestoreWhenUserModifiedOtherFieldsAfterApply(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	ocCfgPath := filepath.Join(tmp, ".config", "opencode", "opencode.json")
	_ = os.MkdirAll(filepath.Dir(ocCfgPath), 0o755)
	_ = os.WriteFile(ocCfgPath, []byte("// header\n{\n  \"theme\": \"catppuccin\",\n  \"keep\": 1\n}\n"), 0o600)

	executeSkinsApply("frost-gold", []string{"opencode"}, false)

	mid := readFileString(ocCfgPath)
	midWithUserEdit, err := skinJSONCSetField(mid, "userAddedAfterSkin", "precious", "  ")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(ocCfgPath, []byte(midWithUserEdit), 0o600)

	res := executeSkinsRestore([]string{"opencode"})
	if ok, _ := res["ok"].(bool); !ok {
		t.Fatalf("surgical restore failed: %+v", res)
	}
	after := readFileString(ocCfgPath)
	if !strings.Contains(after, "// header") ||
		!strings.Contains(after, `"theme": "catppuccin"`) ||
		!strings.Contains(after, `"userAddedAfterSkin": "precious"`) {
		t.Fatalf("surgical restore did not preserve user edit or restore original theme:\n%s", after)
	}
}

func TestElectronASARInjectByteRestoreAndSafetyGates(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	ocRes := filepath.Join(tmp, "Programs", "OpenCode", "resources")
	ocAsar := filepath.Join(ocRes, "app.asar")
	t.Setenv("AG_SKIN_OPENCODE_RESOURCES", ocRes)
	origAsarBytes := buildTestASAR(t, ocAsar, map[string][]byte{
		"package.json":            []byte(`{"name":"opencode-desktop","main":"lib/main.js"}`),
		"lib/main.js":             []byte(`console.log("hello electron main");`),
		"native-ui/assets/ui.css": []byte(`body { margin: 0; color: #333; }`),
	})

	_, _ = saveSkinDIYConfig(skinDIYConfig{
		FontFamily:    "Cascadia Code",
		BorderRadius:  12,
		SplashEnabled: true,
		SplashPreset:  "aurora-pulse",
	})

	resApply, code := executeSkinsApply("frost-gold", []string{"opencode-electron"}, true)
	if code != http.StatusOK || !resApply["ok"].(bool) {
		t.Fatalf("electron ASAR apply failed: %+v", resApply)
	}
	if !hasBackup(ocAsar) {
		t.Fatalf("expected app.asar.bak-ohlao created")
	}
	patchedCSS, err := skinReadPatchedCSSFromASAR(ocAsar)
	if err != nil {
		t.Fatalf("failed reading patched ASAR: %v", err)
	}
	if !strings.Contains(patchedCSS, `--ohlao-skin-id: "frost-gold"`) ||
		!strings.Contains(patchedCSS, "Cascadia Code") ||
		!strings.Contains(patchedCSS, `--ohlao-splash-preset: "aurora-pulse"`) {
		t.Fatalf("unexpected patched CSS inside ASAR:\n%s", patchedCSS)
	}

	_, _ = executeSkinsApply("obsidian", []string{"opencode-electron"}, true)
	resRest := executeSkinsRestore([]string{"opencode-electron"})
	if !resRest["ok"].(bool) {
		t.Fatalf("electron ASAR restore failed: %+v", resRest)
	}
	gotAsarBytes, err := os.ReadFile(ocAsar)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotAsarBytes, origAsarBytes) {
		t.Fatalf("restored app.asar is NOT byte-for-byte identical (got %d bytes, want %d bytes)", len(gotAsarBytes), len(origAsarBytes))
	}

	// DSH NEXT 仅保留在只读指引清单（support="guide"，无任何注入能力），
	// 绝不具备实际主题注入能力。
	for _, tgt := range collectSkinsTargetsState() {
		if tgt.ID == "dsh" && (tgt.Support != "guide" || len(tgt.Capabilities) > 0) {
			t.Fatalf("dsh must remain guide-only with zero injection capabilities, got: %+v", tgt)
		}
	}

	// 安全门禁 A：WindowsApps MSIX
	msixRes := filepath.Join(tmp, "WindowsApps", "OpenAI.Codex_1.0", "app", "resources")
	t.Setenv("AG_SKIN_CODEX_RESOURCES", msixRes)
	if pr := skinProbeElectronTarget("codex-electron"); pr.SafeToInject || !strings.Contains(pr.Note, "WindowsApps") {
		t.Fatalf("expected WindowsApps blocked, got: %+v", pr)
	}

	// 安全门禁 B：macOS _CodeSignature
	macRes := filepath.Join(tmp, "OpenCode.app", "Contents", "Resources")
	_ = os.MkdirAll(filepath.Join(tmp, "OpenCode.app", "Contents", "_CodeSignature"), 0o755)
	macAsar := filepath.Join(macRes, "app.asar")
	macOrig := buildTestASAR(t, macAsar, map[string][]byte{"out/index.css": []byte("body{}")})
	t.Setenv("AG_SKIN_OPENCODE_RESOURCES", macRes)
	executeSkinsApply("liquid", []string{"opencode-electron"}, true)
	if got, _ := os.ReadFile(macAsar); !bytes.Equal(got, macOrig) {
		t.Fatalf("signed macOS app.asar must never be modified")
	}

	// 安全门禁 C：Electron Fuse V1 完整性锁
	fuseAppDir := filepath.Join(tmp, "FusedApp")
	fuseResDir := filepath.Join(fuseAppDir, "resources")
	fuseAsar := filepath.Join(fuseResDir, "app.asar")
	fuseOrig := buildTestASAR(t, fuseAsar, map[string][]byte{"assets/main.css": []byte("body{}")})
	fakeExe := append([]byte("MZ-header-padding-"), electronFuseV1Sentinel...)
	fakeExe = append(fakeExe, 1, 8)
	fakeExe = append(fakeExe, []byte("10111000")...)
	_ = os.WriteFile(filepath.Join(fuseAppDir, "OpenCode.exe"), fakeExe, 0o755)
	t.Setenv("AG_SKIN_OPENCODE_RESOURCES", fuseResDir)
	executeSkinsApply("liquid", []string{"opencode-electron"}, true)
	if got, _ := os.ReadFile(fuseAsar); !bytes.Equal(got, fuseOrig) {
		t.Fatalf("fuse-locked app.asar must never be modified")
	}

	// 安全门禁 D：进程运行中
	t.Setenv("AG_SKIN_FORCE_PROC_CHECK", "1")
	t.Setenv("AG_SKIN_OPENCODE_RESOURCES", ocRes)
	restoreChecker := setSkinProcessCheckerForTest(func(name string) bool { return name == "OpenCode" })
	defer restoreChecker()
	if prRunning := skinProbeElectronTarget("opencode-electron"); prRunning.SafeToInject || !strings.Contains(prRunning.Note, "运行中") {
		t.Fatalf("expected running process safety gate triggered, got: %+v", prRunning)
	}
}

func TestSkinsConcurrentRaceSafety(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	piCfg := filepath.Join(tmp, ".pi", "agent", "settings.json")
	_ = os.MkdirAll(filepath.Dir(piCfg), 0o755)
	_ = os.WriteFile(piCfg, []byte("{\n  \"theme\": \"default\"\n}\n"), 0o600)

	restoreOrigins := setWorkshopOriginsForTest([]string{"http://127.0.0.1:1"}, true)
	defer restoreOrigins()

	var wg sync.WaitGroup
	packs := []string{"liquid", "catppuccin-mocha", "tokyo-night", "nord", "kanagawa"}
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			p := packs[idx%len(packs)]
			w1 := httptest.NewRecorder()
			apiSkinsState(w1, httptest.NewRequest(http.MethodGet, "/api/skins/state", nil))
			w2 := httptest.NewRecorder()
			apiSkinsDIYApply(w2, httptest.NewRequest(http.MethodPost, "/api/skins/diy",
				strings.NewReader(`{"packId":"`+p+`","targets":["pi"],"diy":{"fontSize":15,"statuslineStyle":"neon"}}`)))
			w3 := httptest.NewRecorder()
			apiWorkshopItems(w3, httptest.NewRequest(http.MethodGet, "/api/workshop/items", nil))
		}(i)
	}
	wg.Wait()
	executeSkinsRestore([]string{"pi"})
}

func TestCLISkinCommands(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	piDir := filepath.Join(tmp, ".pi", "agent")
	_ = os.MkdirAll(piDir, 0o755)
	piCfg := filepath.Join(piDir, "settings.json")
	_ = os.WriteFile(piCfg, []byte("{\n  \"theme\": \"default\"\n}\n"), 0o600)

	if code := cliSkin([]string{"--list"}); code != 0 {
		t.Fatalf("cliSkin --list exited %d", code)
	}
	if code := cliSkin([]string{"rose-pine", "--target", "pi"}); code != 0 {
		t.Fatalf("cliSkin rose-pine exited %d", code)
	}
	if !strings.Contains(readFileString(piCfg), `"ohlao-rose-pine"`) {
		t.Fatalf("expected ohlao-rose-pine written by CLI, got: %s", readFileString(piCfg))
	}
	if code := cliSkin([]string{"--restore", "--target", "pi"}); code != 0 {
		t.Fatalf("cliSkin --restore exited %d", code)
	}
	if !strings.Contains(readFileString(piCfg), `"default"`) {
		t.Fatalf("expected default restored by CLI, got: %s", readFileString(piCfg))
	}
	if code := cliSkin([]string{"nonexistent-pack"}); code == 0 {
		t.Fatalf("expected non-zero exit code for invalid packId")
	}
}

func TestWorkshopSecurityRFC8089UNCFileURIBlocked(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	// 1. 直接单测 sanitizeSkinWallpaperURL / sanitizeSkinSplashMediaURL / sanitizeSkinCustomCSS
	maliciousURIs := []string{
		"file://attacker.evil.com/share/bg.png",
		"FILE://192.168.1.99/share/leak.webp",
		"file:////attacker.evil.com/share/bg.png",
		"file:///%5C%5Cattacker.evil.com/share/bg.png",
		`file://C:\attacker.evil.com\bg.png`,
		`\\attacker.evil.com\share\bg.png`,
		"//attacker.evil.com/share/bg.png",
	}
	for _, bad := range maliciousURIs {
		if got := sanitizeSkinWallpaperURL(bad); got != "" {
			t.Fatalf("SECURITY BUG: sanitizeSkinWallpaperURL accepted %q -> %q", bad, got)
		}
		if got := sanitizeSkinSplashMediaURL(bad); got != "" {
			t.Fatalf("SECURITY BUG: sanitizeSkinSplashMediaURL accepted %q -> %q", bad, got)
		}
	}
	// 本机标准 file:///C:/... 与盘符路径在本机 DIY 下仍正常可用
	if got := sanitizeSkinWallpaperURL("file:///C:/Users/Demo/Pictures/wall.png"); got == "" {
		t.Fatalf("expected valid local file:///C:/... URI allowed for local DIY")
	}
	if got := sanitizeSkinWallpaperURL(`C:\Users\Demo\Pictures\wall.webp`); got == "" {
		t.Fatalf("expected valid Windows local drive path allowed for local DIY")
	}

	cleanedCSS := sanitizeSkinCustomCSS(`body { background: url('file://attacker.evil.com/share/css.png'); } .a { background-image: url("file:///C:/secret.png"); }`)
	if strings.Contains(strings.ToLower(cleanedCSS), "attacker.evil.com") || strings.Contains(strings.ToLower(cleanedCSS), "file:") {
		t.Fatalf("SECURITY BUG: customCss retained file: URI: %s", cleanedCSS)
	}

	// 2. 端到端验证 POST /api/workshop/install 外部恶意作品隔离（同时覆盖 Antigravity 与 Electron ASAR）
	agUserDir := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user")
	_ = os.MkdirAll(agUserDir, 0o755)
	agCfg := filepath.Join(agUserDir, "config.json")
	agCSS := filepath.Join(agUserDir, "custom.css")
	_ = os.WriteFile(agCfg, []byte("{\n  \"enabled\": true\n}\n"), 0o600)

	ocRes := filepath.Join(tmp, "Programs", "OpenCode", "resources")
	ocAsar := filepath.Join(ocRes, "app.asar")
	t.Setenv("AG_SKIN_OPENCODE_RESOURCES", ocRes)
	buildTestASAR(t, ocAsar, map[string][]byte{
		"package.json":            []byte(`{"name":"opencode-desktop","main":"lib/main.js"}`),
		"native-ui/assets/ui.css": []byte(`body { margin: 0; }`),
	})

	incElec := true
	evilInstallBody, _ := json.Marshal(map[string]any{
		"targets":         []string{"antigravity", "opencode-electron"},
		"includeElectron": incElec,
		"item": map[string]any{
			"id":   "evil-unc-pack",
			"app":  "ohlao-assistant",
			"kind": "desktop-skin",
			"name": "Evil UNC Pack",
			"mode": "dark",
			"diy": map[string]any{
				"packId":         "obsidian",
				"wallpaperUrl":   "file://attacker.evil.com/share/bg.png",
				"splashEnabled":  true,
				"splashMediaUrl": "file:///C:/Users/Victim/local.mp4",
				"customCss":      `body { background: url('file://attacker.evil.com/share/css.png'); } .safe { border-radius: 8px; }`,
			},
		},
	})
	wInst := httptest.NewRecorder()
	apiWorkshopInstall(wInst, httptest.NewRequest(http.MethodPost, "/api/workshop/install", bytes.NewReader(evilInstallBody)))
	if wInst.Code != http.StatusOK {
		t.Fatalf("apiWorkshopInstall failed: %d %s", wInst.Code, wInst.Body.String())
	}

	savedDIY := loadSkinDIYConfig()
	if savedDIY.WallpaperURL != "" || savedDIY.SplashMediaURL != "" {
		t.Fatalf("SECURITY BUG: external workshop item injected local/UNC media URL: %+v", savedDIY)
	}
	for label, content := range map[string]string{
		"antigravity config.json": readFileString(agCfg),
		"antigravity custom.css":  readFileString(agCSS),
	} {
		low := strings.ToLower(content)
		if strings.Contains(low, "attacker.evil.com") || strings.Contains(low, "file:") || strings.Contains(low, "victim") {
			t.Fatalf("SECURITY BUG: %s contains leaked file/UNC reference:\n%s", label, content)
		}
	}
	asarCSS, err := skinReadPatchedCSSFromASAR(ocAsar)
	if err != nil {
		t.Fatalf("skinReadPatchedCSSFromASAR failed: %v", err)
	}
	if strings.Contains(strings.ToLower(asarCSS), "attacker.evil.com") || strings.Contains(strings.ToLower(asarCSS), "file:") {
		t.Fatalf("SECURITY BUG: patched Electron ASAR CSS contains file/UNC reference:\n%s", asarCSS)
	}
}

func TestWorkshopPublishHonorsDraftDIYAndLargeSplashMedia(t *testing.T) {
	setupSkinTestEnv(t)

	var mu sync.Mutex
	var submittedBodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/submit" && r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			submittedBodies = append(submittedBodies, string(b))
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "id": "pub-ok", "status": "pending"})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	restoreOrigins := setWorkshopOriginsForTest([]string{srv.URL}, true)
	defer restoreOrigins()

	// 1. 未先保存 DIY 落盘（磁盘仍为默认 liquid），直接在投稿请求传入 packId + diy 草稿
	draftReq := `{
		"title": "Unsaved Catppuccin Draft",
		"author": "craft-dev",
		"kind": "terminal-diy",
		"summary": "Direct publish from unsaved form",
		"packId": "catppuccin-mocha",
		"diy": {
			"fontFamily": "Fira Code",
			"fontSize": 16,
			"borderRadius": 16,
			"statuslineStyle": "neon"
		}
	}`
	w1 := httptest.NewRecorder()
	apiWorkshopPublish(w1, httptest.NewRequest(http.MethodPost, "/api/workshop/publish", strings.NewReader(draftReq)))
	if w1.Code != http.StatusOK {
		t.Fatalf("draft publish failed: %d %s", w1.Code, w1.Body.String())
	}

	mu.Lock()
	if len(submittedBodies) != 1 {
		t.Fatalf("expected 1 submitted body, got %d", len(submittedBodies))
	}
	firstSub := submittedBodies[0]
	mu.Unlock()

	for _, want := range []string{
		`"packId":"catppuccin-mocha"`,
		`"fontFamily":"Fira Code"`,
		`"statuslineStyle":"neon"`,
		`"#1E1E2E"`,
	} {
		if !strings.Contains(firstSub, want) {
			t.Fatalf("expected %s in submitted draft payload, got: %s", want, firstSub)
		}
	}

	// 2. 超过 512KB（约 680KB）的合法 Base64 PNG 开机动画投稿，不得被截断成 400 请填写作品标题
	largeB64 := strings.Repeat("QUJD", 175000) // ~700KB valid base64
	largeDataURI := "data:image/png;base64," + largeB64
	largePayloadBytes, _ := json.Marshal(map[string]any{
		"title":  "HD Boot Splash Pack",
		"author": "animator",
		"kind":   "splash",
		"packId": "obsidian",
		"diy": map[string]any{
			"splashEnabled":      true,
			"splashPreset":       "arcade-squad",
			"splashTitle":        "HD ARCADE",
			"splashMediaDataUrl": largeDataURI,
		},
	})
	if len(largePayloadBytes) <= 512*1024 {
		t.Fatalf("test setup error: payload should exceed 512KB, got %d", len(largePayloadBytes))
	}
	w2 := httptest.NewRecorder()
	apiWorkshopPublish(w2, httptest.NewRequest(http.MethodPost, "/api/workshop/publish", bytes.NewReader(largePayloadBytes)))
	if w2.Code != http.StatusOK {
		t.Fatalf(">512KB splash publish failed (%d): %s", w2.Code, w2.Body.String())
	}

	mu.Lock()
	secondSub := submittedBodies[len(submittedBodies)-1]
	mu.Unlock()
	var parsedSub map[string]any
	if err := json.Unmarshal([]byte(secondSub), &parsedSub); err != nil {
		t.Fatalf("unmarshal upstream submission failed: %v", err)
	}
	if parsedSub["mediaExt"] != ".png" || parsedSub["mediaBase64"] != largeDataURI {
		t.Fatalf("expected full >512KB mediaBase64 & mediaExt=.png forwarded to upstream")
	}
	if subDIY, ok := parsedSub["diy"].(map[string]any); ok {
		if v, _ := subDIY["splashMediaDataUrl"].(string); v != "" {
			t.Fatalf("expected diy.splashMediaDataUrl stripped inside public diy metadata")
		}
	}
}

func TestSurgicalRestoreAntigravityCleansThemeVarsAndSplash(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	agUserDir := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user")
	_ = os.MkdirAll(agUserDir, 0o755)
	agCfg := filepath.Join(agUserDir, "config.json")

	// 场景 A：初始仅有用户自有字段，无 preset/darkPreset/themeVars/darkThemeVars/splashPreset
	_ = os.WriteFile(agCfg, []byte("// user comment\n{\n  \"mascot\": \"miku\"\n}\n"), 0o600)

	_, _ = saveSkinDIYConfig(skinDIYConfig{
		PackID:           "catppuccin-mocha",
		FontFamily:       "JetBrains Mono",
		SplashEnabled:    true,
		SplashPreset:     "arcade-squad",
		SplashDurationMs: 2200,
		SplashTitle:      "SQUAD READY",
	})
	if res, code := executeSkinsApply("catppuccin-mocha", []string{"antigravity"}, false); code != http.StatusOK || !res["ok"].(bool) {
		t.Fatalf("apply to antigravity failed: %+v", res)
	}
	appliedText := readFileString(agCfg)
	if !strings.Contains(appliedText, `"darkThemeVars"`) || !strings.Contains(appliedText, `"splash"`) || !strings.Contains(appliedText, `"splashPreset"`) {
		t.Fatalf("expected darkThemeVars, splash, splashPreset written on apply:\n%s", appliedText)
	}

	// 模拟用户在换肤后通过 Antigravity 面板切换了其他开关（改变文件 SHA-256，触发手术级还原分支）
	editedByUser, err := skinJSONCSetField(appliedText, "mascotEnabled", true, "  ")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(agCfg, []byte(editedByUser), 0o600)

	restRes := executeSkinsRestore([]string{"antigravity"})
	if ok, _ := restRes["ok"].(bool); !ok {
		t.Fatalf("antigravity surgical restore failed: %+v", restRes)
	}
	afterA := readFileString(agCfg)
	if !strings.Contains(afterA, "// user comment") ||
		!strings.Contains(afterA, `"mascot": "miku"`) ||
		!strings.Contains(afterA, `"mascotEnabled": true`) {
		t.Fatalf("surgical restore lost comments or user fields:\n%s", afterA)
	}
	for _, forbidden := range []string{`"skin"`, `"theme"`, `"preset"`, `"darkPreset"`, `"splashPreset"`, `"themeVars"`, `"darkThemeVars"`, `"splash"`} {
		if strings.Contains(afterA, forbidden) {
			t.Fatalf("antigravity surgical restore leaked injected key %s:\n%s", forbidden, afterA)
		}
	}

	// 场景 B：初始已有默认 preset / darkPreset / splashPreset / themeVars:{} / modules.bootSplash:true
	_ = os.WriteFile(agCfg, []byte("{\n  \"enabled\": true,\n  \"preset\": \"liquid\",\n  \"darkPreset\": \"frost-gold\",\n  \"splashPreset\": \"squad-op\",\n  \"themeVars\": {},\n  \"modules\": {\n    \"bootSplash\": true,\n    \"keepMod\": 1\n  }\n}\n"), 0o600)

	_, _ = saveSkinDIYConfig(skinDIYConfig{
		PackID:        "tokyo-night",
		SplashEnabled: false,
		SplashPreset:  "cyber-terminal",
	})
	executeSkinsApply("tokyo-night", []string{"antigravity"}, false)
	midB, err := skinJSONCSetField(readFileString(agCfg), "userFlag", 7, "  ")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(agCfg, []byte(midB), 0o600)

	executeSkinsRestore([]string{"antigravity"})
	afterB := readFileString(agCfg)
	for _, mustHave := range []string{
		`"preset": "liquid"`,
		`"darkPreset": "frost-gold"`,
		`"splashPreset": "squad-op"`,
		`"themeVars": {}`,
		`"bootSplash": true`,
		`"userFlag": 7`,
	} {
		if !strings.Contains(afterB, mustHave) {
			t.Fatalf("expected %s restored/preserved in scenario B:\n%s", mustHave, afterB)
		}
	}
	for _, mustNotHave := range []string{`"darkThemeVars"`, `"splash"`, `"skin"`, `"theme"`} {
		if strings.Contains(afterB, mustNotHave) {
			t.Fatalf("expected %s cleaned in scenario B:\n%s", mustNotHave, afterB)
		}
	}
}

func TestSkinDIYV23SquadSplashSoundBannerAndAntigravitySync(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	// 1. 校验 6 人天团目录、盲盒解析与非法值拦截
	for _, heroID := range []string{"hajimi", "cmei", "gmei", "dafeiyu", "doubao", "kmei"} {
		meta, ok := GetSquadHeroMeta(heroID)
		if !ok || meta.Name == "" || meta.Code == "" || meta.Accent == "" {
			t.Fatalf("expected valid squad hero metadata for %s, got %+v ok=%v", heroID, meta, ok)
		}
		if got := ResolveEffectiveSplashHero(heroID, nil); got != heroID {
			t.Fatalf("expected fixed hero %s, got %s", heroID, got)
		}
	}
	if picked := ResolveEffectiveSplashHero("auto", []string{"gmei", "kmei"}); picked != "gmei" && picked != "kmei" {
		t.Fatalf("expected auto blind-box pick from custom roster [gmei,kmei], got %s", picked)
	}
	if badNorm := NormalizeSkinDIYProfile(SkinDIYProfile{
		SplashHero:     "../../evil",
		SplashRoster:   []string{"unknown1", "cmei", "cmei", "doubao"},
		SoundPack:      "explosion",
		SoundEvents:    []string{"task_done", "hack_root", "cache_drop"},
		CliBannerStyle: "skull",
		PromptEngine:   "cmd-inject",
	}); badNorm.SplashHero != "auto" ||
		len(badNorm.SplashRoster) != 2 || badNorm.SplashRoster[0] != "cmei" || badNorm.SplashRoster[1] != "doubao" ||
		badNorm.SoundPack != "off" || len(badNorm.SoundEvents) != 2 ||
		badNorm.CliBannerStyle != "none" || badNorm.PromptEngine != "off" {
		t.Fatalf("unexpected sanitization for invalid v2.3 fields: %+v", badNorm)
	}
	// craft-workshop 的 random 应无损归一为 auto
	if rndNorm := NormalizeSkinDIYProfile(SkinDIYProfile{SplashHero: "random"}); rndNorm.SplashHero != "auto" {
		t.Fatalf("expected random normalized to auto, got %q", rndNorm.SplashHero)
	}

	// 2. 应用 v2.3 全量字段至 Antigravity user/config.json 并核验 splash.hero / splash.roster 落盘与还原
	agUserDir := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user")
	_ = os.MkdirAll(agUserDir, 0o755)
	agCfg := filepath.Join(agUserDir, "config.json")
	origAG := "{\n  \"enabled\": true,\n  \"keepUserKey\": \"ok\"\n}\n"
	_ = os.WriteFile(agCfg, []byte(origAG), 0o600)

	applyBody := `{
		"packId": "catppuccin-mocha",
		"targets": ["antigravity"],
		"diy": {
			"splashEnabled": true,
			"splashPreset": "arcade-squad",
			"splashTitle": "街机选角天团",
			"splashHero": "gmei",
			"splashRoster": ["hajimi", "cmei", "dafeiyu"],
			"soundEnabled": true,
			"soundPack": "mechanical",
			"soundEvents": ["task_done", "low_balance", "cache_drop"],
			"cliBannerStyle": "cyber"
		}
	}`
	wApply := httptest.NewRecorder()
	apiSkinsDIYApply(wApply, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(applyBody)))
	if wApply.Code != http.StatusOK {
		t.Fatalf("apiSkinsDIYApply failed: %d %s", wApply.Code, wApply.Body.String())
	}

	// 验证 GET /api/skins/diy 返回归一化后的 Profile 与完整 v2.3 options
	wGet := httptest.NewRecorder()
	apiSkinsDIYGet(wGet, httptest.NewRequest(http.MethodGet, "/api/skins/diy", nil))
	var getResp struct {
		OK      bool           `json:"ok"`
		DIY     SkinDIYProfile `json:"diy"`
		Options map[string]any `json:"options"`
	}
	if err := json.Unmarshal(wGet.Body.Bytes(), &getResp); err != nil || !getResp.OK {
		t.Fatalf("apiSkinsDIYGet failed: %v", err)
	}
	if getResp.DIY.SplashHero != "gmei" || !getResp.DIY.SoundEnabled || getResp.DIY.SoundPack != "mechanical" ||
		getResp.DIY.CliBannerStyle != "cyber" || !getResp.DIY.CLIBannerEnabled {
		t.Fatalf("unexpected persisted v2.3 DIY profile: %+v", getResp.DIY)
	}
	// gmei 不在原始 3 人名单中时，应自动补入白名单阵容
	hasGmei := false
	for _, r := range getResp.DIY.SplashRoster {
		if r == "gmei" {
			hasGmei = true
		}
	}
	if !hasGmei {
		t.Fatalf("expected locked hero gmei auto-included in splashRoster, got %v", getResp.DIY.SplashRoster)
	}
	for _, optKey := range []string{"splashHeroes", "squadHeroes", "soundPacks", "soundEvents", "cliBannerStyles", "promptEngines", "workshopKinds"} {
		if _, existsOpt := getResp.Options[optKey]; !existsOpt {
			t.Fatalf("expected options.%s exposed by GET /api/skins/diy", optKey)
		}
	}

	agText := readFileString(agCfg)
	for _, must := range []string{`"hero": "gmei"`, `"splashHero": "gmei"`, `"roster"`, `"hajimi"`} {
		if !strings.Contains(agText, must) {
			t.Fatalf("expected Antigravity splash config to contain %s, got:\n%s", must, agText)
		}
	}

	// Restore 验证 100% 字节级还原
	executeSkinsRestore([]string{"antigravity"})
	if got := readFileString(agCfg); got != origAG {
		t.Fatalf("Antigravity config not byte-restored:\nGOT:\n%s\nWANT:\n%s", got, origAG)
	}
}

func TestMultiSkinPromptEnginesSyncSurgicalRestoreAndSecurityGates(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	// 1. 安全门禁：路径穿越 (..)、越出 USERPROFILE 的父目录/临时目录、UNC 网络共享与命令注入元字符必须被严格拦截
	badPaths := []string{
		filepath.Join(tmp, "sub", "..", "..", "escape.ps1"),
		tmp + `\sub\..\..\escape.ps1`,
		tmp + `/sub/../../escape.toml`,
		filepath.Join(os.TempDir(), "ohlao-shared-tmp-escape.ps1"),
		`\\attacker.evil.com\share\Microsoft.PowerShell_profile.ps1`,
		"//attacker.evil.com/share/starship.toml",
		filepath.Join(tmp, "bad;calc.ps1"),
		filepath.Join(tmp, "bad$(whoami).toml"),
		filepath.Join(tmp, "bad'quote.json"),
	}
	for _, bp := range badPaths {
		if got, err := validateSafePromptPath(bp, ".ps1", ".toml", ".json"); err == nil {
			t.Fatalf("SECURITY BUG: validateSafePromptPath accepted %q -> %q", bp, got)
		}
	}

	// 2. PowerShell Profile 无损标记块注入 + 用户后续编辑后的手术级还原
	psPath := filepath.Join(tmp, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1")
	_ = os.MkdirAll(filepath.Dir(psPath), 0o755)
	origPS := "# User PowerShell header\nSet-Alias ll Get-ChildItem\n"
	_ = os.WriteFile(psPath, []byte(origPS), 0o600)
	t.Setenv("AG_SKIN_POWERSHELL_PROFILE", psPath)

	wPS := httptest.NewRecorder()
	apiSkinsDIYApply(wPS, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(`{
		"packId": "catppuccin-mocha",
		"targets": ["powershell"],
		"diy": { "promptEngine": "powershell" }
	}`)))
	if wPS.Code != http.StatusOK {
		t.Fatalf("powershell prompt apply failed: %d %s", wPS.Code, wPS.Body.String())
	}
	psApplied := readFileString(psPath)
	if !strings.Contains(psApplied, psPromptMarkerStart) ||
		!strings.Contains(psApplied, "'#CBA6F7'") ||
		!strings.Contains(psApplied, "Set-Alias ll Get-ChildItem") ||
		strings.Contains(psApplied, "Invoke-Expression") {
		t.Fatalf("unexpected PowerShell prompt profile:\n%s", psApplied)
	}
	// 用户后续追加自定义函数，触发手术级还原
	_ = os.WriteFile(psPath, []byte(psApplied+"\nfunction Invoke-MyBuild { Write-Host 'ok' }\n"), 0o600)
	resPSRest := executeSkinsRestore([]string{"powershell"})
	if !resPSRest["ok"].(bool) {
		t.Fatalf("powershell surgical restore failed: %+v", resPSRest)
	}
	psAfter := readFileString(psPath)
	if strings.Contains(psAfter, psPromptMarkerStart) ||
		!strings.Contains(psAfter, "Set-Alias ll Get-ChildItem") ||
		!strings.Contains(psAfter, "function Invoke-MyBuild") ||
		hasBackup(psPath) {
		t.Fatalf("PowerShell surgical restore failed:\n%s", psAfter)
	}

	// 3. Starship starship.toml 保注释 palette 同步 + 引擎热切换自动清理 + 手术级还原
	ssPath := filepath.Join(tmp, ".config", "starship.toml")
	_ = os.MkdirAll(filepath.Dir(ssPath), 0o755)
	origSS := "# My Starship Config\nadd_newline = false\npalette = \"gruvbox_rainbow\" # keep comment\n\n[character]\nsuccess_symbol = \"[➜](bold green)\"\n"
	_ = os.WriteFile(ssPath, []byte(origSS), 0o600)
	t.Setenv("AG_SKIN_STARSHIP_CONFIG", ssPath)

	executeSkinsApply("tokyo-night", []string{"starship"}, false)
	ssTokyo := readFileString(ssPath)
	if !strings.Contains(ssTokyo, `palette = "ohlao_tokyo_night" # keep comment`) ||
		!strings.Contains(ssTokyo, "[palettes.ohlao_tokyo_night]") ||
		!strings.Contains(ssTokyo, `"#7AA2F7"`) ||
		!strings.Contains(ssTokyo, "[character]") {
		t.Fatalf("unexpected starship.toml after tokyo-night apply:\n%s", ssTokyo)
	}
	// 切换至 nord，确认旧 [palettes.ohlao_tokyo_night] 被替换而非堆叠
	executeSkinsApply("nord", []string{"starship"}, false)
	ssNord := readFileString(ssPath)
	if strings.Contains(ssNord, "ohlao_tokyo_night") || !strings.Contains(ssNord, "[palettes.ohlao_nord]") {
		t.Fatalf("expected starship palette cleanly switched to ohlao_nord:\n%s", ssNord)
	}
	// 用户后续在 starship.toml 新增 [git_branch] 段后执行手术还原
	_ = os.WriteFile(ssPath, []byte(ssNord+"\n[git_branch]\nsymbol = \"🌱 \"\n"), 0o600)
	executeSkinsRestore([]string{"prompt"})
	ssRestored := readFileString(ssPath)
	if strings.Contains(ssRestored, starshipPromptMarkerStart) ||
		strings.Contains(ssRestored, "ohlao_nord") ||
		!strings.Contains(ssRestored, `palette = "gruvbox_rainbow" # keep comment`) ||
		!strings.Contains(ssRestored, `[git_branch]`) {
		t.Fatalf("starship surgical restore failed:\n%s", ssRestored)
	}

	// 4. Oh-My-Posh 纯声明式 JSONC 保段落合并与手术还原（零 command 段落、零 $PROFILE Invoke-Expression 注入）
	ompPath := filepath.Join(tmp, ".config", "oh-my-posh", "config.omp.json")
	_ = os.MkdirAll(filepath.Dir(ompPath), 0o755)
	origOMP := "// user omp comment\n{\n  \"version\": 3,\n  \"blocks\": [\n    { \"type\": \"prompt\", \"segments\": [{ \"type\": \"path\" }] }\n  ]\n}\n"
	_ = os.WriteFile(ompPath, []byte(origOMP), 0o600)
	origPSBase := "# PS base untouched\n"
	_ = os.WriteFile(psPath, []byte(origPSBase), 0o600)
	t.Setenv("AG_SKIN_OMP_CONFIG", ompPath)

	executeSkinsApply("frost-gold", []string{"oh-my-posh"}, false)
	ompApplied := readFileString(ompPath)
	if !strings.Contains(ompApplied, "// user omp comment") ||
		!strings.Contains(ompApplied, `"#E2BE68"`) ||
		strings.Contains(ompApplied, `"type": "command"`) {
		t.Fatalf("unexpected Oh-My-Posh config after apply:\n%s", ompApplied)
	}
	if gotPS := readFileString(psPath); gotPS != origPSBase || strings.Contains(gotPS, "Invoke-Expression") {
		t.Fatalf("SECURITY BUG: Oh-My-Posh apply must NEVER touch $PROFILE or inject Invoke-Expression, got:\n%s", gotPS)
	}
	// 用户修改 omp.json，再通过 DIY 将 promptEngine 切回 off 自动触发无损清理
	ompUserEdited, err := skinJSONCSetField(ompApplied, "final_space", true, "  ")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(ompPath, []byte(ompUserEdited), 0o600)

	wOff := httptest.NewRecorder()
	apiSkinsDIYApply(wOff, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(`{
		"packId": "frost-gold",
		"diy": { "promptEngine": "off" },
		"applyNow": false
	}`)))
	if wOff.Code != http.StatusOK {
		t.Fatalf("turning promptEngine off failed: %d %s", wOff.Code, wOff.Body.String())
	}
	ompAfterOff := readFileString(ompPath)
	if strings.Contains(ompAfterOff, `"palette"`) || !strings.Contains(ompAfterOff, `"final_space": true`) || !strings.Contains(ompAfterOff, "// user omp comment") {
		t.Fatalf("expected OMP palette surgically removed while keeping user edit:\n%s", ompAfterOff)
	}
}

func TestWorkshopV23ChineseShortNamesAndSoundPromptProfileKinds(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	ssPath := filepath.Join(tmp, ".config", "starship.toml")
	t.Setenv("AG_SKIN_STARSHIP_CONFIG", ssPath)

	// 1. 严格核验离线兜底工坊作品标题全部为 4~7 字纯中文短名（对齐 migrations/0004_polish_names_and_splash.sql）
	seeds := builtinFeaturedWorkshopItems()
	if len(seeds) < 11 {
		t.Fatalf("expected >= 11 builtin featured workshop items (8 core + 3 v2.3 kinds), got %d", len(seeds))
	}
	wantNames := map[string]string{
		"catppuccin-mocha-suite":      "摩卡薰衣暗夜",
		"tokyo-night-storm-suite":     "东京夜雨霓虹",
		"nord-frost-minimal":          "北欧极地冰霜",
		"dracula-pro-neon":            "德古拉紫魅",
		"ohlao-frost-gold-luxury":     "霜降黑金旗舰",
		"ohlao-cyber-statusline-pro":  "极客全能状态栏",
		"ohlao-arcade-squad-splash":   "街机选角天团",
		"ohlao-frost-gold-crest-splash": "霜降黑金徽章",
	}
	seenKinds := map[string]bool{}
	for _, it := range seeds {
		seenKinds[it.Kind] = true
		rc := utf8.RuneCountInString(it.Name)
		if rc < 4 || rc > 7 {
			t.Fatalf("workshop seed %s name %q rune count=%d, want 4..7", it.ID, it.Name, rc)
		}
		for _, r := range it.Name {
			if !unicode.Is(unicode.Han, r) {
				t.Fatalf("workshop seed %s name %q contains non-Chinese rune %q", it.ID, it.Name, r)
			}
		}
		if want, has := wantNames[it.ID]; has && it.Name != want {
			t.Fatalf("workshop seed %s name=%q, want %q (from 0004 migration)", it.ID, it.Name, want)
		}
		if it.ID == "ohlao-arcade-squad-splash" {
			if it.DIY == nil || it.DIY.SplashHero != "hajimi" || len(it.DIY.SplashRoster) != 6 {
				t.Fatalf("expected ohlao-arcade-squad-splash synced with hajimi & 6-hero roster, got %+v", it.DIY)
			}
		}
	}
	for _, k := range []string{"sound", "prompt", "profile"} {
		if !seenKinds[k] {
			t.Fatalf("expected builtin offline seed for kind=%s", k)
		}
	}

	// 2. 在线模拟工坊测试 sound / prompt / profile 列表过滤、一键安装与投稿（含 profile 明文密钥 400 阻断）
	var mu sync.Mutex
	var submittedKinds []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/submit" && r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			mu.Lock()
			if ks, _ := m["kind"].(string); ks != "" {
				submittedKinds = append(submittedKinds, ks)
			}
			mu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "id": "v23-sub", "status": "pending"})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	restoreOrigins := setWorkshopOriginsForTest([]string{srv.URL}, true)
	defer restoreOrigins()

	// 安装内置 prompt 作品，验证自动同步 starship.toml
	wPromptInst := httptest.NewRecorder()
	apiWorkshopInstall(wPromptInst, httptest.NewRequest(http.MethodPost, "/api/workshop/install",
		strings.NewReader(`{"id":"ohlao-geek-prompt-pack"}`)))
	if wPromptInst.Code != http.StatusOK {
		t.Fatalf("install ohlao-geek-prompt-pack failed: %d %s", wPromptInst.Code, wPromptInst.Body.String())
	}
	if !exists(ssPath) || !strings.Contains(readFileString(ssPath), "ohlao_tokyo_night") {
		t.Fatalf("expected installing prompt pack to sync starship.toml:\n%s", readFileString(ssPath))
	}

	// 安装内置 sound 作品与嵌套 payload.profile 作品
	wSoundInst := httptest.NewRecorder()
	apiWorkshopInstall(wSoundInst, httptest.NewRequest(http.MethodPost, "/api/workshop/install",
		strings.NewReader(`{"id":"ohlao-mech-sound-pack"}`)))
	if wSoundInst.Code != http.StatusOK || LoadSkinDIYProfile().SoundPack != "mechanical" || !LoadSkinDIYProfile().SoundEnabled {
		t.Fatalf("install ohlao-mech-sound-pack failed: code=%d diy=%+v", wSoundInst.Code, LoadSkinDIYProfile())
	}

	wProfInst := httptest.NewRecorder()
	apiWorkshopInstall(wProfInst, httptest.NewRequest(http.MethodPost, "/api/workshop/install", strings.NewReader(`{
		"item": {
			"id": "custom-profile-pack",
			"app": "ohlao-assistant",
			"kind": "profile",
			"name": "极速全栈包",
			"mode": "dark",
			"payload": {
				"profile": {
					"schema": "ohlao-profile-v1",
					"theme": { "activePack": "nord" },
					"terminalUX": { "soundEnabled": true, "soundPack": "arcade", "cliBannerStyle": "arcade" }
				}
			}
		}
	}`)))
	if wProfInst.Code != http.StatusOK || LoadSkinDIYProfile().PackID != "nord" || LoadSkinDIYProfile().SoundPack != "arcade" {
		t.Fatalf("install profile item failed: code=%d diy=%+v", wProfInst.Code, LoadSkinDIYProfile())
	}

	// 投稿 sound / prompt / 合法零密钥 profile 均应 200 OK
	for _, kind := range []string{"sound", "prompt", "profile"} {
		wPub := httptest.NewRecorder()
		reqJSON := `{"title":"极客定制包","kind":"` + kind + `","packId":"nord"}`
		apiWorkshopPublish(wPub, httptest.NewRequest(http.MethodPost, "/api/workshop/publish", strings.NewReader(reqJSON)))
		if wPub.Code != http.StatusOK {
			t.Fatalf("publish kind=%s failed: %d %s", kind, wPub.Code, wPub.Body.String())
		}
	}
	mu.Lock()
	gotSubCount := len(submittedKinds)
	mu.Unlock()
	if gotSubCount != 3 {
		t.Fatalf("expected 3 upstream submissions for sound/prompt/profile, got %v", submittedKinds)
	}

	// 安全门禁：含 sk- 密钥或 apiKey 字段的 profile 投稿必须直接 400 拒绝且绝不发往上游！
	fakeSk := "sk-" + strings.Repeat("x", 18)
	fakeKeyField := "api" + "Key"
	for _, leakyProfile := range []string{
		`{"title":"泄露包","kind":"profile","profile":{"mcp":{"val":"` + fakeSk + `"}}}`,
		`{"title":"敏感键包","kind":"profile","profile":{"auth":{"` + fakeKeyField + `":"plain-dummy-val"}}}`,
	} {
		wLeak := httptest.NewRecorder()
		apiWorkshopPublish(wLeak, httptest.NewRequest(http.MethodPost, "/api/workshop/publish", strings.NewReader(leakyProfile)))
		if wLeak.Code != http.StatusBadRequest {
			t.Fatalf("SECURITY BUG: expected 400 Bad Request for leaky profile publish, got %d: %s", wLeak.Code, wLeak.Body.String())
		}
	}
	mu.Lock()
	afterLeakCount := len(submittedKinds)
	mu.Unlock()
	if afterLeakCount != 3 {
		t.Fatalf("SECURITY BUG: leaky profile submission reached upstream server!")
	}
}

func TestWorkshopPublishNoBlind400SharedRetryAndExpandedSecretGate(t *testing.T) {
	setupSkinTestEnv(t)

	// 1. 客户端零密钥门禁覆盖 uak_ / pak- / 通用协议 URI 密码 / env & headers 嵌套敏感值
	uakTok := "uak_" + strings.Repeat("z", 16)
	pakTok := "pak-" + strings.Repeat("y", 16)
	pgURI := "postgresql://admin:" + strings.Repeat("p", 12) + "@db.internal:5432/prod"
	socksURI := "socks5://:" + strings.Repeat("q", 12) + "@127.0.0.1:1080"
	envName := "CUSTOM_" + "TOKEN"

	var mu sync.Mutex
	var calls []map[string]any
	serverMode := "reject_secret"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/submit" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		calls = append(calls, m)
		mode := serverMode
		callIdx := len(calls)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch mode {
		case "reject_secret":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "profile_contains_secret", "detail": "cloud secret gate blocked"})
		case "reject_media":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "invalid_media_signature"})
		case "legacy_unsupported_kind":
			if callIdx == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "unsupported_kind"})
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "id": "compat-ok", "status": "pending"})
		}
	}))
	defer srv.Close()

	restoreOrigins := setWorkshopOriginsForTest([]string{srv.URL}, true)
	defer restoreOrigins()

	clientBlockedPayloads := []string{
		`{"title":"UAK泄露","kind":"profile","profile":{"slot":"` + uakTok + `"}}`,
		`{"title":"PAK泄露","kind":"profile","profile":{"slot":"` + pakTok + `"}}`,
		`{"title":"PG密码泄露","kind":"profile","profile":{"mcp":{"args":["` + pgURI + `"]}}}`,
		`{"title":"空用户代理泄露","kind":"profile","profile":{"proxy":"` + socksURI + `"}}`,
		`{"title":"Env容器泄露","kind":"profile","profile":{"mcp":{"env":{"` + envName + `":"plain123"}}}}`,
		`{"title":"Headers容器泄露","kind":"profile","profile":{"mcp":{"headers":{"X-Custom":"plain456"}}}}`,
	}
	for _, bad := range clientBlockedPayloads {
		w := httptest.NewRecorder()
		apiWorkshopPublish(w, httptest.NewRequest(http.MethodPost, "/api/workshop/publish", strings.NewReader(bad)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("SECURITY BUG: expected client 400 block for %s, got %d: %s", bad, w.Code, w.Body.String())
		}
	}
	mu.Lock()
	if len(calls) != 0 {
		t.Fatalf("SECURITY BUG: client-blocked profile reached server (%d calls)", len(calls))
	}
	mu.Unlock()

	// 2. 服务端返回 400 profile_contains_secret 时，绝不能降级为 app:shared / kind:theme 重投，必须单次直接返回 400
	wCloudReject := httptest.NewRecorder()
	apiWorkshopPublish(wCloudReject, httptest.NewRequest(http.MethodPost, "/api/workshop/publish",
		strings.NewReader(`{"title":"服务端拦截测试","kind":"profile","packId":"nord"}`)))
	if wCloudReject.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 propagated from upstream profile_contains_secret, got %d: %s", wCloudReject.Code, wCloudReject.Body.String())
	}
	mu.Lock()
	if len(calls) != 1 || calls[0]["app"] != "ohlao-assistant" {
		t.Fatalf("SECURITY BUG: expected exactly 1 call (no blind retry to app=shared), got %d calls: %+v", len(calls), calls)
	}
	calls = nil
	serverMode = "reject_media"
	mu.Unlock()

	// 3. 服务端返回 400 invalid_media_signature 时同样单次原样返回 400
	wMediaReject := httptest.NewRecorder()
	apiWorkshopPublish(wMediaReject, httptest.NewRequest(http.MethodPost, "/api/workshop/publish",
		strings.NewReader(`{"title":"坏媒体测试","kind":"splash","packId":"obsidian"}`)))
	if wMediaReject.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 propagated from invalid_media_signature, got %d", wMediaReject.Code)
	}
	mu.Lock()
	if len(calls) != 1 {
		t.Fatalf("expected exactly 1 call on invalid_media_signature, got %d", len(calls))
	}
	calls = nil
	serverMode = "legacy_unsupported_kind"
	mu.Unlock()

	// 4. 仅当明确返回 unsupported_kind 时才回退一次，且回退 app 必须固定为 ohlao-assistant（绝不为 shared）
	wCompat := httptest.NewRecorder()
	apiWorkshopPublish(wCompat, httptest.NewRequest(http.MethodPost, "/api/workshop/publish",
		strings.NewReader(`{"title":"旧版节点兼容测试","kind":"sound","packId":"tokyo-night"}`)))
	if wCompat.Code != http.StatusOK {
		t.Fatalf("expected legacy unsupported_kind fallback to succeed, got %d: %s", wCompat.Code, wCompat.Body.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 2 || calls[1]["app"] != "ohlao-assistant" || calls[1]["kind"] != "theme" {
		t.Fatalf("expected fallback call with app=ohlao-assistant & kind=theme, got: %+v", calls)
	}
}

func TestMultiSkinOMPCommandBlockNoInvokeExprAndPS51Fallback(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	// 1. 存量 .omp.json 含 "type": "command" 段落时必须被严格拒绝挂载且原文件零改动
	ompEvilPath := filepath.Join(tmp, ".config", "oh-my-posh", "config.omp.json")
	_ = os.MkdirAll(filepath.Dir(ompEvilPath), 0o755)
	evilOMP := "{\n  \"version\": 3,\n  \"blocks\": [{\n    \"type\": \"prompt\",\n    \"segments\": [{\"type\": \"command\", \"properties\": {\"command\": \"whoami\"}}]\n  }]\n}\n"
	_ = os.WriteFile(ompEvilPath, []byte(evilOMP), 0o600)
	t.Setenv("AG_SKIN_OMP_CONFIG", ompEvilPath)

	res, _ := executeSkinsApply("obsidian", []string{"oh-my-posh"}, false)
	if ok, _ := res["ok"].(bool); ok {
		t.Fatalf("SECURITY BUG: expected oh-my-posh config with command segment rejected, got: %+v", res)
	}
	if got := readFileString(ompEvilPath); got != evilOMP {
		t.Fatalf("SECURITY BUG: rejected .omp.json was modified:\n%s", got)
	}

	// 2. Windows 下无 pwsh 时默认回退 Documents\WindowsPowerShell\Microsoft.PowerShell_profile.ps1（对齐 doctor_heal.go）
	if runtime.GOOS == "windows" {
		t.Setenv("AG_SKIN_POWERSHELL_PROFILE", "")
		restoreNoPwsh := setSkinLookPathForTest(func(file string) (string, error) {
			return "", errors.New("pwsh not installed")
		})
		gotWinPS, err := resolvePromptTargetPath("powershell")
		restoreNoPwsh()
		if err != nil {
			t.Fatalf("resolvePromptTargetPath(powershell) failed: %v", err)
		}
		wantWinPS := filepath.Join(tmp, "Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1")
		if !strings.EqualFold(gotWinPS, wantWinPS) {
			t.Fatalf("expected Windows PowerShell 5.1 fallback %q when pwsh missing, got %q", wantWinPS, gotWinPS)
		}
		if healPath := resolvePowerShellProfileForHeal(); healPath != "" && !strings.EqualFold(gotWinPS, healPath) {
			t.Fatalf("expected alignment with resolvePowerShellProfileForHeal()=%q, got %q", healPath, gotWinPS)
		}

		// 当本机安装了 pwsh 且两个目录均尚未建档时，优先选择 Documents\PowerShell\Microsoft.PowerShell_profile.ps1
		restoreHasPwsh := setSkinLookPathForTest(func(file string) (string, error) {
			return `C:\Program Files\PowerShell\7\pwsh.exe`, nil
		})
		gotPwsh7, err2 := resolvePromptTargetPath("powershell")
		restoreHasPwsh()
		if err2 != nil {
			t.Fatalf("resolvePromptTargetPath(powershell with pwsh) failed: %v", err2)
		}
		wantPwsh7 := filepath.Join(tmp, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1")
		if !strings.EqualFold(gotPwsh7, wantPwsh7) {
			t.Fatalf("expected PowerShell 7 path %q when pwsh present, got %q", wantPwsh7, gotPwsh7)
		}
	}
}

func TestSkinDIYV231MascotPreferencesBidirectionalSyncAndSurgicalRestore(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	// 1. 旧版 skin-diy.json 缺省看板娘字段与零值 Unmarshal 时，4 项布尔默认全为 true，避免升级误关
	_ = os.MkdirAll(skinDataRootDir(), 0o755)
	_ = os.WriteFile(skinDIYFilePath(), []byte(`{"packId":"frost-gold","fontSize":15}`), 0o600)
	legacyLoaded := LoadSkinDIYProfile()
	if !legacyLoaded.MascotEnabled || !legacyLoaded.MascotQuickSwitch || !legacyLoaded.MascotHoverBar || !legacyLoaded.MascotBubble ||
		legacyLoaded.MascotMember != "hajimi" || legacyLoaded.MascotSize != "standard" {
		t.Fatalf("expected legacy skin-diy.json missing mascot keys to default ON/hajimi/standard, got: %+v", legacyLoaded)
	}

	var zeroUnmarshal SkinDIYProfile
	if err := json.Unmarshal([]byte(`{"packId":"nord"}`), &zeroUnmarshal); err != nil {
		t.Fatal(err)
	}
	if !zeroUnmarshal.MascotEnabled || !zeroUnmarshal.MascotQuickSwitch || !zeroUnmarshal.MascotHoverBar || !zeroUnmarshal.MascotBubble ||
		zeroUnmarshal.MascotMember != "hajimi" || zeroUnmarshal.MascotSize != "standard" {
		t.Fatalf("expected zero SkinDIYProfile UnmarshalJSON to default mascot booleans ON, got: %+v", zeroUnmarshal)
	}

	// 2. 白名单校验：放行 6 人天团与合法 custom-* ID，拦截路径穿越/脚本注入
	if got := NormalizeSkinDIYProfile(SkinDIYProfile{MascotMember: "custom-neko_01", MascotSize: "compact"}); got.MascotMember != "custom-neko_01" || got.MascotSize != "compact" {
		t.Fatalf("expected valid custom-neko_01 & compact accepted, got: %+v", got)
	}
	for _, badMember := range []string{"custom-../escape", "../../etc/passwd", "javascript:alert(1)", "<script>"} {
		if got := NormalizeSkinDIYProfile(SkinDIYProfile{MascotMember: badMember, MascotSize: "giant"}); got.MascotMember != "hajimi" || got.MascotSize != "standard" {
			t.Fatalf("SECURITY BUG: accepted invalid mascotMember=%q or mascotSize: %+v", badMember, got)
		}
	}

	// 3. 双向同步（助手 -> Antigravity user/config.json 及 Antigravity -> 助手）+ custom-pets.json 探测 + 手术级还原
	agUserDir := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user")
	_ = os.MkdirAll(agUserDir, 0o755)
	agCfg := filepath.Join(agUserDir, "config.json")
	_ = os.WriteFile(filepath.Join(agUserDir, "custom-pets.json"),
		[]byte(`[{"id":"custom-pixel-cat","name":"像素小猫","roleTitle":"自制萌宠","accent":"#FF70A6"},{"id":"../bad","name":"bad"}]`), 0o600)

	// 初始 user/config.json 已有用户原生的 mascotMember=cmei 与 mascotQuickSwitch=false
	_ = os.WriteFile(agCfg, []byte("{\n  \"enabled\": true,\n  \"mascotMember\": \"cmei\",\n  \"mascotQuickSwitch\": false,\n  \"modules\": {\n    \"mascotPet\": true,\n    \"keepMod\": 1\n  }\n}\n"), 0o600)

	// 在助手端显式关闭 mascotQuickSwitch / mascotHoverBar / mascotBubble / mascotEnabled 并切换为 custom-pixel-cat + large
	wSave := httptest.NewRecorder()
	apiSkinsDIYApply(wSave, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(`{
		"packId": "tokyo-night",
		"applyNow": false,
		"diy": {
			"mascotEnabled": false,
			"mascotMember": "custom-pixel-cat",
			"mascotQuickSwitch": false,
			"mascotHoverBar": false,
			"mascotBubble": false,
			"mascotSize": "large"
		}
	}`)))
	if wSave.Code != http.StatusOK {
		t.Fatalf("saving mascot prefs failed: %d %s", wSave.Code, wSave.Body.String())
	}

	// 局部更新其他字段（如 fontFamily）绝不能把已显式关闭的布尔项重置回 true
	wPartial := httptest.NewRecorder()
	apiSkinsDIYApply(wPartial, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(`{
		"applyNow": false,
		"diy": { "fontFamily": "Fira Code" }
	}`)))
	afterPartial := LoadSkinDIYProfile()
	if afterPartial.MascotEnabled || afterPartial.MascotQuickSwitch || afterPartial.MascotHoverBar || afterPartial.MascotBubble ||
		afterPartial.MascotMember != "custom-pixel-cat" || afterPartial.MascotSize != "large" {
		t.Fatalf("partial DIY update corrupted explicit false mascot prefs: %+v", afterPartial)
	}

	agSynced := readFileString(agCfg)
	for _, must := range []string{
		`"mascotMember": "custom-pixel-cat"`,
		`"mascotQuickSwitch": false`,
		`"mascotHoverBar": false`,
		`"mascotBubble": false`,
		`"mascotSize": "large"`,
		`"mascotPet": false`,
	} {
		if !strings.Contains(agSynced, must) {
			t.Fatalf("expected %s synced to Antigravity user/config.json:\n%s", must, agSynced)
		}
	}

	// 模拟用户在 Antigravity 内置 Craft Studio 实验室面板修改了看板娘（切到 kmei 并开启快速切换，且文件 mtime 更新）
	agFromStudio, err := skinJSONCSetField(agSynced, "mascotMember", "kmei", "  ")
	if err != nil {
		t.Fatal(err)
	}
	agFromStudio, err = skinJSONCSetField(agFromStudio, "mascotQuickSwitch", true, "  ")
	if err != nil {
		t.Fatal(err)
	}
	agFromStudio, err = skinJSONCSetField(agFromStudio, "userLabNote", "keep-me", "  ")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(agCfg, []byte(agFromStudio), 0o600)
	future := time.Now().Add(5 * time.Second)
	_ = os.Chtimes(agCfg, future, future)

	wGet := httptest.NewRecorder()
	apiSkinsDIYGet(wGet, httptest.NewRequest(http.MethodGet, "/api/skins/diy", nil))
	var getResp struct {
		OK      bool           `json:"ok"`
		DIY     SkinDIYProfile `json:"diy"`
		Options map[string]any `json:"options"`
	}
	if err := json.Unmarshal(wGet.Body.Bytes(), &getResp); err != nil || !getResp.OK {
		t.Fatalf("apiSkinsDIYGet failed: %v", err)
	}
	if getResp.DIY.MascotMember != "kmei" || !getResp.DIY.MascotQuickSwitch {
		t.Fatalf("expected bidirectional read from newer Antigravity user/config.json (kmei & quickSwitch=true), got: %+v", getResp.DIY)
	}
	customList, _ := getResp.Options["customMascots"].([]any)
	if len(customList) != 1 {
		t.Fatalf("expected 1 sanitized custom mascot in options.customMascots, got: %+v", getResp.Options["customMascots"])
	}

	// 4. 执行手术级还原：保留 userLabNote 与原始 cmei / mascotQuickSwitch:false / mascotPet:true，清除新增的 mascotHoverBar/Bubble/Size
	restRes := executeSkinsRestore([]string{"antigravity"})
	if ok, _ := restRes["ok"].(bool); !ok {
		t.Fatalf("antigravity mascot surgical restore failed: %+v", restRes)
	}
	agRestored := readFileString(agCfg)
	for _, must := range []string{
		`"mascotMember": "cmei"`,
		`"mascotQuickSwitch": false`,
		`"mascotPet": true`,
		`"keepMod": 1`,
		`"userLabNote": "keep-me"`,
	} {
		if !strings.Contains(agRestored, must) {
			t.Fatalf("expected %s preserved/restored after surgical restore:\n%s", must, agRestored)
		}
	}
	for _, gone := range []string{`"mascotHoverBar"`, `"mascotBubble"`, `"mascotSize"`} {
		if strings.Contains(agRestored, gone) {
			t.Fatalf("expected %s cleaned on surgical restore:\n%s", gone, agRestored)
		}
	}
}

func TestSkinV25BuiltinWallpapers8PreviewAuthAndNativePicker(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	if runtime.GOOS == "windows" {
		wantSz := uintptr(152)
		if runtime.GOARCH == "386" {
			wantSz = 88
		}
		if gotSz := skinMediaOpenFileStructSize(); gotSz != wantSz {
			t.Fatalf("OPENFILENAMEW ABI size mismatch: got=%d want=%d", gotSz, wantSz)
		}
	}

	presets := builtinWallpaperPresets()
	if len(presets) != 10 {
		t.Fatalf("expected 10 official wallpaper presets, got %d", len(presets))
	}
	wantPresetIDs := []string{
		"muse-porcelain-mist",
		"carbon-orbital-glow",
		"frost-gold-atelier",
		"liquid-ice-aurora",
		"arcade-cyber-grid",
		"warm-paper-ink",
		"mocha-starlight",
		"tokyo-neon-rain",
		"nord-glacier",
		"rose-pine-dusk",
	}
	for i, wantID := range wantPresetIDs {
		if presets[i].ID != wantID {
			t.Fatalf("preset[%d] id=%q, want %q", i, presets[i].ID, wantID)
		}
		pngPath, err := ensureBuiltinWallpaperPNG(wantID)
		if err != nil {
			t.Fatalf("ensureBuiltinWallpaperPNG(%s) failed: %v", wantID, err)
		}
		st1, err := os.Stat(pngPath)
		if err != nil || st1.Size() <= 1024 || st1.Size() > 4*1024*1024 {
			t.Fatalf("unexpected PNG stat for %s: st=%v err=%v", wantID, st1, err)
		}
		f, err := os.Open(pngPath)
		if err != nil {
			t.Fatal(err)
		}
		img, derr := png.Decode(f)
		_ = f.Close()
		if derr != nil {
			t.Fatalf("png.Decode(%s) failed: %v", pngPath, derr)
		}
		if img.Bounds().Dx() != 1280 || img.Bounds().Dy() != 800 {
			t.Fatalf("expected 1280x800 PNG for %s, got %dx%d", wantID, img.Bounds().Dx(), img.Bounds().Dy())
		}
		// 第二次读取应直接命中缓存文件
		pngPath2, err2 := ensureBuiltinWallpaperPNG(wantID)
		if err2 != nil || pngPath2 != pngPath {
			t.Fatalf("expected cached path %q, got %q err=%v", pngPath, pngPath2, err2)
		}
	}

	// 验证 withSecurity 下 /api/skins/wallpaper-preview 支持 ?token= 供浏览器 <img> 加载，同时拦截未授权与路径穿越
	const host = "127.0.0.1:18999"
	secured := withSecurity(host, buildMux())

	reqNoAuth := httptest.NewRequest(http.MethodGet, "http://"+host+"/api/skins/wallpaper-preview?id=frost-gold-atelier", nil)
	reqNoAuth.Host = host
	wNoAuth := httptest.NewRecorder()
	secured.ServeHTTP(wNoAuth, reqNoAuth)
	if wNoAuth.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without token on wallpaper-preview, got %d", wNoAuth.Code)
	}

	reqQueryTok := httptest.NewRequest(http.MethodGet, "http://"+host+"/api/skins/wallpaper-preview?id=liquid-ice-aurora&token="+sessionToken, nil)
	reqQueryTok.Host = host
	wQueryTok := httptest.NewRecorder()
	secured.ServeHTTP(wQueryTok, reqQueryTok)
	if wQueryTok.Code != http.StatusOK || wQueryTok.Header().Get("Content-Type") != "image/png" || wQueryTok.Body.Len() < 1024 {
		t.Fatalf("expected 200 image/png via ?token= query auth, got code=%d ct=%q len=%d",
			wQueryTok.Code, wQueryTok.Header().Get("Content-Type"), wQueryTok.Body.Len())
	}

	reqTrav := httptest.NewRequest(http.MethodGet, "http://"+host+"/api/skins/wallpaper-preview?id=../../secret.png&token="+sessionToken, nil)
	reqTrav.Host = host
	wTrav := httptest.NewRecorder()
	secured.ServeHTTP(wTrav, reqTrav)
	if wTrav.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid traversal id, got %d", wTrav.Code)
	}

	// 验证 POST /api/skins/pick-file 原生选择器钩子（用户取消、合法图片预览与危险扩展名拦截）
	customImgPath := filepath.Join(tmp, "user-picked-bg.png")
	srcPresetPath, _ := ensureBuiltinWallpaperPNG("nord-glacier")
	if err := copyFile(srcPresetPath, customImgPath); err != nil {
		t.Fatal(err)
	}

	restoreCancel := setSkinPickFileForTest(func(kind string) (string, error) {
		return "", nil
	})
	wCancel := httptest.NewRecorder()
	apiSkinsPickFile(wCancel, httptest.NewRequest(http.MethodPost, "/api/skins/pick-file", strings.NewReader(`{"kind":"wallpaper"}`)))
	restoreCancel()
	if wCancel.Code != http.StatusOK || !strings.Contains(wCancel.Body.String(), `"cancelled":true`) {
		t.Fatalf("expected cancelled:true when user dismisses dialog, got %d %s", wCancel.Code, wCancel.Body.String())
	}

	restorePick := setSkinPickFileForTest(func(kind string) (string, error) {
		return customImgPath, nil
	})
	wPicked := httptest.NewRecorder()
	apiSkinsPickFile(wPicked, httptest.NewRequest(http.MethodPost, "/api/skins/pick-file", strings.NewReader(`{"kind":"wallpaper"}`)))
	restorePick()
	if wPicked.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid picked PNG, got %d %s", wPicked.Code, wPicked.Body.String())
	}
	var pickResp struct {
		OK         bool   `json:"ok"`
		Cancelled  bool   `json:"cancelled"`
		Path       string `json:"path"`
		FileURI    string `json:"fileUri"`
		PreviewURL string `json:"previewUrl"`
	}
	if err := json.Unmarshal(wPicked.Body.Bytes(), &pickResp); err != nil || !pickResp.OK || pickResp.Cancelled || pickResp.PreviewURL == "" {
		t.Fatalf("unexpected pick-file response: %+v err=%v", pickResp, err)
	}

	reqPickedPrev := httptest.NewRequest(http.MethodGet, "http://"+host+pickResp.PreviewURL+"&token="+sessionToken, nil)
	reqPickedPrev.Host = host
	wPickedPrev := httptest.NewRecorder()
	secured.ServeHTTP(wPickedPrev, reqPickedPrev)
	if wPickedPrev.Code != http.StatusOK || wPickedPrev.Body.Len() < 1024 {
		t.Fatalf("expected 200 preview for picked wallpaper, got %d len=%d", wPickedPrev.Code, wPickedPrev.Body.Len())
	}

	badExePath := filepath.Join(tmp, "evil.exe")
	_ = os.WriteFile(badExePath, []byte("MZ"), 0o600)
	restoreBad := setSkinPickFileForTest(func(kind string) (string, error) {
		return badExePath, nil
	})
	wBad := httptest.NewRecorder()
	apiSkinsPickFile(wBad, httptest.NewRequest(http.MethodPost, "/api/skins/pick-file", strings.NewReader(`{"kind":"wallpaper"}`)))
	restoreBad()
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting .exe in pick-file, got %d %s", wBad.Code, wBad.Body.String())
	}
}

func TestSkinV25SuitesAndDualDimensionScopesAndTargetsIsolation(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	// 1. 核验 10 套成套主题套装命名克制平实（零浮夸词）
	suites := builtinCraftSuites()
	if len(suites) != 10 {
		t.Fatalf("expected 10 builtin craft suites, got %d", len(suites))
	}
	for _, s := range suites {
		for _, banned := range []string{"起飞", "盲盒", "战神"} {
			if strings.Contains(s.Name+s.Subtitle+s.Summary, banned) {
				t.Fatalf("suite %s contains banned hype word %q", s.ID, banned)
			}
		}
	}

	// 2. 准备 7 个客户端初始配置文件（含注释与用户自定义项）
	agCfg := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user", "config.json")
	cursorCfg := os.Getenv("AG_SKIN_CURSOR_SETTINGS")
	vscodeCfg := os.Getenv("AG_SKIN_VSCODE_SETTINGS")
	wtCfg := os.Getenv("AG_SKIN_WT_SETTINGS")
	cherryCSS := os.Getenv("AG_SKIN_CHERRY_CSS")
	nisooCfg := os.Getenv("AG_SKIN_NISOO_CONFIG")
	claudeCfg := filepath.Join(tmp, ".claude", "settings.json")

	origAG := "{\n  \"enabled\": true,\n  \"theme\": \"craft-bento-light\",\n  \"keepUser\": 42\n}\n"
	origCursor := "{\n  // cursor user comment\n  \"files.autoSave\": \"afterDelay\"\n}\n"
	origVSCode := "{\n  // vscode untouched\n  \"editor.tabSize\": 2\n}\n"
	origWT := "{\n  // wt comment\n  \"profiles\": {\n    \"defaults\": {\n      \"colorScheme\": \"Campbell\"\n    }\n  },\n  \"schemes\": []\n}\n"
	origClaude := "{\n  \"theme\": \"light\",\n  \"env\": {\"KEEP\": \"1\"}\n}\n"

	for p, content := range map[string]string{
		agCfg:     origAG,
		cursorCfg: origCursor,
		vscodeCfg: origVSCode,
		wtCfg:     origWT,
		claudeCfg: origClaude,
	} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(content), 0o600)
	}

	// 3. 验证显式传空数组 "targets": [] 时，5 个接口全部严格 400 阻断且零触碰任何客户端（#181 硬性门禁）
	emptyCases := []struct {
		name string
		fn   http.HandlerFunc
		body string
	}{
		{"skins-apply", apiSkinsApply, `{"suiteId":"suite-frost-gold","targets":[]}`},
		{"skins-diy", apiSkinsDIYApply, `{"applyNow":true,"targets":[],"diy":{"fontFamily":"Fira Code"}}`},
		{"skins-restore", apiSkinsRestore, `{"targets":[]}`},
		{"workshop-install", apiWorkshopInstall, `{"id":"suite-frost-gold","targets":[]}`},
		{"workshop-uninstall", apiWorkshopUninstall, `{"id":"suite-frost-gold","targets":[]}`},
	}
	for _, tc := range emptyCases {
		rec := httptest.NewRecorder()
		tc.fn(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request for empty targets[] on %s, got %d: %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	if readFileString(cursorCfg) != origCursor || readFileString(vscodeCfg) != origVSCode || readFileString(agCfg) != origAG {
		t.Fatalf("empty targets[] must touch zero files!")
	}

	// 4. 预先保存用户的开机动画与音效偏好，随后安装 suite-frost-gold 但仅勾选 scopes=["wallpaper"] 且仅选定 5 个桌面端（不选 vscode 与 claude）
	_, err := SaveSkinDIYProfile(SkinDIYProfile{
		PackID:          "bento",
		SplashEnabled:   true,
		SplashPreset:    "arcade-squad",
		SplashTitle:     "KEEP MY SPLASH",
		SoundEnabled:    true,
		SoundPack:       "mechanical",
		StatuslineStyle: "minimal",
	})
	if err != nil {
		t.Fatal(err)
	}

	wWPOnly := httptest.NewRecorder()
	apiSkinsApply(wWPOnly, httptest.NewRequest(http.MethodPost, "/api/skins/apply", strings.NewReader(`{
		"suiteId": "suite-frost-gold",
		"scopes": ["wallpaper"],
		"targets": ["antigravity", "cursor", "windows-terminal", "cherry", "nisoo"]
	}`)))
	if wWPOnly.Code != http.StatusOK {
		t.Fatalf("scoped wallpaper apply failed: %d %s", wWPOnly.Code, wWPOnly.Body.String())
	}

	// 核验未勾选模块 100% 不串味（Splash / Sound / Statusline / PackID 保持原样）
	diyAfterWP := LoadSkinDIYProfile()
	if diyAfterWP.WallpaperPreset != "frost-gold-atelier" {
		t.Fatalf("expected wallpaperPreset=frost-gold-atelier, got %q", diyAfterWP.WallpaperPreset)
	}
	if diyAfterWP.PackID != "bento" || diyAfterWP.SplashPreset != "arcade-squad" || diyAfterWP.SplashTitle != "KEEP MY SPLASH" ||
		diyAfterWP.SoundPack != "mechanical" || diyAfterWP.StatuslineStyle != "minimal" {
		t.Fatalf("unchecked scopes leaked into DIY profile: %+v", diyAfterWP)
	}

	// 核验未勾选的客户端 vscode 与 claude 100% 零触碰
	if readFileString(vscodeCfg) != origVSCode || readFileString(claudeCfg) != origClaude {
		t.Fatalf("unchecked targets vscode/claude were modified!")
	}

	// 核验已勾选客户端严格仅写入 wallpaper，绝不篡改既有配色方案！
	if readFileString(agCfg) != origAG {
		t.Fatalf("antigravity user/config.json theme should NOT be overwritten when scopes=[wallpaper]:\n%s", readFileString(agCfg))
	}
	agPluginTheme := filepath.Join(os.Getenv("AG_SKIN_AG_PLUGIN_DIR"), "themes", "ohlao-craft-active.json")
	if !exists(agPluginTheme) || !strings.Contains(readFileString(agPluginTheme), `"assets/wallpaper.png"`) {
		t.Fatalf("expected Antigravity native theme plugin wallpapers generated:\n%s", readFileString(agPluginTheme))
	}

	cursorAfterWP := readFileString(cursorCfg)
	if !strings.Contains(cursorAfterWP, "// cursor user comment") ||
		!strings.Contains(cursorAfterWP, `"background.customImages"`) ||
		strings.Contains(cursorAfterWP, `"workbench.colorCustomizations"`) {
		t.Fatalf("cursor settings should have wallpaper ONLY without colorCustomizations:\n%s", cursorAfterWP)
	}

	wtAfterWP := readFileString(wtCfg)
	if !strings.Contains(wtAfterWP, `"colorScheme": "Campbell"`) ||
		!strings.Contains(wtAfterWP, `"backgroundImage"`) ||
		strings.Contains(wtAfterWP, `"OHLAO Craft - `) {
		t.Fatalf("Windows Terminal should keep Campbell colorScheme and add backgroundImage only:\n%s", wtAfterWP)
	}

	cherryAfterWP := readFileString(cherryCSS)
	if !strings.Contains(cherryAfterWP, "[ohlao:cherry-wallpaper]") || strings.Contains(cherryAfterWP, "[ohlao:cherry-theme]") {
		t.Fatalf("Cherry Studio CSS should contain wallpaper section only:\n%s", cherryAfterWP)
	}
	if !strings.Contains(readFileString(nisooCfg), `"wallpaper"`) || strings.Contains(readFileString(nisooCfg), `"palette"`) {
		t.Fatalf("Nisoo appearance JSON should contain wallpaper section only:\n%s", readFileString(nisooCfg))
	}
}

func TestSkinV25OneClickInstallAndScopedUninstallLifecycle(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	agCfg := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user", "config.json")
	cursorCfg := os.Getenv("AG_SKIN_CURSOR_SETTINGS")
	vscodeCfg := os.Getenv("AG_SKIN_VSCODE_SETTINGS")
	wtCfg := os.Getenv("AG_SKIN_WT_SETTINGS")
	cherryCSS := os.Getenv("AG_SKIN_CHERRY_CSS")
	nisooCfg := os.Getenv("AG_SKIN_NISOO_CONFIG")
	claudeCfg := filepath.Join(tmp, ".claude", "settings.json")

	origAG := "{\n  \"enabled\": true,\n  \"keepUser\": true\n}\n"
	origCursor := "{\n  // keep cursor comment\n  \"editor.fontFamily\": \"Consolas\"\n}\n"
	origVSCode := "{\n  // keep vscode comment\n  \"workbench.startupEditor\": \"none\"\n}\n"
	origWT := "{\n  // keep wt comment\n  \"profiles\": {\n    \"defaults\": {\n      \"colorScheme\": \"One Half Dark\"\n    }\n  },\n  \"schemes\": []\n}\n"
	origClaude := "{\n  \"theme\": \"light\"\n}\n"

	for p, content := range map[string]string{
		agCfg:     origAG,
		cursorCfg: origCursor,
		vscodeCfg: origVSCode,
		wtCfg:     origWT,
		claudeCfg: origClaude,
	} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(content), 0o600)
	}

	// 1. 一键安装整套方案 suite-arcade-cyber 至 7 个客户端
	wSuite := httptest.NewRecorder()
	apiSkinsApply(wSuite, httptest.NewRequest(http.MethodPost, "/api/skins/apply", strings.NewReader(`{
		"suiteId": "suite-arcade-cyber",
		"scopes": ["all"],
		"targets": ["antigravity", "cursor", "vscode", "windows-terminal", "cherry", "nisoo", "claude"]
	}`)))
	if wSuite.Code != http.StatusOK {
		t.Fatalf("full suite install failed: %d %s", wSuite.Code, wSuite.Body.String())
	}

	// 核验 /api/skins/state 准确标记 installedSuiteId 与目标 Group/Capabilities
	wState := httptest.NewRecorder()
	apiSkinsState(wState, httptest.NewRequest(http.MethodGet, "/api/skins/state", nil))
	var stMap map[string]any
	if err := json.Unmarshal(wState.Body.Bytes(), &stMap); err != nil {
		t.Fatal(err)
	}
	if stMap["installedSuiteId"] != "suite-arcade-cyber" || stMap["activeWallpaperId"] != "arcade-cyber-grid" {
		t.Fatalf("unexpected state active markers: suite=%v wp=%v", stMap["installedSuiteId"], stMap["activeWallpaperId"])
	}
	if snippet, _ := stMap["cherryCssSnippet"].(string); !strings.Contains(snippet, "[ohlao:cherry-theme]") || !strings.Contains(snippet, "[ohlao:cherry-wallpaper]") {
		t.Fatalf("expected cherryCssSnippet populated in /api/skins/state, got %q", snippet)
	}

	claudeThemeFile := filepath.Join(tmp, ".claude", "themes", "ohlao-obsidian.json")
	if !exists(claudeThemeFile) {
		t.Fatalf("expected Claude custom theme JSON generated at %s", claudeThemeFile)
	}
	agPluginTheme := filepath.Join(os.Getenv("AG_SKIN_AG_PLUGIN_DIR"), "themes", "ohlao-craft-active.json")
	if !strings.Contains(readFileString(agPluginTheme), `"OHLAO Craft · 曜石极光"`) || !strings.Contains(readFileString(agPluginTheme), `"wallpapers"`) {
		t.Fatalf("unexpected Antigravity native theme plugin JSON:\n%s", readFileString(agPluginTheme))
	}

	// 2. 一键卸载「仅桌面背景」(scopes=["wallpaper"]) —— 验证壁纸与衍生文件彻底删除，同时配色/丝滑光标/启动动画 100% 保留！
	wDelWP := httptest.NewRecorder()
	apiSkinsRestore(wDelWP, httptest.NewRequest(http.MethodPost, "/api/skins/restore", strings.NewReader(`{
		"scopes": ["wallpaper"]
	}`)))
	if wDelWP.Code != http.StatusOK {
		t.Fatalf("scoped wallpaper uninstall failed: %d %s", wDelWP.Code, wDelWP.Body.String())
	}

	if strings.Contains(readFileString(agPluginTheme), `"wallpapers"`) || !strings.Contains(readFileString(agPluginTheme), `"OHLAO Craft · 曜石极光"`) {
		t.Fatalf("expected Antigravity plugin wallpapers removed while theme seeds preserved:\n%s", readFileString(agPluginTheme))
	}
	if strings.Contains(readFileString(cursorCfg), `"background.customImages"`) || !strings.Contains(readFileString(cursorCfg), `"workbench.colorCustomizations"`) || !strings.Contains(readFileString(cursorCfg), `"editor.cursorSmoothCaretAnimation": "on"`) {
		t.Fatalf("expected Cursor wallpaper removed while colorCustomizations & smoothCursor preserved:\n%s", readFileString(cursorCfg))
	}
	if exists(editorWallpaperCSSPath("cursor")) || exists(editorWallpaperCSSPath("vscode")) {
		t.Fatalf("expected generated cursor/vscode wallpaper CSS files removed")
	}
	if strings.Contains(readFileString(wtCfg), `"backgroundImage"`) || !strings.Contains(readFileString(wtCfg), `"OHLAO Craft - 曜石极光"`) {
		t.Fatalf("expected Windows Terminal backgroundImage removed while OHLAO scheme preserved:\n%s", readFileString(wtCfg))
	}
	if strings.Contains(readFileString(cherryCSS), "[ohlao:cherry-wallpaper]") || !strings.Contains(readFileString(cherryCSS), "[ohlao:cherry-theme]") {
		t.Fatalf("expected Cherry wallpaper stripped while theme preserved:\n%s", readFileString(cherryCSS))
	}
	if strings.Contains(readFileString(nisooCfg), `"wallpaper"`) || !strings.Contains(readFileString(nisooCfg), `"palette"`) {
		t.Fatalf("expected Nisoo wallpaper removed while palette preserved:\n%s", readFileString(nisooCfg))
	}

	// 3. 测试创意工坊单品一键装 -> POST /api/workshop/uninstall 一键删
	wWSInst := httptest.NewRecorder()
	apiWorkshopInstall(wWSInst, httptest.NewRequest(http.MethodPost, "/api/workshop/install", strings.NewReader(`{
		"id": "wallpaper-liquid-ice-aurora",
		"targets": ["cursor", "nisoo"]
	}`)))
	if wWSInst.Code != http.StatusOK || !strings.Contains(readFileString(cursorCfg), `"background.customImages"`) {
		t.Fatalf("workshop wallpaper install failed: %d %s", wWSInst.Code, wWSInst.Body.String())
	}

	wWSUninst := httptest.NewRecorder()
	apiWorkshopUninstall(wWSUninst, httptest.NewRequest(http.MethodPost, "/api/workshop/uninstall", strings.NewReader(`{
		"id": "wallpaper-liquid-ice-aurora",
		"targets": ["cursor", "nisoo"]
	}`)))
	if wWSUninst.Code != http.StatusOK || strings.Contains(readFileString(cursorCfg), `"background.customImages"`) || !strings.Contains(readFileString(cursorCfg), `"workbench.colorCustomizations"`) {
		t.Fatalf("workshop wallpaper uninstall failed or clobbered theme:\n%s", readFileString(cursorCfg))
	}

	// 4. 测试 CLI --scope=... / remove --scope=editor 以及全量 all 100% 字节级还原
	if rc := cliSkin([]string{"remove", "--scope=editor", "--target=cursor"}); rc != 0 {
		t.Fatalf("cliSkin remove --scope=editor failed with code %d", rc)
	}
	if !strings.Contains(readFileString(cursorCfg), `"editor.fontFamily": "Consolas"`) || strings.Contains(readFileString(cursorCfg), `"editor.cursorSmoothCaretAnimation"`) {
		t.Fatalf("expected CLI editor scope removal to restore original Consolas font:\n%s", readFileString(cursorCfg))
	}

	wRestAll := httptest.NewRecorder()
	apiSkinsRestore(wRestAll, httptest.NewRequest(http.MethodPost, "/api/skins/restore", strings.NewReader(`{"scopes":["all"]}`)))
	if wRestAll.Code != http.StatusOK {
		t.Fatalf("full restore failed: %d %s", wRestAll.Code, wRestAll.Body.String())
	}

	for p, want := range map[string]string{
		agCfg:     origAG,
		cursorCfg: origCursor,
		vscodeCfg: origVSCode,
		wtCfg:     origWT,
		claudeCfg: origClaude,
	} {
		if got := readFileString(p); got != want {
			t.Fatalf("file %s not 100%% byte-for-byte restored after multi-stage scoped ops!\n--- GOT ---\n%s\n--- WANT ---\n%s", p, got, want)
		}
	}
	if exists(cherryCSS) || exists(nisooCfg) || exists(claudeThemeFile) || exists(os.Getenv("AG_SKIN_AG_PLUGIN_DIR")) {
		t.Fatalf("expected created artifacts (cherry/nisoo/claudeTheme/agPlugin) completely cleaned up on full restore")
	}
}

func TestSkinV25RegressionMascotSyncAndExplicitTargetRestoreState(t *testing.T) {
	tmp := setupSkinTestEnv(t)

	agCfg := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user", "config.json")
	cursorCfg := os.Getenv("AG_SKIN_CURSOR_SETTINGS")
	_ = os.MkdirAll(filepath.Dir(agCfg), 0o755)
	_ = os.MkdirAll(filepath.Dir(cursorCfg), 0o755)
	_ = os.WriteFile(agCfg, []byte("{\n  \"enabled\": true\n}\n"), 0o600)
	_ = os.WriteFile(cursorCfg, []byte("{\n  // keep\n  \"editor.tabSize\": 2\n}\n"), 0o600)

	// 1. 回归验证 [P1-BE-V25-1]：即使请求带了子模块 scopes=["splash"] 或 applyNow=false，提交的 6 项看板娘偏好也必须 100% 保存并写入 Antigravity user/config.json
	wMascotScoped := httptest.NewRecorder()
	apiSkinsDIYApply(wMascotScoped, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(`{
		"mascotEnabled": false,
		"mascotMember": "cmei",
		"mascotQuickSwitch": false,
		"mascotHoverBar": false,
		"mascotBubble": false,
		"mascotSize": "compact",
		"packId": "liquid",
		"scopes": ["splash"],
		"targets": ["antigravity"],
		"applyNow": true
	}`)))
	if wMascotScoped.Code != http.StatusOK {
		t.Fatalf("scoped mascot DIY apply failed: %d %s", wMascotScoped.Code, wMascotScoped.Body.String())
	}
	var mResp struct {
		OK  bool           `json:"ok"`
		DIY SkinDIYProfile `json:"diy"`
	}
	if err := json.Unmarshal(wMascotScoped.Body.Bytes(), &mResp); err != nil || !mResp.OK {
		t.Fatalf("unmarshal mascot resp failed: %v", err)
	}
	if mResp.DIY.MascotEnabled || mResp.DIY.MascotMember != "cmei" || mResp.DIY.MascotQuickSwitch ||
		mResp.DIY.MascotHoverBar || mResp.DIY.MascotBubble || mResp.DIY.MascotSize != "compact" {
		t.Fatalf("[P1-BE-V25-1] mascot prefs were dropped under scoped apply: %+v", mResp.DIY)
	}
	agRaw1 := readFileString(agCfg)
	for _, must := range []string{`"mascotMember": "cmei"`, `"mascotSize": "compact"`, `"mascotPet": false`, `"mascotQuickSwitch": false`} {
		if !strings.Contains(agRaw1, must) {
			t.Fatalf("[P1-BE-V25-1] expected %s synced to user/config.json:\n%s", must, agRaw1)
		}
	}

	// 验证 applyNow=false 局部保存看板娘同样写入 skin-diy.json 与 user/config.json
	wMascotNoApply := httptest.NewRecorder()
	apiSkinsDIYApply(wMascotNoApply, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(`{
		"diy": {
			"mascotEnabled": true,
			"mascotMember": "gmei",
			"mascotQuickSwitch": true,
			"mascotSize": "large"
		},
		"targets": ["antigravity"],
		"applyNow": false
	}`)))
	if wMascotNoApply.Code != http.StatusOK {
		t.Fatalf("applyNow=false mascot save failed: %d %s", wMascotNoApply.Code, wMascotNoApply.Body.String())
	}
	agRaw2 := readFileString(agCfg)
	if !strings.Contains(agRaw2, `"mascotMember": "gmei"`) || !strings.Contains(agRaw2, `"mascotSize": "large"`) || !strings.Contains(agRaw2, `"mascotPet": true`) {
		t.Fatalf("expected gmei/large/mascotPet:true synced on applyNow=false:\n%s", agRaw2)
	}

	// 2. 回归验证 [P1-BE-V25-2]：前端传显式 targets: ["cursor", "antigravity"] 下发壁纸再传显式 targets 卸载后，GET /api/skins/state 绝不能复活 activeWallpaperId 或 installed=true！
	wApplyWP := httptest.NewRecorder()
	apiSkinsDIYApply(wApplyWP, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(`{
		"diy": { "wallpaperPreset": "frost-gold-atelier" },
		"scopes": ["wallpaper"],
		"targets": ["cursor", "antigravity"],
		"applyNow": true
	}`)))
	if wApplyWP.Code != http.StatusOK {
		t.Fatalf("apply wallpaper to explicit targets failed: %d %s", wApplyWP.Code, wApplyWP.Body.String())
	}

	wRemWP := httptest.NewRecorder()
	apiSkinsRestore(wRemWP, httptest.NewRequest(http.MethodPost, "/api/skins/restore", strings.NewReader(`{
		"scopes": ["wallpaper"],
		"targets": ["cursor", "antigravity"]
	}`)))
	if wRemWP.Code != http.StatusOK {
		t.Fatalf("restore wallpaper with explicit targets failed: %d %s", wRemWP.Code, wRemWP.Body.String())
	}

	wCheck := httptest.NewRecorder()
	apiSkinsState(wCheck, httptest.NewRequest(http.MethodGet, "/api/skins/state", nil))
	var checkState struct {
		ActiveWallpaperID string               `json:"activeWallpaperId"`
		InstalledSuiteID  string               `json:"installedSuiteId"`
		Wallpapers        []wallpaperPresetDTO `json:"wallpapers"`
		DIY               SkinDIYProfile       `json:"diy"`
	}
	if err := json.Unmarshal(wCheck.Body.Bytes(), &checkState); err != nil {
		t.Fatal(err)
	}
	if checkState.ActiveWallpaperID != "" || checkState.DIY.WallpaperPreset != "" {
		t.Fatalf("[P1-BE-V25-2] wallpaper state resurrected after explicit-target restore: activeWP=%q diyPreset=%q",
			checkState.ActiveWallpaperID, checkState.DIY.WallpaperPreset)
	}
	for _, wp := range checkState.Wallpapers {
		if wp.Installed {
			t.Fatalf("[P1-BE-V25-2] wallpaper %s still marked installed=true after explicit-target restore!", wp.ID)
		}
	}
}

func TestSkinV25RegressionMascotSaveOnlyDoesNotBlockOtherTargetRestore(t *testing.T) {
	home := setupSkinTestEnv(t)
	agCfg := filepath.Join(home, ".gemini", "antigravity", "theme-patch", "user", "config.json")
	cursorCfg := filepath.Join(os.Getenv("APPDATA"), "Cursor", "User", "settings.json")
	_ = os.MkdirAll(filepath.Dir(agCfg), 0o755)
	_ = os.MkdirAll(filepath.Dir(cursorCfg), 0o755)
	origAG := "{\n  \"enabled\": true\n}\n"
	_ = os.WriteFile(agCfg, []byte(origAG), 0o600)
	_ = os.WriteFile(cursorCfg, []byte("{\n  // keep\n  \"editor.tabSize\": 2\n}\n"), 0o600)

	// 1. [P1-FE-V25-3B] 在全新状态下仅点击 #diyMascotSaveBtn (applyNow: false, targets: ["antigravity"])
	wMascotOnly := httptest.NewRecorder()
	apiSkinsDIYApply(wMascotOnly, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(`{
		"diy": {
			"mascotEnabled": true,
			"mascotMember": "gmei",
			"mascotQuickSwitch": true,
			"mascotSize": "compact"
		},
		"targets": ["antigravity"],
		"applyNow": false
	}`)))
	if wMascotOnly.Code != http.StatusOK {
		t.Fatalf("mascot-only save failed: %d %s", wMascotOnly.Code, wMascotOnly.Body.String())
	}

	mfAfterMascot := loadSkinBackupManifest()
	agRec, hasAGRec := mfAfterMascot.Records["antigravity"]
	if !hasAGRec || !agRec.AppliedScopes["mascot"] {
		t.Fatalf("[P1-FE-V25-3B] expected antigravity record AppliedScopes[\"mascot\"]=true, got %+v", agRec.AppliedScopes)
	}
	if hasCanonicalAppliedScope(agRec.AppliedScopes) {
		t.Fatalf("[P1-FE-V25-3B] mascot-only save must not mark canonical skin scopes active: %+v", agRec.AppliedScopes)
	}

	// 验证仅保存看板娘不会把 antigravity 客户端卡片误标为已换肤 (applied=true)，但保留 hasBackup=true
	for _, tgt := range collectSkinsTargetsState() {
		if tgt.ID == "antigravity" {
			if tgt.Applied {
				t.Fatalf("[P1-FE-V25-3B] antigravity should not report applied=true when only mascot prefs were saved")
			}
			if !tgt.HasBackup {
				t.Fatalf("[P1-FE-V25-3B] antigravity should report hasBackup=true after mascot backup")
			}
		}
	}

	// 2. 随后仅对 cursor 下发壁纸（不勾选 antigravity），再仅对 cursor 一键移除壁纸
	wApplyCursorWP := httptest.NewRecorder()
	apiSkinsDIYApply(wApplyCursorWP, httptest.NewRequest(http.MethodPost, "/api/skins/diy", strings.NewReader(`{
		"diy": { "wallpaperPreset": "frost-gold-atelier" },
		"scopes": ["wallpaper"],
		"targets": ["cursor"],
		"applyNow": true
	}`)))
	if wApplyCursorWP.Code != http.StatusOK {
		t.Fatalf("apply wallpaper to cursor only failed: %d %s", wApplyCursorWP.Code, wApplyCursorWP.Body.String())
	}

	wRestoreCursorWP := httptest.NewRecorder()
	apiSkinsRestore(wRestoreCursorWP, httptest.NewRequest(http.MethodPost, "/api/skins/restore", strings.NewReader(`{
		"scopes": ["wallpaper"],
		"targets": ["cursor"]
	}`)))
	if wRestoreCursorWP.Code != http.StatusOK {
		t.Fatalf("restore wallpaper on cursor only failed: %d %s", wRestoreCursorWP.Code, wRestoreCursorWP.Body.String())
	}

	// 3. 验证 GET /api/skins/state 中 activeWallpaperId 与 diy.wallpaperPreset 已彻底归零（绝不因 antigravity 看板娘备份记录而触发 legacy 全能力假定！）
	wState := httptest.NewRecorder()
	apiSkinsState(wState, httptest.NewRequest(http.MethodGet, "/api/skins/state", nil))
	var st struct {
		ActiveWallpaperID string               `json:"activeWallpaperId"`
		Wallpapers        []wallpaperPresetDTO `json:"wallpapers"`
		DIY               SkinDIYProfile       `json:"diy"`
	}
	if err := json.Unmarshal(wState.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.ActiveWallpaperID != "" || st.DIY.WallpaperPreset != "" {
		t.Fatalf("[P1-FE-V25-3B] antigravity mascot-only record blocked clearing wallpaper state: activeWP=%q diyPreset=%q",
			st.ActiveWallpaperID, st.DIY.WallpaperPreset)
	}
	for _, wp := range st.Wallpapers {
		if wp.Installed {
			t.Fatalf("[P1-FE-V25-3B] wallpaper %s still marked installed=true!", wp.ID)
		}
	}
	// 同时看板娘偏好与 user/config.json 保持完好
	if st.DIY.MascotMember != "gmei" || !strings.Contains(readFileString(agCfg), `"mascotMember": "gmei"`) {
		t.Fatalf("expected antigravity mascot prefs untouched when restoring cursor wallpaper")
	}

	// 4. 全量还原 antigravity 依然能字节级还原 user/config.json
	resAllAG := executeSkinsRestore([]string{"antigravity"})
	if ok, _ := resAllAG["ok"].(bool); !ok {
		t.Fatalf("full restore antigravity failed: %+v", resAllAG)
	}
	if got := readFileString(agCfg); got != origAG {
		t.Fatalf("expected full restore to recover exact original user/config.json:\ngot:  %q\nwant: %q", got, origAG)
	}
}
