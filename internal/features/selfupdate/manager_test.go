package selfupdate

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCompareSemverSimple(t *testing.T) {
	if CompareSemverSimple("1.2.1", "1.3.0") >= 0 {
		t.Fatal("expected 1.2.1 < 1.3.0")
	}
	if CompareSemverSimple("v1.3.0", "1.3.0") != 0 {
		t.Fatal("expected v1.3.0 == 1.3.0")
	}
	if CompareSemverSimple("2.0.0", "1.9.9") <= 0 {
		t.Fatal("expected 2.0.0 > 1.9.9")
	}
	if CompareSemverSimple("26.1229.2", "26.1229.3") >= 0 {
		t.Fatal("expected CalVer 26.1229.2 < 26.1229.3")
	}
}

func TestStageTauriUpgradePortableZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"OHLAO 助手.exe":         "NEW_SHELL_BINARY",
		"runtime/ohlao-core.exe": "NEW_CORE_BINARY",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipBytes := buf.Bytes()
	sum := sha256.Sum256(zipBytes)
	shaHex := hex.EncodeToString(sum[:])

	assetKey := runtime.GOOS + "-" + runtime.GOARCH + "-tauri-portable"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			_ = json.NewEncoder(w).Encode(Manifest{
				Version: "26.1230.1",
				Assets: map[string]AssetSpec{
					assetKey: {
						Filename: "portable.zip",
						URL:      srv.URL + "/portable.zip",
						Bytes:    int64(len(zipBytes)),
						SHA256:   shaHex,
					},
				},
			})
		case "/portable.zip":
			_, _ = w.Write(zipBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	installDir := t.TempDir()
	shellExe := filepath.Join(installDir, "ohlao-assistant.exe")
	coreExe := filepath.Join(installDir, "ohlao-core.exe")
	_ = os.WriteFile(shellExe, []byte("OLD_SHELL"), 0o755)
	_ = os.WriteFile(coreExe, []byte("OLD_CORE"), 0o755)

	mgr := NewManager(Config{
		CurrentVersion: func() string { return "26.1229.2" },
		UpdateURL:      func() string { return srv.URL + "/latest.json" },
	})
	man, err := mgr.FetchManifest()
	if err != nil || man == nil {
		t.Fatalf("FetchManifest failed: %v", err)
	}
	staged, err := mgr.StageTauriUpgrade(man, shellExe, coreExe)
	if err != nil {
		t.Fatalf("StageTauriUpgrade failed: %v", err)
	}
	if staged.Kind != "portable" || staged.NewVersion != "26.1230.1" {
		t.Fatalf("unexpected staged result: %+v", staged)
	}
	if !strings.HasPrefix(filepath.Base(staged.StagingDir), ".update-staging-") {
		t.Fatalf("unexpected staging dir: %s", staged.StagingDir)
	}
	gotShell, err := os.ReadFile(staged.ShellPath)
	if err != nil || string(gotShell) != "NEW_SHELL_BINARY" {
		t.Fatalf("staged shell mismatch: %q %v", string(gotShell), err)
	}
	gotCore, err := os.ReadFile(staged.CorePath)
	if err != nil || string(gotCore) != "NEW_CORE_BINARY" {
		t.Fatalf("staged core mismatch: %q %v", string(gotCore), err)
	}
}

func TestHandleSelfUpgradeBlockedInTauriMode(t *testing.T) {
	t.Setenv("OHLAO_SHELL_KIND", "tauri")
	mgr := NewManager(Config{CurrentVersion: func() string { return "26.1229.2" }})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/app/upgrade", nil)
	mgr.HandleSelfUpgrade(rec, req)
	if !strings.Contains(rec.Body.String(), "stage-tauri-update") {
		t.Fatalf("expected tauri guard error, got: %s", rec.Body.String())
	}
}
