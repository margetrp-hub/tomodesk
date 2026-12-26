package platforms

import (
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
