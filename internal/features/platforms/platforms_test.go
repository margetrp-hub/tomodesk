package platforms

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
)

func TestRegistryAndAliases(t *testing.T) {
	if len(PlatformRegistry) < 10 {
		t.Fatalf("expected >=10 platforms in registry, got %d", len(PlatformRegistry))
	}
	for alias, want := range map[string]string{
		"claude-code":   "claude",
		"codex-desktop": "codex",
		"roo":           "roo-code",
		"factory":       "droid",
	} {
		if got := NormalizePlatformAlias(alias); got != want {
			t.Fatalf("NormalizePlatformAlias(%q) = %q, want %q", alias, got, want)
		}
	}
	if meta, ok := FindPlatformMeta("claude"); !ok || meta.ID != "claude" {
		t.Fatalf("FindPlatformMeta(claude) failed: %+v %v", meta, ok)
	}
}

func TestNormalizeGroupAndProto(t *testing.T) {
	if got := NormalizeSub2APIGroupPlatform("Claude"); got != "anthropic" {
		t.Fatalf("expected anthropic, got %q", got)
	}
	if got := NormalizePlatformProto("chat"); got != "openai" {
		t.Fatalf("expected openai, got %q", got)
	}
	if got := NormalizePlatformProto("responses"); got != "responses" {
		t.Fatalf("expected responses, got %q", got)
	}
}

func TestPatchCodexTOMLRoundTrip(t *testing.T) {
	orig := "model = \"o3\"\nmodel_provider = \"openai\"\n"
	patched := PatchCodexTOML(orig, "https://api.example.com", "gpt-5.3-codex", "", "", false)
	if ExtractTopLevelModelProvider(patched) != "ohlao" {
		t.Fatalf("expected ohlao provider, got %q", ExtractTopLevelModelProvider(patched))
	}
	restored := PatchCodexTOML(patched, "", "", "openai", "o3", true)
	if ExtractTopLevelModelProvider(restored) != "openai" {
		t.Fatalf("expected restored openai provider, got %q", ExtractTopLevelModelProvider(restored))
	}
}

func TestPlatformModeWithInjectedHost(t *testing.T) {
	state := coresettings.Settings{Mode: "gateway", PlatformModes: map[string]string{}}
	saved := false
	Configure(&appctx.Host{
		SettingsSnapshot: func() coresettings.Settings { return coresettings.CloneSettings(state) },
		UpdateSettings:   func(fn func(*coresettings.Settings)) { fn(&state) },
		SaveSettings:     func() { saved = true },
		ActiveMode:       func() string { return state.Mode },
	}, Deps{})
	SetPlatformMode("claude", "official")
	if !saved || PlatformMode("claude") != "official" {
		t.Fatalf("SetPlatformMode failed: saved=%v mode=%q", saved, PlatformMode("claude"))
	}
}

func TestUninstalledClientWithResidueConfigNotDetected(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "LocalAppData"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData"))
	t.Setenv("PATH", filepath.Join(home, "empty-bin"))
	t.Setenv("AG_OPENCLAW_BIN", "")
	t.Setenv("AG_QWEN_BIN", "")
	Configure(&appctx.Host{
		AppName: func() string { return "OHLAO" },
	}, Deps{})

	// Simulate leftover config residue after uninstalling OpenClaw & Qwen
	for _, rel := range []string{".openclaw/openclaw.json", ".qwen/settings.json"} {
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if DetectPlatformInstalled("openclaw") {
		t.Fatalf("openclaw must not be detected installed from leftover ~/.openclaw config alone")
	}
	if DetectPlatformInstalled("qwen") {
		t.Fatalf("qwen must not be detected installed from leftover ~/.qwen config alone")
	}
}
