package pet

import (
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
)

func TestSynthesizeSoundWAVHeader(t *testing.T) {
	wav := SynthesizeOHLAOSoundWAV("arcade", "task_done")
	if len(wav) <= 44 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		t.Fatalf("invalid WAV bytes generated: len=%d", len(wav))
	}
}

func TestFormatBannerPlainAndColor(t *testing.T) {
	Configure(&appctx.Host{Version: func() string { return "1.4.0" }})
	plain := FormatOHLAOBanner(LocalBannerSoundDIYPrefs{
		CLIBannerStyle: "minimal",
		PackID:         "muse",
	}, false)
	if plain == "" {
		t.Fatal("expected non-empty banner")
	}
}
