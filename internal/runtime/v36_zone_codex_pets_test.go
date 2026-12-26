package runtime

import (
	"archive/zip"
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

func TestV36PlatformOrderPersistence(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)

	setMu.Lock()
	oldCfg := cfg
	cfg = settings{}
	setMu.Unlock()
	defer func() {
		setMu.Lock()
		cfg = oldCfg
		setMu.Unlock()
	}()

	body := bytes.NewBufferString(`{"order":["claude","codex","claude","nonexistent-xyz","antigravity"]}`)
	w := httptest.NewRecorder()
	apiPlatformOrder(w, httptest.NewRequest(http.MethodPost, "/api/platform/order", body))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", w.Code, w.Body.String())
	}
	var out struct {
		OK    bool     `json:"ok"`
		Order []string `json:"order"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || len(out.Order) != 3 || out.Order[0] != "claude" || out.Order[1] != "codex" || out.Order[2] != "antigravity" {
		t.Fatalf("unexpected sanitized order: %+v", out.Order)
	}

	// Verify apiState exposes platformOrder
	wState := httptest.NewRecorder()
	apiState(wState, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	var stateResp struct {
		PlatformOrder []string `json:"platformOrder"`
	}
	if err := json.Unmarshal(wState.Body.Bytes(), &stateResp); err != nil {
		t.Fatal(err)
	}
	if len(stateResp.PlatformOrder) != 3 || stateResp.PlatformOrder[0] != "claude" {
		t.Fatalf("expected apiState.platformOrder=[claude codex antigravity], got %+v", stateResp.PlatformOrder)
	}
}

func makeTestPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 20, G: 184, B: 166, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTestCodexPetZip(t *testing.T, prefix string, petJSON string, spriteName string, spriteData []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f1, err := zw.Create(prefix + "pet.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f1.Write([]byte(petJSON))
	f2, err := zw.Create(prefix + spriteName)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f2.Write(spriteData)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestV36CodexPetsImportListSpriteAndDelete(t *testing.T) {
	tmpHome := t.TempDir()
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("HOME", tmpHome)
	t.Setenv("CODEX_HOME", filepath.Join(tmpHome, "CodexCustom"))

	pngBytes := makeTestPNGBytes(t)
	petManifest := `{"id":"cyber-fox","displayName":"赛博狐狸","description":"Codex v2 测试宠","spriteVersionNumber":2,"spritesheetPath":"spritesheet.png"}`
	zipBytes := makeTestCodexPetZip(t, "cyber-fox/", petManifest, "spritesheet.png", pngBytes)

	// 1. Import ZIP
	payload, _ := json.Marshal(map[string]any{
		"zipBase64": base64.StdEncoding.EncodeToString(zipBytes),
		"fileName":  "cyber-fox.zip",
	})
	wImp := httptest.NewRecorder()
	apiCodexPetsImport(wImp, httptest.NewRequest(http.MethodPost, "/api/codex/pets/import", bytes.NewReader(payload)))
	if wImp.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", wImp.Code, wImp.Body.String())
	}

	// 2. List should find cyber-fox with v2 (11 rows)
	wList := httptest.NewRecorder()
	apiCodexPetsList(wList, httptest.NewRequest(http.MethodGet, "/api/codex/pets", nil))
	var listResp struct {
		OK        bool              `json:"ok"`
		Installed []codexPetItemDTO `json:"installed"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if !listResp.OK || len(listResp.Installed) != 1 || listResp.Installed[0].ID != "cyber-fox" || listResp.Installed[0].Rows != 11 {
		t.Fatalf("unexpected codex pets list: %+v", listResp)
	}

	// 3. Serve sprite PNG & block path traversal
	wSpr := httptest.NewRecorder()
	apiCodexPetsSprite(wSpr, httptest.NewRequest(http.MethodGet, "/api/codex/pets/sprite?id=cyber-fox", nil))
	if wSpr.Code != http.StatusOK || wSpr.Header().Get("Content-Type") != "image/png" || wSpr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unexpected sprite response: %d ct=%q", wSpr.Code, wSpr.Header().Get("Content-Type"))
	}
	wBad := httptest.NewRecorder()
	apiCodexPetsSprite(wBad, httptest.NewRequest(http.MethodGet, "/api/codex/pets/sprite?id=../../etc", nil))
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on path traversal, got %d", wBad.Code)
	}

	// 4. Reject invalid image magic
	badZip := makeTestCodexPetZip(t, "", petManifest, "spritesheet.png", []byte("<html>not-an-image</html>"))
	badPayload, _ := json.Marshal(map[string]any{"zipBase64": base64.StdEncoding.EncodeToString(badZip)})
	wBadImg := httptest.NewRecorder()
	apiCodexPetsImport(wBadImg, httptest.NewRequest(http.MethodPost, "/api/codex/pets/import", bytes.NewReader(badPayload)))
	if wBadImg.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for fake sprite bytes, got %d", wBadImg.Code)
	}

	// 5. Delete pet
	wDel := httptest.NewRecorder()
	apiCodexPetsDelete(wDel, httptest.NewRequest(http.MethodPost, "/api/codex/pets/delete", strings.NewReader(`{"id":"cyber-fox"}`)))
	if wDel.Code != http.StatusOK {
		t.Fatalf("delete failed: %d %s", wDel.Code, wDel.Body.String())
	}
	if _, err := os.Stat(filepath.Join(tmpHome, "CodexCustom", "pets", "cyber-fox")); !os.IsNotExist(err) {
		t.Fatalf("expected deleted pet folder to be removed")
	}
}

func TestV36AGRemoteCoverProxyGuard(t *testing.T) {
	for _, bad := range []string{
		"http://127.0.0.1/secret.png",
		"https://evil.example.com/x.png",
		"file:///etc/passwd",
		"",
	} {
		w := httptest.NewRecorder()
		apiSkinsAGThemeRemoteCover(w, httptest.NewRequest(http.MethodGet, "/api/skins/agtheme/remote-cover?url="+bad, nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for forbidden remote cover %q, got %d", bad, w.Code)
		}
	}
	if !isAllowedAGRemoteCoverURL("https://cdn.jsdelivr.net/gh/yuzhiqiang1993/antigravity-themes@main/themes/yuzhiqiang1993/antigravity-studio/assets/home-dark.svg") {
		t.Fatalf("expected antigravity-themes jsDelivr cover URL allowed")
	}
	if fb := remoteCoverFallbackURL("https://cdn.jsdelivr.net/gh/yuzhiqiang1993/antigravity-themes@main/a.svg"); !strings.HasPrefix(fb, "https://raw.githubusercontent.com/yuzhiqiang1993/antigravity-themes/main/") {
		t.Fatalf("unexpected fallback url: %q", fb)
	}
}
