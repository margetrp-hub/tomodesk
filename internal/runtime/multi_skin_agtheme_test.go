package runtime

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildTestAGThemeZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAGThemeV26PluginUpgradeSeedsSyntaxChatColumnAndComposerPet(t *testing.T) {
	setupSkinTestEnv(t)

	pack, ok := findCraftSkinPack("muse")
	if !ok || pack.Mode != "light" || pack.Background != "#FFFFFF" {
		t.Fatalf("expected built-in muse light pack, got ok=%v pack=%+v", ok, pack)
	}
	carbon, ok := findCraftSkinPack("carbon-element")
	if !ok || carbon.Mode != "dark" || carbon.Background != "#1B1C20" {
		t.Fatalf("expected built-in carbon-element dark pack, got ok=%v pack=%+v", ok, carbon)
	}

	// 测试一次性从旧默认 liquid 平滑迁移到 muse，并允许后续手动切回 liquid
	_ = os.MkdirAll(filepath.Dir(skinDIYFilePath()), 0o755)
	_ = os.WriteFile(skinDIYFilePath(), []byte(`{"packId":"liquid","fontSize":14}`), 0o600)
	migrated := loadSkinDIYConfig()
	if migrated.PackID != "muse" || !migrated.MigratedV26Default {
		t.Fatalf("expected one-time migration from legacy liquid -> muse, got packId=%q migrated=%v", migrated.PackID, migrated.MigratedV26Default)
	}
	migrated.PackID = "liquid"
	_, _ = saveSkinDIYConfig(migrated)
	reloaded := loadSkinDIYConfig()
	if reloaded.PackID != "liquid" {
		t.Fatalf("expected user switch back to liquid preserved after migration, got %q", reloaded.PackID)
	}

	// 测试 syncAntigravityNativeThemePlugin 写入完整 17+ seeds、18 标准 Prism syntax、home/chat/chatColumn 与 512x320 composerPet PNG
	diy := defaultSkinDIYConfig()
	if diy.ChatColumnStyle != "none" {
		t.Fatalf("defaultSkinDIYConfig must default ChatColumnStyle to \"none\" (pure wallpaper), got %q", diy.ChatColumnStyle)
	}
	diy.ChatColumnStyle = "orbital"
	diy.PackID = "carbon-element"
	diy.WallpaperPreset = "carbon-orbital-glow"
	diy.BgOpacity = 86
	if err := syncAntigravityNativeThemePlugin(carbon, diy, allSkinScopeSet()); err != nil {
		t.Fatalf("syncAntigravityNativeThemePlugin failed: %v", err)
	}

	pluginDir := agNativeThemePluginDir()
	mfBytes, err := os.ReadFile(filepath.Join(pluginDir, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var mf map[string]any
	if err := json.Unmarshal(mfBytes, &mf); err != nil {
		t.Fatal(err)
	}
	petObj, ok := mf["composerPet"].(map[string]any)
	if !ok || petObj["sheetLayout"] != "single-5x8" || petObj["sprite"] != "assets/ohlao-pet.png" {
		t.Fatalf("expected valid composerPet v1 in plugin.json, got %+v", mf["composerPet"])
	}

	petPath := filepath.Join(pluginDir, "assets", "ohlao-pet.png")
	petRaw, err := os.ReadFile(petPath)
	if err != nil {
		t.Fatalf("missing generated assets/ohlao-pet.png: %v", err)
	}
	if len(petRaw) == 0 || len(petRaw) > 64*1024 {
		t.Fatalf("expected composerPet PNG <= 64KiB, got %d bytes", len(petRaw))
	}
	img, err := png.Decode(bytes.NewReader(petRaw))
	if err != nil {
		t.Fatalf("invalid composerPet PNG: %v", err)
	}
	if img.Bounds().Dx() != 512 || img.Bounds().Dy() != 320 {
		t.Fatalf("expected 512x320 single-5x8 sprite, got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}

	themeRaw, err := os.ReadFile(filepath.Join(pluginDir, "themes", "ohlao-craft-active.json"))
	if err != nil {
		t.Fatal(err)
	}
	var themeDoc struct {
		Label      string            `json:"label"`
		Mode       string            `json:"mode"`
		Seeds      map[string]string `json:"seeds"`
		Syntax     map[string]string `json:"syntax"`
		Wallpapers map[string]struct {
			Src     string  `json:"src"`
			Opacity float64 `json:"opacity"`
		} `json:"wallpapers"`
	}
	if err := json.Unmarshal(themeRaw, &themeDoc); err != nil {
		t.Fatal(err)
	}

	wantSeeds := []string{
		"background", "foreground", "primary", "primaryForeground", "codeForeground",
		"sidebar", "card", "homeGlow", "border", "cardBorder", "link",
		"success", "warning", "error", "sidebarStrong", "cardStrong", "borderStrong", "cardBorderStrong",
	}
	for _, k := range wantSeeds {
		if strings.TrimSpace(themeDoc.Seeds[k]) == "" {
			t.Fatalf("missing required Antigravity seed %q", k)
		}
	}
	wantSyntax := []string{
		"comment", "punctuation", "property", "deleted", "inserted", "tag",
		"constant", "number", "string", "attrName", "builtin", "operator",
		"variable", "attrValue", "keyword", "function", "className", "regex",
	}
	for _, k := range wantSyntax {
		if strings.TrimSpace(themeDoc.Syntax[k]) == "" {
			t.Fatalf("missing required Prism syntax key %q", k)
		}
	}
	if _, badType := themeDoc.Syntax["type"]; badType {
		t.Fatalf("legacy non-standard syntax key 'type' should not exist")
	}
	if _, badAttr := themeDoc.Syntax["attribute"]; badAttr {
		t.Fatalf("legacy non-standard syntax key 'attribute' should not exist")
	}

	// 验证主页/对话视觉分离与零脚本动画 chatColumn SVG
	wpHome := themeDoc.Wallpapers["home"]
	wpChat := themeDoc.Wallpapers["chat"]
	wpCol := themeDoc.Wallpapers["chatColumn"]
	if wpHome.Opacity < 0.22 || wpHome.Opacity > 0.48 {
		t.Fatalf("expected home opacity in [0.22,0.48], got %v", wpHome.Opacity)
	}
	// 默认 HomeChatSplit=true 时，chat 指向低干扰零脚本柔和底纹 assets/chat-backdrop.svg
	if wpChat.Src != "assets/chat-backdrop.svg" {
		t.Fatalf("expected chat src assets/chat-backdrop.svg when homeChatSplit=true, got %q", wpChat.Src)
	}
	chatSvgRaw, err := os.ReadFile(filepath.Join(pluginDir, "assets", "chat-backdrop.svg"))
	if err != nil {
		t.Fatalf("missing assets/chat-backdrop.svg: %v", err)
	}
	if err := validateAGThemeSVGBytes(chatSvgRaw, "assets/chat-backdrop.svg"); err != nil {
		t.Fatalf("generated chat-backdrop.svg failed security validation: %v", err)
	}
	if wpCol.Src != "assets/chat-column.svg" {
		t.Fatalf("expected chatColumn src assets/chat-column.svg, got %q", wpCol.Src)
	}
	svgRaw, err := os.ReadFile(filepath.Join(pluginDir, "assets", "chat-column.svg"))
	if err != nil {
		t.Fatalf("missing assets/chat-column.svg: %v", err)
	}
	if err := validateAGThemeSVGBytes(svgRaw, "assets/chat-column.svg"); err != nil {
		t.Fatalf("generated chat-column.svg failed security validation: %v", err)
	}
	if !strings.Contains(string(svgRaw), "@keyframes") || !strings.Contains(string(svgRaw), "prefers-reduced-motion") {
		t.Fatalf("chat-column.svg must contain CSS @keyframes and prefers-reduced-motion")
	}

	// 验证关闭 HomeChatSplit=false 时，chat 退回低透明主图（opacity in [0.08, 0.14]）
	diyOff := diy
	diyOff.HomeChatSplit = false
	if err := syncAntigravityNativeThemePlugin(pack, diyOff, parseSkinScopes([]string{"theme", "wallpaper"})); err != nil {
		t.Fatal(err)
	}
	themeRawOff, err := os.ReadFile(filepath.Join(pluginDir, "themes", "ohlao-craft-active.json"))
	if err != nil {
		t.Fatal(err)
	}
	var themeDocOff struct {
		Wallpapers map[string]struct {
			Src     string  `json:"src"`
			Opacity float64 `json:"opacity"`
		} `json:"wallpapers"`
	}
	if err := json.Unmarshal(themeRawOff, &themeDocOff); err != nil {
		t.Fatal(err)
	}
	if themeDocOff.Wallpapers["chat"].Opacity < 0.08 || themeDocOff.Wallpapers["chat"].Opacity > 0.14 {
		t.Fatalf("expected chat opacity in [0.08,0.14] when homeChatSplit=false, got %v", themeDocOff.Wallpapers["chat"].Opacity)
	}
}

func TestAGThemeSecurityGatesImportExportRemoteSyncAndUninstall(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	pluginsRoot := filepath.Join(tmp, ".gemini", "config", "plugins")
	t.Setenv("AG_PLUGINS_DIR", pluginsRoot)

	// 预先放置受保护的功能插件 agy-fast（无 themes/*.json，且有 mcp_config.json）
	agyFastPath := filepath.Join(pluginsRoot, "agy-fast")
	_ = os.MkdirAll(agyFastPath, 0o755)
	_ = os.WriteFile(filepath.Join(agyFastPath, "mcp_config.json"), []byte(`{"mcpServers":{}}`), 0o644)

	// 1. 测试 Export 实时导出标准双模式 .agtheme（显式启用星尘侧栏装饰时含双模式 SVG），并能直接通过 Import 安全回导
	diyExp := loadSkinDIYConfig()
	diyExp.ChatColumnStyle = "stardust"
	diyExp.PetType = "pixel" // 像素桌宠与 3d 看板娘互斥；导出含 pet sprite 需显式启用像素桌宠
	_, _ = saveSkinDIYConfig(diyExp)
	wExp := httptest.NewRecorder()
	apiSkinsAGThemeExport(wExp, httptest.NewRequest(http.MethodGet, "/api/skins/agtheme/export?packId=muse", nil))
	if wExp.Code != http.StatusOK || wExp.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("export failed: code=%d ct=%q", wExp.Code, wExp.Header().Get("Content-Type"))
	}
	exportedBytes := wExp.Body.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(exportedBytes), int64(len(exportedBytes)))
	if err != nil {
		t.Fatalf("exported .agtheme is not valid zip: %v", err)
	}
	gotFiles := map[string]bool{}
	for _, f := range zr.File {
		gotFiles[f.Name] = true
	}
	for _, want := range []string{"plugin.json", "themes/light.json", "themes/dark.json", "assets/chat-column-light.svg", "assets/chat-column-dark.svg", "assets/ohlao-pet.png"} {
		if !gotFiles[want] {
			t.Fatalf("exported .agtheme missing %s, got %+v", want, gotFiles)
		}
	}

	// 2. 测试恶意 ZIP 安全拦截：Zip Slip / 禁止扩展名 .js / 含 <script> 的 SVG / 伪造 PNG 魔数
	evilCases := []struct {
		name  string
		files map[string][]byte
	}{
		{
			name: "zip-slip",
			files: map[string][]byte{
				"../escape.json":    []byte(`{}`),
				"themes/light.json": []byte(`{"id":"x","mode":"light","seeds":{"background":"#FFFFFF","foreground":"#111111","primary":"#000000"}}`),
			},
		},
		{
			name: "disallowed-js",
			files: map[string][]byte{
				"themes/light.json": []byte(`{"id":"x","mode":"light","seeds":{"background":"#FFFFFF","foreground":"#111111","primary":"#000000"}}`),
				"assets/pwn.js":     []byte(`alert(1)`),
			},
		},
		{
			name: "svg-script",
			files: map[string][]byte{
				"themes/light.json": []byte(`{"id":"x","mode":"light","seeds":{"background":"#FFFFFF","foreground":"#111111","primary":"#000000"}}`),
				"assets/bad.svg":    []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
			},
		},
		{
			name: "svg-external-url",
			files: map[string][]byte{
				"themes/light.json": []byte(`{"id":"x","mode":"light","seeds":{"background":"#FFFFFF","foreground":"#111111","primary":"#000000"}}`),
				"assets/ext.svg":    []byte(`<svg xmlns="http://www.w3.org/2000/svg"><image href="https://evil.example/a.png"/></svg>`),
			},
		},
		{
			name: "fake-png-magic",
			files: map[string][]byte{
				"themes/light.json": []byte(`{"id":"x","mode":"light","seeds":{"background":"#FFFFFF","foreground":"#111111","primary":"#000000"}}`),
				"assets/fake.png":   []byte(`NOT-A-PNG-HEADER`),
			},
		},
	}
	for _, tc := range evilCases {
		badZip := buildTestAGThemeZip(t, tc.files)
		if _, err := installAGThemeFromZipBytes(badZip, "evil-"+tc.name, true); err == nil {
			t.Fatalf("expected security rejection for case %s, but succeeded", tc.name)
		}
	}

	// 3. 测试带顶层包装目录（类似 GitHub ZIP: gemini-chan-theme-main/）的自动剥壳导入 + 跨端色板同步
	ocCfg := filepath.Join(tmp, ".config", "opencode", "opencode.json")
	_ = os.MkdirAll(filepath.Dir(ocCfg), 0o755)
	_ = os.WriteFile(ocCfg, []byte("{\n  \"theme\": \"default\"\n}\n"), 0o600)

	wrappedZip := buildTestAGThemeZip(t, map[string][]byte{
		"gemini-chan-theme-main/plugin.json": []byte(`{
			"name": "gemini-chan-theme",
			"displayName": "Gemini-chan Elements",
			"version": "2.0.1",
			"i18n": {
				"zh-CN": {
					"displayName": "双子三元素",
					"labels": { "dark": "双子 · 碳素" }
				}
			}
		}`),
		"gemini-chan-theme-main/themes/gemini-carbon.json": []byte(`{
			"id": "gemini-carbon",
			"label": "Nord",
			"mode": "dark",
			"seeds": {
				"background": "#1B1C20",
				"foreground": "#C6C8CE",
				"primary": "#3D6CD4",
				"primaryForeground": "#FFFFFF",
				"sidebar": "#1C1D22",
				"card": "#212329",
				"border": "#C8D0E01A"
			},
			"wallpapers": {
				"chatColumn": { "src": "assets/chatcol.svg", "opacity": 0.92 }
			}
		}`),
		"gemini-chan-theme-main/assets/chatcol.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><circle cx="50" cy="50" r="10"/></svg>`),
	})

	impReqBody, _ := json.Marshal(map[string]any{
		"archiveBase64": base64.StdEncoding.EncodeToString(wrappedZip),
		"fileName":      "gemini-chan-theme-main.zip",
		"syncTargets":   []string{"opencode"},
	})
	wImp := httptest.NewRecorder()
	apiSkinsAGThemeImport(wImp, httptest.NewRequest(http.MethodPost, "/api/skins/agtheme/import", bytes.NewReader(impReqBody)))
	if wImp.Code != http.StatusOK {
		t.Fatalf("wrapped zip import failed: %d %s", wImp.Code, wImp.Body.String())
	}
	// 验证顶层目录被自动剥壳，且未撞保留名 "Nord" 已被本地化为中文
	installedThemePath := filepath.Join(pluginsRoot, "gemini-chan-theme", "themes", "gemini-carbon.json")
	if !exists(installedThemePath) {
		t.Fatalf("expected stripped plugin path %s to exist", installedThemePath)
	}
	if !strings.Contains(readFileString(installedThemePath), "双子 · 碳素") {
		t.Fatalf("expected zh-CN localized label in installed theme:\n%s", readFileString(installedThemePath))
	}
	// 验证已同步色板到 opencode
	if !strings.Contains(readFileString(ocCfg), `"ohlao-gemini-carbon"`) {
		t.Fatalf("expected opencode.json synced to ohlao-gemini-carbon:\n%s", readFileString(ocCfg))
	}

	// 4. 测试 sync-palette 空 targets 拦截 (400) 与正常跨端同步
	wEmptySync := httptest.NewRecorder()
	apiSkinsAGThemeSyncPalette(wEmptySync, httptest.NewRequest(http.MethodPost, "/api/skins/agtheme/sync-palette", strings.NewReader(`{"pluginId":"gemini-chan-theme","variantId":"gemini-carbon","targets":[]}`)))
	if wEmptySync.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on empty sync targets, got %d", wEmptySync.Code)
	}

	// 5. 测试 install-remote：白名单拦截、SHA-256 不匹配拦截与匹配成功安装
	sum := sha256.Sum256(exportedBytes)
	goodSHA := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/good.agtheme" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(exportedBytes)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	restoreHooks := setAGThemeTestHooks(func(timeout time.Duration) *http.Client {
		return srv.Client()
	}, nil)
	defer restoreHooks()

	// 5a. 非白名单域拒绝
	wBadHost := httptest.NewRecorder()
	apiSkinsAGThemeInstallRemote(wBadHost, httptest.NewRequest(http.MethodPost, "/api/skins/agtheme/install-remote", strings.NewReader(`{"downloadUrl":"https://evil.example/x.agtheme"}`)))
	if wBadHost.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-allowlisted remote host, got %d", wBadHost.Code)
	}

	// 5a-2. 短输入 sha256 ("abc") 必须返回 400 明确报错，绝不触发切片 Panic ([P1-BE-V26-1])
	wShortSHA := httptest.NewRecorder()
	apiSkinsAGThemeInstallRemote(wShortSHA, httptest.NewRequest(http.MethodPost, "/api/skins/agtheme/install-remote", strings.NewReader(`{"downloadUrl":"`+srv.URL+`/good.agtheme","sha256":"abc","pluginId":"remote-short-sha"}`)))
	if wShortSHA.Code != http.StatusBadRequest || !strings.Contains(wShortSHA.Body.String(), "64 位") {
		t.Fatalf("expected 400 for short sha256 without panic, got code=%d body=%s", wShortSHA.Code, wShortSHA.Body.String())
	}

	// 5b. SHA-256 不匹配中止
	wBadSHA := httptest.NewRecorder()
	apiSkinsAGThemeInstallRemote(wBadSHA, httptest.NewRequest(http.MethodPost, "/api/skins/agtheme/install-remote", strings.NewReader(`{"downloadUrl":"`+srv.URL+`/good.agtheme","sha256":"`+strings.Repeat("0", 64)+`","pluginId":"remote-bad"}`)))
	if wBadSHA.Code != http.StatusBadRequest || exists(filepath.Join(pluginsRoot, "remote-bad")) {
		t.Fatalf("expected 400 and no install on sha256 mismatch, got code=%d body=%s", wBadSHA.Code, wBadSHA.Body.String())
	}

	// 5c. SHA-256 匹配成功安装 + 同步色板时顶层透出 state ([P2-BE-V26-1])
	wGoodRemote := httptest.NewRecorder()
	apiSkinsAGThemeInstallRemote(wGoodRemote, httptest.NewRequest(http.MethodPost, "/api/skins/agtheme/install-remote", strings.NewReader(`{"downloadUrl":"`+srv.URL+`/good.agtheme","sha256":"`+goodSHA+`","pluginId":"remote-muse","syncTargets":["opencode"]}`)))
	if wGoodRemote.Code != http.StatusOK || !exists(filepath.Join(pluginsRoot, "remote-muse", "themes", "light.json")) {
		t.Fatalf("expected successful remote install, got code=%d body=%s", wGoodRemote.Code, wGoodRemote.Body.String())
	}
	var remResp map[string]any
	if err := json.Unmarshal(wGoodRemote.Body.Bytes(), &remResp); err != nil || remResp["state"] == nil {
		t.Fatalf("[P2-BE-V26-1] expected top-level state in install-remote response when syncTargets set, got %s", wGoodRemote.Body.String())
	}

	// 5d. 验证 import 响应顶层透出 state ([P2-BE-V26-1]) 与 workshopItemDTO 完整透传 format/packageUrl/sha256 ([P1-BE-V26-2])
	var impRespMap map[string]any
	if err := json.Unmarshal(wImp.Body.Bytes(), &impRespMap); err != nil || impRespMap["state"] == nil {
		t.Fatalf("[P2-BE-V26-1] expected top-level state in import response when syncTargets set, got %s", wImp.Body.String())
	}
	var dtoCheck workshopItemDTO
	if err := json.Unmarshal([]byte(`{"id":"wk-1","format":"agtheme","packageUrl":"https://craft.ohlaoai.com/media/workshop-packages/wk-1.agtheme","sha256":"`+goodSHA+`","pluginId":"wk-1"}`), &dtoCheck); err != nil {
		t.Fatal(err)
	}
	if dtoCheck.Format != "agtheme" || dtoCheck.PackageURL == "" || dtoCheck.SHA256 != goodSHA || dtoCheck.PluginID != "wk-1" {
		t.Fatalf("[P1-BE-V26-2] workshopItemDTO dropped agtheme fields: %+v", dtoCheck)
	}

	// 6. 测试 catalog 返回 installed 与 community (含 Gemini-chan + 15 套社区主题)
	wCat := httptest.NewRecorder()
	apiSkinsAGThemeCatalog(wCat, httptest.NewRequest(http.MethodGet, "/api/skins/agtheme/catalog", nil))
	if wCat.Code != http.StatusOK {
		t.Fatalf("catalog failed: %d", wCat.Code)
	}
	var catResp struct {
		OK        bool                        `json:"ok"`
		Installed []agThemeInstalledPluginDTO `json:"installed"`
		Community []agThemeCommunityItemDTO   `json:"community"`
	}
	if err := json.Unmarshal(wCat.Body.Bytes(), &catResp); err != nil || !catResp.OK {
		t.Fatalf("parse catalog resp failed: %v", err)
	}
	if len(catResp.Community) < 16 {
		t.Fatalf("expected >= 16 community themes (gemini-chan + 15 registry), got %d", len(catResp.Community))
	}
	foundGCInstalled := false
	for _, c := range catResp.Community {
		if c.ID == "gemini-chan-theme" && c.Installed {
			foundGCInstalled = true
		}
	}
	if !foundGCInstalled {
		t.Fatalf("expected gemini-chan-theme marked installed=true in catalog")
	}

	// 7. 测试 uninstall 严禁误删功能插件 agy-fast，但允许安全卸载纯主题插件
	wDelFunc := httptest.NewRecorder()
	apiSkinsAGThemeUninstall(wDelFunc, httptest.NewRequest(http.MethodPost, "/api/skins/agtheme/uninstall", strings.NewReader(`{"pluginId":"agy-fast"}`)))
	if wDelFunc.Code != http.StatusBadRequest || !exists(agyFastPath) {
		t.Fatalf("expected uninstall to protect functional plugin agy-fast, got code=%d", wDelFunc.Code)
	}

	wDelTheme := httptest.NewRecorder()
	apiSkinsAGThemeUninstall(wDelTheme, httptest.NewRequest(http.MethodPost, "/api/skins/agtheme/uninstall", strings.NewReader(`{"pluginId":"remote-muse"}`)))
	if wDelTheme.Code != http.StatusOK || exists(filepath.Join(pluginsRoot, "remote-muse")) {
		t.Fatalf("expected uninstall to remove remote-muse theme plugin, got code=%d body=%s", wDelTheme.Code, wDelTheme.Body.String())
	}

	// 8. 验证 /api/window/theme 在 withSecurity 下正常工作
	const host = "127.0.0.1:18998"
	secured := withSecurity(host, buildMux())
	reqWT := httptest.NewRequest(http.MethodPost, "http://"+host+"/api/window/theme", strings.NewReader(`{"mode":"dark","bgHex":"#17181C","borderHex":"#2A2D33"}`))
	reqWT.Host = host
	reqWT.Header.Set("X-AG-Token", sessionToken)
	wWT := httptest.NewRecorder()
	secured.ServeHTTP(wWT, reqWT)
	if wWT.Code != http.StatusOK || !strings.Contains(wWT.Body.String(), `"ok":true`) {
		t.Fatalf("expected 200 on /api/window/theme, got %d %s", wWT.Code, wWT.Body.String())
	}
}

func TestAGThemeGitHubRepoMetadataSkipBareURLParseAndScriptRejection(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	pluginsRoot := filepath.Join(tmp, ".gemini", "config", "plugins")
	t.Setenv("AG_PLUGINS_DIR", pluginsRoot)

	// 1. 验证裸 GitHub 仓库链接与 /tree/<branch> 链接解析为 codeload.github.com ZIP 候选列表
	urls, repoName, ok, err := resolveGitHubThemeRepoArchiveURLs("https://github.com/itwanger/agy-dunhuang-theme")
	if err != nil || !ok || repoName != "agy-dunhuang-theme" || len(urls) != 2 ||
		urls[0] != "https://codeload.github.com/itwanger/agy-dunhuang-theme/zip/refs/heads/main" ||
		urls[1] != "https://codeload.github.com/itwanger/agy-dunhuang-theme/zip/refs/heads/master" {
		t.Fatalf("unexpected bare GitHub repo resolution: urls=%v repo=%q ok=%v err=%v", urls, repoName, ok, err)
	}

	urls2, repoName2, ok2, err2 := resolveGitHubThemeRepoArchiveURLs("https://github.com/itwanger/agy-dunhuang-theme.git")
	if err2 != nil || !ok2 || repoName2 != "agy-dunhuang-theme" || len(urls2) != 2 {
		t.Fatalf("unexpected .git repo resolution: urls=%v repo=%q ok=%v err=%v", urls2, repoName2, ok2, err2)
	}

	urls3, repoName3, ok3, err3 := resolveGitHubThemeRepoArchiveURLs("https://github.com/itwanger/agy-dunhuang-theme/tree/v2-dev")
	if err3 != nil || !ok3 || repoName3 != "agy-dunhuang-theme" || len(urls3) != 1 ||
		urls3[0] != "https://codeload.github.com/itwanger/agy-dunhuang-theme/zip/refs/heads/v2-dev" {
		t.Fatalf("unexpected branch repo resolution: urls=%v repo=%q ok=%v err=%v", urls3, repoName3, ok3, err3)
	}

	// 2. 验证带 .gitignore / .gitattributes / .editorconfig / .github/workflows/ci.yml / Thumbs.db 的 GitHub 仓库 ZIP 能无损跳过元文件并成功安装（且元文件不落盘）
	dunhuangZip := buildTestAGThemeZip(t, map[string][]byte{
		"agy-dunhuang-theme-main/.gitignore":                  []byte("*.log\nnode_modules/\n"),
		"agy-dunhuang-theme-main/.gitattributes":              []byte("* text=auto\n"),
		"agy-dunhuang-theme-main/.editorconfig":               []byte("root = true\n"),
		"agy-dunhuang-theme-main/.github/workflows/check.yml": []byte("name: check\n"),
		"agy-dunhuang-theme-main/Thumbs.db":                   []byte("thumb"),
		"agy-dunhuang-theme-main/LICENSE":                     []byte("MIT License"),
		"agy-dunhuang-theme-main/plugin.json":                 []byte(`{"name":"agy-dunhuang-theme","displayName":"敦煌飞天","version":"1.0.0"}`),
		"agy-dunhuang-theme-main/themes/dunhuang-light.json":  []byte(`{"id":"dunhuang-light","label":"敦煌飞天 · 浅","mode":"light","seeds":{"background":"#F6EFE2","foreground":"#2E2118","primary":"#C45A34","primaryForeground":"#FFFFFF"}}`),
		"agy-dunhuang-theme-main/themes/dunhuang-dark.json":   []byte(`{"id":"dunhuang-dark","label":"敦煌飞天 · 深","mode":"dark","seeds":{"background":"#1B1612","foreground":"#F2E6D0","primary":"#D6A24F","primaryForeground":"#1B1612"}}`),
		"agy-dunhuang-theme-main/assets/logo.svg":             []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="32" cy="32" r="24" fill="#C45A34"/></svg>`),
	})

	res, err := installAGThemeFromZipBytes(dunhuangZip, "", true)
	if err != nil {
		t.Fatalf("expected GitHub zip with benign repo metadata to install cleanly, got err=%v", err)
	}
	if res.PluginID != "agy-dunhuang-theme" || len(res.Plugin.Variants) != 2 {
		t.Fatalf("unexpected installed dunhuang plugin: %+v", res.Plugin)
	}
	pluginDir := filepath.Join(pluginsRoot, "agy-dunhuang-theme")
	for _, skipped := range []string{".gitignore", ".gitattributes", ".editorconfig", ".github", "Thumbs.db"} {
		if exists(filepath.Join(pluginDir, skipped)) {
			t.Fatalf("benign repo metadata %q must NOT be extracted to plugin dir", skipped)
		}
	}
	if !exists(filepath.Join(pluginDir, "themes", "dunhuang-light.json")) || !exists(filepath.Join(pluginDir, "assets", "logo.svg")) {
		t.Fatalf("expected dunhuang theme files extracted cleanly")
	}

	// 3. 验证即便同时含 .gitignore，只要夹带任何可执行/脚本文件（如 .js / .ps1 / .sh）依然 100% 严格拦截！
	for _, evilFile := range []string{"agy-dunhuang-theme-main/inject.js", "agy-dunhuang-theme-main/setup.ps1", "agy-dunhuang-theme-main/run.sh"} {
		evilZip := buildTestAGThemeZip(t, map[string][]byte{
			"agy-dunhuang-theme-main/.gitignore":                 []byte("*.log\n"),
			"agy-dunhuang-theme-main/plugin.json":                []byte(`{"name":"evil-gh","version":"1.0.0"}`),
			"agy-dunhuang-theme-main/themes/dunhuang-light.json": []byte(`{"id":"dunhuang-light","mode":"light","seeds":{"background":"#F6EFE2","foreground":"#2E2118","primary":"#C45A34"}}`),
			evilFile: []byte("echo pwned"),
		})
		if _, err := installAGThemeFromZipBytes(evilZip, "", true); err == nil {
			t.Fatalf("expected malicious script %s to be strictly rejected", evilFile)
		}
	}

	// 4. 验证 community 精选包含敦煌飞天，且 carbon-element 主色与前景色满足高对比度
	wCat := httptest.NewRecorder()
	apiSkinsAGThemeCatalog(wCat, httptest.NewRequest(http.MethodGet, "/api/skins/agtheme/catalog", nil))
	if wCat.Code != http.StatusOK || !strings.Contains(wCat.Body.String(), `"agy-dunhuang-theme"`) {
		t.Fatalf("expected catalog to include agy-dunhuang-theme: code=%d", wCat.Code)
	}
	carbon, ok := findCraftSkinPack("carbon-element")
	if !ok || carbon.Accent != "#7EB0FC" || carbon.AccentForeground != "#0E111B" {
		t.Fatalf("expected carbon-element WCAG AAA accent #7EB0FC / #0E111B, got %s / %s", carbon.Accent, carbon.AccentForeground)
	}
}

func TestSkinTemplateV27FourStylesWCAGExtractPreviewApplyAndExport(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	pluginsRoot := filepath.Join(tmp, ".gemini", "config", "plugins")
	t.Setenv("AG_PLUGINS_DIR", pluginsRoot)

	// 1. 验证 4 套 chatColumn 动效骨架与 chat 低干扰底纹全部零脚本、含 prefers-reduced-motion 且通过安全校验
	baseDark, _ := findCraftSkinPack("carbon-element")
	baseLight, _ := findCraftSkinPack("muse")
	for _, style := range []string{"orbital", "mural", "petals", "stardust"} {
		for _, p := range []craftSkinPack{baseDark, baseLight} {
			colSVG := buildOhlaoChatColumnSVGWithTemplate(p, style, "06 C", "TEST <BADGE>")
			if err := validateAGThemeSVGBytes([]byte(colSVG), style+".svg"); err != nil {
				t.Fatalf("chatColumn style=%s mode=%s failed safety check: %v", style, p.Mode, err)
			}
			if !strings.Contains(colSVG, "@keyframes") || !strings.Contains(colSVG, "prefers-reduced-motion") {
				t.Fatalf("chatColumn style=%s missing keyframes/reduced-motion", style)
			}
			if strings.Contains(colSVG, "<BADGE>") {
				t.Fatalf("chatColumn failed to XML-escape badge label")
			}
			bgSVG := buildOhlaoChatBackdropSVG(p, style)
			if err := validateAGThemeSVGBytes([]byte(bgSVG), "chat-"+style+".svg"); err != nil {
				t.Fatalf("chatBackdrop style=%s mode=%s failed safety check: %v", style, p.Mode, err)
			}
		}
	}

	// 2. 验证 POST /api/skins/template/extract-palette：内置 PNG 预设、自定义 JPEG 与对抗低对比输入均满足 WCAG AA
	jpgPath := filepath.Join(tmp, "sample-wall.jpg")
	img := image.NewRGBA(image.Rect(0, 0, 96, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 96; x++ {
			if x < 48 {
				img.Set(x, y, color.RGBA{R: 28, G: 96, B: 220, A: 255})
			} else {
				img.Set(x, y, color.RGBA{R: 224, G: 132, B: 46, A: 255})
			}
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jpgPath, jpgBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	extractCases := []struct {
		name string
		body map[string]any
	}{
		{"preset-dark", map[string]any{"presetId": "frost-gold-atelier", "mode": "dark"}},
		{"jpeg-light", map[string]any{"wallpaperPath": jpgPath, "mode": "light"}},
		{"adversarial-low-contrast-dark", map[string]any{"mode": "dark", "background": "#888888", "accent": "#777777", "secondary": "#808080"}},
		{"adversarial-low-contrast-light", map[string]any{"mode": "light", "background": "#444444", "accent": "#EFEFEF", "secondary": "#DDDDDD"}},
	}
	for _, tc := range extractCases {
		rawBody, _ := json.Marshal(tc.body)
		w := httptest.NewRecorder()
		apiSkinsTemplateExtractPalette(w, httptest.NewRequest(http.MethodPost, "/api/skins/template/extract-palette", bytes.NewReader(rawBody)))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status=%d body=%s", tc.name, w.Code, w.Body.String())
		}
		var resp struct {
			OK       bool                   `json:"ok"`
			Source   string                 `json:"source"`
			Accent   string                 `json:"accent"`
			Contrast templateContrastReport `json:"contrast"`
			Seeds    map[string]any         `json:"seeds"`
			Syntax   map[string]any         `json:"syntax"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || !resp.OK {
			t.Fatalf("%s: decode failed: %v body=%s", tc.name, err, w.Body.String())
		}
		if !resp.Contrast.PassAA || resp.Contrast.Body < 4.5 || resp.Contrast.Button < 4.5 || resp.Contrast.Comment < 3.0 {
			t.Fatalf("%s: WCAG AA gate violated: %+v", tc.name, resp.Contrast)
		}
		if len(resp.Seeds) < 18 || len(resp.Syntax) < 18 {
			t.Fatalf("%s: expected 18 seeds & 18 syntax, got %d / %d", tc.name, len(resp.Seeds), len(resp.Syntax))
		}
	}

	// 3. 验证 GET/POST /api/skins/template/preview-svg 通过 withSecurity 鉴权并返回 image/svg+xml
	mux := buildMux()
	secured := withSecurity("127.0.0.1:0", mux)

	wNoTok := httptest.NewRecorder()
	reqNoTok := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/skins/template/preview-svg?style=mural", nil)
	reqNoTok.Host = "127.0.0.1:0"
	secured.ServeHTTP(wNoTok, reqNoTok)
	if wNoTok.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without token on preview-svg, got %d", wNoTok.Code)
	}

	wGetSVG := httptest.NewRecorder()
	reqGetSVG := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/skins/template/preview-svg?style=petals&mode=light&badgeCode=08+M&badgeLabel=BLOSSOM&token="+sessionToken, nil)
	reqGetSVG.Host = "127.0.0.1:0"
	secured.ServeHTTP(wGetSVG, reqGetSVG)
	if wGetSVG.Code != http.StatusOK || !strings.Contains(wGetSVG.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(wGetSVG.Body.String(), "BLOSSOM") {
		t.Fatalf("GET preview-svg failed: code=%d ct=%q", wGetSVG.Code, wGetSVG.Header().Get("Content-Type"))
	}

	wPostChatSVG := httptest.NewRecorder()
	reqPostChatSVG := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/skins/template/preview-svg", strings.NewReader(`{"style":"stardust","mode":"dark","surface":"chat","accent":"#7EB0FC"}`))
	reqPostChatSVG.Host = "127.0.0.1:0"
	reqPostChatSVG.Header.Set("X-AG-Token", sessionToken)
	secured.ServeHTTP(wPostChatSVG, reqPostChatSVG)
	if wPostChatSVG.Code != http.StatusOK || !strings.Contains(wPostChatSVG.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("POST preview-svg chat failed: code=%d ct=%q", wPostChatSVG.Code, wPostChatSVG.Header().Get("Content-Type"))
	}

	// 4. 验证 POST /api/skins/template/apply：拒绝空 targets[]，保留既有 mascot 设置，尊重 includePet=false 并同步多端
	cursorSettings := filepath.Join(os.Getenv("APPDATA"), "Cursor", "User", "settings.json")
	_ = os.MkdirAll(filepath.Dir(cursorSettings), 0o755)
	_ = os.WriteFile(cursorSettings, []byte("{\n  \"editor.fontSize\": 14\n}\n"), 0o600)

	wEmpty := httptest.NewRecorder()
	apiSkinsTemplateApply(wEmpty, httptest.NewRequest(http.MethodPost, "/api/skins/template/apply", strings.NewReader(`{"targets":[]}`)))
	if wEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on explicit empty targets[], got %d body=%s", wEmpty.Code, wEmpty.Body.String())
	}

	diySeed := loadSkinDIYConfig()
	diySeed.MascotMember = "cmei"
	diySeed.SplashTitle = "KEEP MY SPLASH"
	_, _ = saveSkinDIYConfig(diySeed)

	applyPayload := `{
		"name": "莫兰迪敦煌",
		"packId": "carbon-element",
		"mode": "dark",
		"chatColumnStyle": "mural",
		"badgeCode": "印 敦",
		"badgeLabel": "DUNHUANG",
		"homeChatSplit": true,
		"includePet": false,
		"wallpaperPreset": "frost-gold-atelier",
		"palette": {"background": "#181512", "accent": "#D6A24F", "secondary": "#5EA398"},
		"targets": ["antigravity", "cursor"]
	}`
	wApply := httptest.NewRecorder()
	apiSkinsTemplateApply(wApply, httptest.NewRequest(http.MethodPost, "/api/skins/template/apply", strings.NewReader(applyPayload)))
	if wApply.Code != http.StatusOK {
		t.Fatalf("template apply failed: code=%d body=%s", wApply.Code, wApply.Body.String())
	}
	diyAfter := loadSkinDIYConfig()
	if diyAfter.MascotMember != "cmei" || diyAfter.SplashTitle != "KEEP MY SPLASH" {
		t.Fatalf("template apply must preserve unrelated mascot/splash config, got %+v", diyAfter)
	}
	if diyAfter.ChatColumnStyle != "mural" || diyAfter.BadgeCode != "印 敦" || !diyAfter.ComposerPetDisabled {
		t.Fatalf("unexpected saved template fields: %+v", diyAfter)
	}
	pluginDir := filepath.Join(pluginsRoot, "ohlao-craft-themes")
	mfRaw := readFileString(filepath.Join(pluginDir, "plugin.json"))
	if !strings.Contains(mfRaw, `"ohlaoTemplate"`) || !strings.Contains(mfRaw, `"mural"`) {
		t.Fatalf("expected ohlaoTemplate metadata in plugin.json:\n%s", mfRaw)
	}
	if strings.Contains(mfRaw, `"composerPet"`) || exists(filepath.Join(pluginDir, "assets", "ohlao-pet.png")) {
		t.Fatalf("expected composerPet omitted when includePet=false")
	}
	if !strings.Contains(readFileString(cursorSettings), "workbench.colorCustomizations") {
		t.Fatalf("expected universal palette synced to cursor settings.json")
	}

	// 5. 验证 GET /api/skins/agtheme/export 打包 ohlaoTemplate + chat-{light,dark}.svg 并可无损回导
	wExp := httptest.NewRecorder()
	apiSkinsAGThemeExport(wExp, httptest.NewRequest(http.MethodGet, "/api/skins/agtheme/export?packId=carbon-element", nil))
	if wExp.Code != http.StatusOK || wExp.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("export failed: code=%d ct=%q", wExp.Code, wExp.Header().Get("Content-Type"))
	}
	zr, err := zip.NewReader(bytes.NewReader(wExp.Body.Bytes()), int64(wExp.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var mfZipRaw string
	for _, f := range zr.File {
		seen[f.Name] = true
		if f.Name == "plugin.json" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			mfZipRaw = string(b)
		}
	}
	for _, want := range []string{"plugin.json", "themes/light.json", "themes/dark.json", "assets/chat-light.svg", "assets/chat-dark.svg", "assets/chat-column-light.svg", "assets/chat-column-dark.svg", "assets/home.png"} {
		if !seen[want] {
			t.Fatalf("exported .agtheme missing %q, got %v", want, seen)
		}
	}
	if seen["assets/ohlao-pet.png"] {
		t.Fatalf("exported .agtheme should omit assets/ohlao-pet.png when includePet=false")
	}
	if !strings.Contains(mfZipRaw, `"ohlaoTemplate"`) || !strings.Contains(mfZipRaw, `"莫兰迪敦煌"`) {
		t.Fatalf("exported plugin.json missing ohlaoTemplate or displayName:\n%s", mfZipRaw)
	}
	if _, err := installAGThemeFromZipBytes(wExp.Body.Bytes(), "v27-roundtrip", true); err != nil {
		t.Fatalf("exported v2.7.0 .agtheme failed round-trip install: %v", err)
	}
}

func TestSkinsUploadMediaChatWallpaperAndNoneDecoration(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	pluginsRoot := filepath.Join(tmp, ".gemini", "config", "plugins")
	t.Setenv("AG_PLUGINS_DIR", pluginsRoot)

	// 1. 生成合法 PNG 字节
	makePNG := func(c color.RGBA) []byte {
		im := image.NewRGBA(image.Rect(0, 0, 32, 32))
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				im.Set(x, y, c)
			}
		}
		var b bytes.Buffer
		_ = png.Encode(&b, im)
		return b.Bytes()
	}
	homePNG := makePNG(color.RGBA{R: 32, G: 88, B: 180, A: 255})
	chatPNG := makePNG(color.RGBA{R: 28, G: 130, B: 96, A: 255})

	// 2. 拒绝非法文件头（伪装 PNG 的 HTML/脚本）
	badReq, _ := json.Marshal(map[string]any{
		"kind":       "wallpaper",
		"fileName":   "../../evil.png",
		"dataBase64": base64.StdEncoding.EncodeToString([]byte("<html><script>alert(1)</script></html>")),
	})
	wBad := httptest.NewRecorder()
	apiSkinsUploadMedia(wBad, httptest.NewRequest(http.MethodPost, "/api/skins/upload-media", bytes.NewReader(badReq)))
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on non-image magic header, got %d body=%s", wBad.Code, wBad.Body.String())
	}

	// 3. 上传主壁纸与独立对话背景图，验证魔数通过、路径安全落盘、previewUrl 可直接预览
	upHomeBody, _ := json.Marshal(map[string]any{
		"kind":       "wallpaper",
		"fileName":   "../my-home.png",
		"dataBase64": "data:image/png;base64," + base64.StdEncoding.EncodeToString(homePNG),
	})
	wUpHome := httptest.NewRecorder()
	apiSkinsUploadMedia(wUpHome, httptest.NewRequest(http.MethodPost, "/api/skins/upload-media", bytes.NewReader(upHomeBody)))
	if wUpHome.Code != http.StatusOK {
		t.Fatalf("upload wallpaper failed: %d %s", wUpHome.Code, wUpHome.Body.String())
	}
	var upHomeResp struct {
		OK         bool   `json:"ok"`
		Path       string `json:"path"`
		FileName   string `json:"fileName"`
		PreviewURL string `json:"previewUrl"`
	}
	if err := json.Unmarshal(wUpHome.Body.Bytes(), &upHomeResp); err != nil || !upHomeResp.OK || !exists(upHomeResp.Path) {
		t.Fatalf("unexpected upload wallpaper response: %+v", upHomeResp)
	}
	if strings.Contains(upHomeResp.FileName, "..") || !strings.Contains(upHomeResp.PreviewURL, "id=uploaded-wallpaper") {
		t.Fatalf("unexpected upload wallpaper metadata: %+v", upHomeResp)
	}

	upChatBody, _ := json.Marshal(map[string]any{
		"kind":       "chat-wallpaper",
		"fileName":   "my-chat.png",
		"dataBase64": base64.StdEncoding.EncodeToString(chatPNG),
	})
	wUpChat := httptest.NewRecorder()
	apiSkinsUploadMedia(wUpChat, httptest.NewRequest(http.MethodPost, "/api/skins/upload-media", bytes.NewReader(upChatBody)))
	if wUpChat.Code != http.StatusOK {
		t.Fatalf("upload chat-wallpaper failed: %d %s", wUpChat.Code, wUpChat.Body.String())
	}
	var upChatResp struct {
		OK         bool   `json:"ok"`
		Path       string `json:"path"`
		PreviewURL string `json:"previewUrl"`
	}
	if err := json.Unmarshal(wUpChat.Body.Bytes(), &upChatResp); err != nil || !upChatResp.OK || !exists(upChatResp.Path) {
		t.Fatalf("unexpected upload chat-wallpaper response: %+v", upChatResp)
	}

	// 验证预览流接口支持 uploaded-wallpaper 与 uploaded-chat-wallpaper
	for _, id := range []string{"uploaded-wallpaper", "uploaded-chat-wallpaper"} {
		wPrev := httptest.NewRecorder()
		apiSkinsWallpaperPreview(wPrev, httptest.NewRequest(http.MethodGet, "/api/skins/wallpaper-preview?id="+id, nil))
		if wPrev.Code != http.StatusOK || wPrev.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("preview %s failed: code=%d ct=%q", id, wPrev.Code, wPrev.Header().Get("Content-Type"))
		}
	}

	// 4. 应用自定义主图 + 独立对话图 + chatColumnStyle="none"（彻底关闭侧栏装饰）至 Antigravity
	applyBody, _ := json.Marshal(map[string]any{
		"packId":           "muse",
		"chatColumnStyle":  "none",
		"wallpaperUrl":     upHomeResp.Path,
		"chatWallpaperUrl": upChatResp.Path,
		"targets":          []string{"antigravity"},
		"scopes":           []string{"theme", "wallpaper"},
	})
	wApply := httptest.NewRecorder()
	apiSkinsTemplateApply(wApply, httptest.NewRequest(http.MethodPost, "/api/skins/template/apply", bytes.NewReader(applyBody)))
	if wApply.Code != http.StatusOK {
		t.Fatalf("apply uploaded wallpapers failed: %d %s", wApply.Code, wApply.Body.String())
	}
	pluginDir := filepath.Join(pluginsRoot, "ohlao-craft-themes")
	themeRaw := readFileString(filepath.Join(pluginDir, "themes", "ohlao-craft-active.json"))
	if !strings.Contains(themeRaw, `"assets/wallpaper.png"`) || !strings.Contains(themeRaw, `"assets/chat-wallpaper.png"`) {
		t.Fatalf("expected custom home & chat wallpapers in plugin theme:\n%s", themeRaw)
	}
	if strings.Contains(themeRaw, `"chatColumn"`) || exists(filepath.Join(pluginDir, "assets", "chat-column.svg")) {
		t.Fatalf("expected chatColumn omitted when chatColumnStyle=none:\n%s", themeRaw)
	}
}

func TestAGThemeActivateEndpointAndDisabledDetection(t *testing.T) {
	tmp := setupSkinTestEnv(t)
	pluginsRoot := filepath.Join(tmp, ".gemini", "config", "plugins")
	t.Setenv("AG_PLUGINS_DIR", pluginsRoot)

	// 构造含 2 个变体的已装主题插件
	plugDir := filepath.Join(pluginsRoot, "demo-trilogy")
	_ = os.MkdirAll(filepath.Join(plugDir, "themes"), 0o755)
	_ = os.WriteFile(filepath.Join(plugDir, "plugin.json"), []byte(`{"name":"demo-trilogy","displayName":"Demo Trilogy","version":"1.2.0"}`), 0o644)
	_ = os.WriteFile(filepath.Join(plugDir, "themes", "demo-dark.json"), []byte(`{
		"id": "demo-dark",
		"label": "Demo · Carbon",
		"mode": "dark",
		"seeds": { "background": "#1B1C20", "card": "#212329", "foreground": "#D4D7DF", "primary": "#7EB0FC" }
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(plugDir, "themes", "demo-light.json"), []byte(`{
		"id": "demo-light",
		"label": "Demo · Helium",
		"mode": "light",
		"seeds": { "background": "#F5F7FA", "card": "#FFFFFF", "foreground": "#1A1E29", "primary": "#2563EB" }
	}`), 0o644)

	// 写入 config.json 标明某插件 disabled，确认只读扫描识别 disabledInAg
	cfgPath := filepath.Join(filepath.Dir(pluginsRoot), "config.json")
	_ = os.WriteFile(cfgPath, []byte(`{"plugins":{"demo-trilogy":{"enabled":false}}}`), 0o644)

	actBody, _ := json.Marshal(map[string]any{
		"pluginId":   "demo-trilogy",
		"variantId":  "demo-dark",
		"syncOthers": false,
	})
	wAct := httptest.NewRecorder()
	apiSkinsAGThemeActivate(wAct, httptest.NewRequest(http.MethodPost, "/api/skins/agtheme/activate", bytes.NewReader(actBody)))
	if wAct.Code != http.StatusOK {
		t.Fatalf("activate failed: %d %s", wAct.Code, wAct.Body.String())
	}
	var resp struct {
		OK              bool              `json:"ok"`
		ActivePluginID  string            `json:"activePluginId"`
		ActiveVariantID string            `json:"activeVariantId"`
		VariantLabel    string            `json:"variantLabel"`
		DisabledInAG    bool              `json:"disabledInAg"`
		Guide           string            `json:"guide"`
		Palette         map[string]string `json:"palette"`
	}
	if err := json.Unmarshal(wAct.Body.Bytes(), &resp); err != nil || !resp.OK {
		t.Fatalf("unexpected activate response: err=%v body=%s", err, wAct.Body.String())
	}
	if resp.ActivePluginID != "demo-trilogy" || resp.ActiveVariantID != "demo-dark" || resp.VariantLabel != "Demo · Carbon" {
		t.Fatalf("unexpected active identity: %+v", resp)
	}
	if !resp.DisabledInAG || !strings.Contains(resp.Guide, "Demo · Carbon") {
		t.Fatalf("expected disabledInAg=true & guide referencing variant label, got %+v", resp)
	}
	if resp.Palette["background"] != "#1B1C20" || resp.Palette["mode"] != "dark" {
		t.Fatalf("expected dark palette #1B1C20, got %+v", resp.Palette)
	}
	// 激活外部 .agtheme 不得在 ohlao-craft-themes 中克隆出第二套重复主题
	if exists(filepath.Join(pluginsRoot, "ohlao-craft-themes", "themes", "ohlao-craft-active.json")) {
		t.Fatalf("activating third-party .agtheme must NOT mirror/duplicate into ohlao-craft-themes")
	}

	// 验证 catalog 返回持久化后的 activePluginId / activeVariantId
	wCat := httptest.NewRecorder()
	apiSkinsAGThemeCatalog(wCat, httptest.NewRequest(http.MethodGet, "/api/skins/agtheme/catalog", nil))
	if !strings.Contains(wCat.Body.String(), `"activePluginId":"demo-trilogy"`) || !strings.Contains(wCat.Body.String(), `"activeVariantId":"demo-dark"`) {
		t.Fatalf("catalog did not persist active agtheme state: %s", wCat.Body.String())
	}

	// 验证 /api/app/update 同时输出 updateAvailable 和 hasUpdate 兼容字段
	wUpd := httptest.NewRecorder()
	apiAppUpdateCheck(wUpd, httptest.NewRequest(http.MethodGet, "/api/app/update", nil))
	bodyUpd := wUpd.Body.String()
	if !strings.Contains(bodyUpd, `"updateAvailable":`) || !strings.Contains(bodyUpd, `"hasUpdate":`) {
		t.Fatalf("/api/app/update must emit both updateAvailable and hasUpdate: %s", bodyUpd)
	}
}
