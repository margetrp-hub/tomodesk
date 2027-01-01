package runtime

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestV35SinglePetMutualExclusion(t *testing.T) {
	// 1. 3D mode must enable mascot and disable Antigravity pixel composerPet
	d3 := normalizeSkinDIYConfig(skinDIYConfig{
		PetType:             "3d",
		MascotEnabled:       false,
		ComposerPetDisabled: false,
	})
	if d3.PetType != "3d" || !d3.MascotEnabled || !d3.ComposerPetDisabled {
		t.Fatalf("expected 3d mode to enforce mascotEnabled=true & composerPetDisabled=true, got %+v", d3)
	}

	// 2. Pixel mode must disable 3D mascot and enable composerPet
	dp := normalizeSkinDIYConfig(skinDIYConfig{
		PetType:             "pixel",
		PixelPetPluginID:    "antigravity-studio",
		MascotEnabled:       true,
		ComposerPetDisabled: true,
	})
	if dp.PetType != "pixel" || dp.MascotEnabled || dp.ComposerPetDisabled {
		t.Fatalf("expected pixel mode to enforce mascotEnabled=false & composerPetDisabled=false, got %+v", dp)
	}

	// 3. Off mode must disable both
	doff := normalizeSkinDIYConfig(skinDIYConfig{
		PetType:             "off",
		MascotEnabled:       true,
		ComposerPetDisabled: false,
	})
	if doff.PetType != "off" || doff.MascotEnabled || !doff.ComposerPetDisabled {
		t.Fatalf("expected off mode to disable both pets, got %+v", doff)
	}
}

func TestV35CustomMascotMP4AndVideoStream(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("APPDATA", tmp)
	t.Setenv("AG_APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("LOCALAPPDATA", tmp)

	// Minimal valid MP4 header ("ftyp" magic at offset 4)
	mp4Bytes := make([]byte, 128)
	mp4Bytes[3] = 0x18
	copy(mp4Bytes[4:8], "ftyp")
	copy(mp4Bytes[8:12], "mp42")
	b64 := "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(mp4Bytes)

	payload, _ := json.Marshal(map[string]any{
		"action":      "add",
		"name":        "测试动态3D宠",
		"roleTitle":   "60fps 伙伴",
		"accent":      "#0EA5E9",
		"petType":     "3d",
		"mediaBase64": b64,
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/pet/custom-mascot", bytes.NewReader(payload))
	apiPetCustomMascot(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on custom MP4 mascot upload, got %d: %s", rec.Code, rec.Body.String())
	}
	var addResp struct {
		OK     bool `json:"ok"`
		Mascot struct {
			ID        string `json:"id"`
			MediaKind string `json:"mediaKind"`
			VideoURL  string `json:"videoUrl"`
			PetType   string `json:"petType"`
		} `json:"mascot"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &addResp); err != nil || !addResp.OK {
		t.Fatalf("invalid add response: %s", rec.Body.String())
	}
	if addResp.Mascot.MediaKind != "video" || addResp.Mascot.PetType != "3d" || !strings.Contains(addResp.Mascot.VideoURL, "/api/pet/video") {
		t.Fatalf("unexpected mascot dto: %+v", addResp.Mascot)
	}

	// Verify /api/pet/mascot-pack exposes video route
	packRec := httptest.NewRecorder()
	apiPetMascotPack(packRec, httptest.NewRequest(http.MethodGet, "/api/pet/mascot-pack", nil))
	if packRec.Code != http.StatusOK {
		t.Fatalf("mascot-pack status %d", packRec.Code)
	}
	if !strings.Contains(packRec.Body.String(), addResp.Mascot.ID) {
		t.Fatalf("mascot-pack missing uploaded custom video member %s", addResp.Mascot.ID)
	}

	// Verify /api/pet/video streams video/mp4
	vidRec := httptest.NewRecorder()
	apiPetVideo(vidRec, httptest.NewRequest(http.MethodGet, "/api/pet/video?member="+addResp.Mascot.ID+"&state=idle", nil))
	if vidRec.Code != http.StatusOK {
		t.Fatalf("expected 200 streaming pet video, got %d: %s", vidRec.Code, vidRec.Body.String())
	}
	if ct := vidRec.Header().Get("Content-Type"); !strings.Contains(ct, "video/mp4") {
		t.Fatalf("expected video/mp4 content-type, got %q", ct)
	}

	// Verify path traversal rejection
	badRec := httptest.NewRecorder()
	apiPetVideo(badRec, httptest.NewRequest(http.MethodGet, "/api/pet/video?member=../secret&state=idle", nil))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on path traversal member, got %d", badRec.Code)
	}
}

func TestV35SplashVideosCatalog(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("APPDATA", tmp)
	t.Setenv("AG_APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("LOCALAPPDATA", tmp)

	splashDir := filepath.Join(tmp, "preset-videos")
	if err := os.MkdirAll(splashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mp4Buf := make([]byte, 8192)
	mp4Buf[3] = 0x18
	copy(mp4Buf[4:8], "ftyp")
	copy(mp4Buf[8:12], "isom")
	if err := os.WriteFile(filepath.Join(splashDir, "hajimi_starry_idol_1080p.mp4"), mp4Buf, 0o644); err != nil {
		t.Fatal(err)
	}

	// Configure splashVideoDir in ~/.gemini/antigravity/theme-patch/user/config.json
	agUserDir := filepath.Join(tmp, ".gemini", "antigravity", "theme-patch", "user")
	if err := os.MkdirAll(agUserDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgBytes, _ := json.Marshal(map[string]any{"splashVideoDir": splashDir})
	if err := os.WriteFile(filepath.Join(agUserDir, "config.json"), cfgBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	listRec := httptest.NewRecorder()
	apiSkinsSplashVideos(listRec, httptest.NewRequest(http.MethodGet, "/api/skins/splash-videos", nil))
	if listRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on splash-videos, got %d", listRec.Code)
	}
	if !strings.Contains(listRec.Body.String(), "hajimi_starry_idol_1080p.mp4") {
		t.Fatalf("expected splash video in list, got: %s", listRec.Body.String())
	}

	streamRec := httptest.NewRecorder()
	apiSkinsSplashVideo(streamRec, httptest.NewRequest(http.MethodGet, "/api/skins/splash-video?name=hajimi_starry_idol_1080p.mp4", nil))
	if streamRec.Code != http.StatusOK {
		t.Fatalf("expected 200 streaming splash video, got %d", streamRec.Code)
	}
	if ct := streamRec.Header().Get("Content-Type"); !strings.Contains(ct, "video/mp4") {
		t.Fatalf("expected video/mp4, got %q", ct)
	}

	badRec := httptest.NewRecorder()
	apiSkinsSplashVideo(badRec, httptest.NewRequest(http.MethodGet, "/api/skins/splash-video?name=..\\evil.mp4", nil))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad splash video name, got %d", badRec.Code)
	}
}

func TestV351DesktopOverlayAutoMigration(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("APPDATA", tmp)
	t.Setenv("AG_APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("LOCALAPPDATA", tmp)

	// Legacy skin-diy.json created before v3.5.0 (no desktopOverlay key)
	legacy := []byte(`{"packId":"muse","mascotEnabled":true,"mascotMember":"hajimi","migratedV26Default":true}`)
	p := skinDIYFilePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, legacy, 0o600); err != nil {
		t.Fatal(err)
	}

	// First load must auto-enable DesktopOverlay & mark MigratedV35DesktopOverlay
	loaded := loadSkinDIYConfig()
	if !loaded.DesktopOverlay || !loaded.MigratedV35DesktopOverlay {
		t.Fatalf("expected legacy config to auto-enable DesktopOverlay, got %+v", loaded)
	}

	// User explicitly disables DesktopOverlay -> subsequent load must respect false
	loaded.DesktopOverlay = false
	if _, err := saveSkinDIYConfig(loaded); err != nil {
		t.Fatal(err)
	}
	reloaded := loadSkinDIYConfig()
	if reloaded.DesktopOverlay {
		t.Fatalf("expected explicit DesktopOverlay=false to persist, got true")
	}
}
