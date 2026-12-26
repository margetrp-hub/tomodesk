package runtime

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestV34AGThemeAssetAndReceipt(t *testing.T) {
	tmpRoot := t.TempDir()
	pluginsDir := filepath.Join(tmpRoot, "plugins")
	pluginDir := filepath.Join(pluginsDir, "demo-real-cover")
	if err := os.MkdirAll(filepath.Join(pluginDir, "themes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pluginDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	svgContent := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="#1B1C20"/></svg>`
	if err := os.WriteFile(filepath.Join(pluginDir, "assets", "home.svg"), []byte(svgContent), 0o600); err != nil {
		t.Fatal(err)
	}
	themeJSON := `{
		"id": "demo-dark",
		"label": "Demo Dark",
		"mode": "dark",
		"seeds": { "background": "#1B1C20", "foreground": "#E5E7EB", "primary": "#3D6CD4" },
		"wallpapers": { "home": { "src": "assets/home.svg" } }
	}`
	if err := os.WriteFile(filepath.Join(pluginDir, "themes", "demo-dark.json"), []byte(themeJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AG_PLUGINS_DIR", pluginsDir)

	// 1. scanInstalledAGThemePlugins should emit local asset CoverURL
	plugins := scanInstalledAGThemePlugins()
	if len(plugins) != 1 || plugins[0].CoverURL == "" {
		t.Fatalf("expected installed plugin with coverUrl, got %+v", plugins)
	}

	// 2. GET /api/skins/agtheme/asset serves SVG with nosniff
	req := httptest.NewRequest(http.MethodGet, "/api/skins/agtheme/asset?pluginId=demo-real-cover&variantId=demo-dark", nil)
	w := httptest.NewRecorder()
	apiSkinsAGThemeAsset(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "image/svg+xml") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected asset response: code=%d ct=%q body=%q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}

	// 3. Path traversal / invalid pluginId rejected
	reqBad := httptest.NewRequest(http.MethodGet, "/api/skins/agtheme/asset?pluginId=../../etc", nil)
	wBad := httptest.NewRecorder()
	apiSkinsAGThemeAsset(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid pluginId, got %d", wBad.Code)
	}

	// 4. Receipt classifies instant / restart / manual_preset / skipped
	receipt := buildSkinApplyReceipt([]string{"vscode", "codex"}, []string{"cursor (未安装)"}, "Demo Dark", false)
	if len(receipt) < 4 {
		t.Fatalf("expected >=4 receipt items, got %+v", receipt)
	}
	statuses := map[string]string{}
	for _, it := range receipt {
		statuses[it.ID] = it.Status
	}
	if statuses["ohlao-assistant"] != "instant" || statuses["vscode"] != "instant" || statuses["codex"] != "restart" || statuses["antigravity"] != "manual_preset" || statuses["cursor"] != "skipped" {
		t.Fatalf("unexpected receipt statuses: %+v", statuses)
	}
}

func TestV34CustomMascotCRUDAndMascotPackMerge(t *testing.T) {
	tmpAppData := t.TempDir()
	t.Setenv("APPDATA", tmpAppData)
	t.Setenv("XDG_CONFIG_HOME", tmpAppData)

	// Generate valid 8x8 PNG
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 56, G: 189, B: 248, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	validDataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	// 1. Reject invalid magic bytes (e.g. HTML disguised as PNG)
	badPayload, _ := json.Marshal(map[string]any{
		"action":      "add",
		"name":        "BadPet",
		"imageBase64": base64.StdEncoding.EncodeToString([]byte("<html><script>alert(1)</script></html>")),
	})
	wBad := httptest.NewRecorder()
	apiPetCustomMascot(wBad, httptest.NewRequest(http.MethodPost, "/api/pet/custom-mascot", bytes.NewReader(badPayload)))
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-image magic bytes, got %d %s", wBad.Code, wBad.Body.String())
	}

	// 2. Add valid custom mascot
	addPayload, _ := json.Marshal(map[string]any{
		"action":      "add",
		"name":        "星尘猫",
		"roleTitle":   "测试搭档",
		"accent":      "#38BDF8",
		"greeting":    "喵呜测试通过！",
		"imageBase64": validDataURL,
	})
	wAdd := httptest.NewRecorder()
	apiPetCustomMascot(wAdd, httptest.NewRequest(http.MethodPost, "/api/pet/custom-mascot", bytes.NewReader(addPayload)))
	if wAdd.Code != http.StatusOK {
		t.Fatalf("add custom mascot failed: %d %s", wAdd.Code, wAdd.Body.String())
	}
	var addResp struct {
		OK     bool `json:"ok"`
		Mascot struct {
			ID string `json:"id"`
		} `json:"mascot"`
	}
	if err := json.Unmarshal(wAdd.Body.Bytes(), &addResp); err != nil || !addResp.OK || !strings.HasPrefix(addResp.Mascot.ID, "custom-") {
		t.Fatalf("unexpected add resp: %s", wAdd.Body.String())
	}

	// 3. GET /api/pet/mascot-pack merges custom mascot into members & customList
	wPack := httptest.NewRecorder()
	apiPetMascotPack(wPack, httptest.NewRequest(http.MethodGet, "/api/pet/mascot-pack", nil))
	if wPack.Code != http.StatusOK {
		t.Fatalf("mascot pack failed: %d", wPack.Code)
	}
	var packResp struct {
		Members    map[string]map[string]string `json:"members"`
		CustomList []map[string]any             `json:"customList"`
	}
	if err := json.Unmarshal(wPack.Body.Bytes(), &packResp); err != nil {
		t.Fatalf("decode mascot pack failed: %v", err)
	}
	if _, ok := packResp.Members[addResp.Mascot.ID]; !ok || len(packResp.CustomList) != 1 {
		t.Fatalf("expected custom mascot %s in mascot-pack, got customList=%d", addResp.Mascot.ID, len(packResp.CustomList))
	}

	// 4. Delete custom mascot cleanly
	delPayload, _ := json.Marshal(map[string]any{
		"action": "delete",
		"id":     addResp.Mascot.ID,
	})
	wDel := httptest.NewRecorder()
	apiPetCustomMascot(wDel, httptest.NewRequest(http.MethodPost, "/api/pet/custom-mascot", bytes.NewReader(delPayload)))
	if wDel.Code != http.StatusOK {
		t.Fatalf("delete custom mascot failed: %d %s", wDel.Code, wDel.Body.String())
	}
	if remaining := loadLocalCustomMascots(); len(remaining) != 0 {
		t.Fatalf("expected 0 custom mascots after delete, got %d", len(remaining))
	}
}

func TestV34NativeMemoryExcludesPbtxtAnnotations(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("HOME", tmpHome)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, "CodexHome"))

	// Create noisy Antigravity annotation .pbtxt (must be excluded)
	annDir := filepath.Join(tmpHome, ".gemini", "antigravity", "annotations")
	_ = os.MkdirAll(annDir, 0o755)
	_ = os.WriteFile(filepath.Join(annDir, "afa69d48-3bb2-4f74-87b2-a0594c3bd1ca.pbtxt"), []byte(`title:"Troubleshooting 403"`), 0o600)

	// Create genuine Codex persistent memory (must be included with title + excerpt)
	memDir := filepath.Join(tmpHome, "CodexHome", "memories")
	_ = os.MkdirAll(memDir, 0o755)
	_ = os.WriteFile(filepath.Join(memDir, "MEMORY.md"), []byte("# 项目核心记忆\n长期偏好使用 OHLao Craft UI。\n"), 0o600)

	_, items := collectNativeMemoryFiles()
	sawMemory := false
	for _, it := range items {
		if strings.HasSuffix(strings.ToLower(it.Name), ".pbtxt") || it.Kind == "annotation" {
			t.Fatalf("annotation pbtxt must NOT appear in native persistent memory: %+v", it)
		}
		if it.Name == "MEMORY.md" {
			sawMemory = true
			if it.Title == "" || it.Excerpt == "" {
				t.Fatalf("expected human title and excerpt on MEMORY.md, got %+v", it)
			}
		}
	}
	if !sawMemory {
		t.Fatalf("expected MEMORY.md in native memory items, got %+v", items)
	}
}
