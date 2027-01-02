package platforms

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ohlao/tomodesk/internal/core/appctx"
	coresettings "github.com/ohlao/tomodesk/internal/core/settings"
)

func TestHandlePlatformLaunchConfigRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))

	fakeBin := filepath.Join(home, "custom-codex.exe")
	if err := os.WriteFile(fakeBin, []byte("bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	state := coresettings.Settings{}
	prevHost := host
	Configure(&appctx.Host{
		HomeDir:          func() string { return home },
		SettingsSnapshot: func() coresettings.Settings { return coresettings.CloneSettings(state) },
		UpdateSettings:   func(fn func(*coresettings.Settings)) { fn(&state) },
		SaveSettings:     func() {},
	}, Deps{})
	t.Cleanup(func() { Configure(prevHost, Deps{}) })

	payload, _ := json.Marshal(map[string]any{
		"platform":      "codex",
		"customPath":    fakeBin,
		"contextWindow": 200000,
		"defaultModel":  "gpt-5.4",
	})
	rec := httptest.NewRecorder()
	HandlePlatformLaunchConfig(rec, httptest.NewRequest(http.MethodPost, "/api/platform/launch-config", strings.NewReader(string(payload))))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST launch-config failed: %d %s", rec.Code, rec.Body.String())
	}
	if got := DetectPlatformExecutable("codex"); got != fakeBin {
		t.Fatalf("expected custom executable %q, got %q", fakeBin, got)
	}
	if gotCtx := readCodexContextWindow(); gotCtx != 200000 {
		t.Fatalf("expected codex contextWindow=200000, got %d", gotCtx)
	}

	// Reset context window back to official (0) and clear custom path
	resetBody := `{"platform":"codex","customPath":"","contextWindow":0}`
	rec2 := httptest.NewRecorder()
	HandlePlatformLaunchConfig(rec2, httptest.NewRequest(http.MethodPost, "/api/platform/launch-config", strings.NewReader(resetBody)))
	if rec2.Code != http.StatusOK || readCodexContextWindow() != 0 {
		t.Fatalf("reset launch-config failed: %d %s ctx=%d", rec2.Code, rec2.Body.String(), readCodexContextWindow())
	}
}
