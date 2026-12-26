package codexpets

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestCodexPetsStandaloneService(t *testing.T) {
	tmp := t.TempDir()
	svc := NewService(Deps{
		CodexHomeDir: func() string { return filepath.Join(tmp, "codex") },
		HomeDir:      func() string { return tmp },
		UserAgent:    func() string { return "TomoDesk-Test/1.2" },
	})

	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 56, G: 189, B: 248, A: 255})
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)

	var zBuf bytes.Buffer
	zw := zip.NewWriter(&zBuf)
	f1, _ := zw.Create("fox/pet.json")
	_, _ = f1.Write([]byte(`{"id":"fox","displayName":"Fox","spriteVersionNumber":2,"spritesheetPath":"spritesheet.png"}`))
	f2, _ := zw.Create("fox/spritesheet.png")
	_, _ = f2.Write(pngBuf.Bytes())
	_ = zw.Close()

	pet, err := svc.InstallFromZipBytes(zBuf.Bytes(), "fox.zip")
	if err != nil || pet.ID != "fox" || pet.Rows != 11 {
		t.Fatalf("InstallFromZipBytes failed: pet=%+v err=%v", pet, err)
	}

	w := httptest.NewRecorder()
	svc.HandleSprite(w, httptest.NewRequest(http.MethodGet, "/api/codex/pets/sprite?id=fox", nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected 200 image/png, got %d %q", w.Code, w.Header().Get("Content-Type"))
	}
}
