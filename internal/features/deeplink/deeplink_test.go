package deeplink

import (
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	"github.com/margetrp-hub/tomodesk/internal/core/settings"
)

func TestParseConnectURITrustAndMasking(t *testing.T) {
	svc := NewService(&appctx.Host{
		ActiveEndpoint:   func() string { return "https://api.ohlaoai.com" },
		SettingsSnapshot: func() settings.Settings { return settings.Settings{} },
	}, Deps{
		PlatformDisplayName: func(pid string) (string, bool) {
			return pid, pid == "claude" || pid == "codex"
		},
	})

	p, err := svc.ParseConnectURI("ohlao://connect?key=sk-1234567890abcdef&endpoint=https://api.ohlaoai.com&apps=claudecode,codex&label=Main")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !p.Trusted || p.KeyMask != "sk-123••••cdef" || len(p.Apps) != 2 || p.Apps[0] != "claude" {
		t.Fatalf("unexpected parsed connect payload: %+v", p)
	}

	untrusted, err := svc.ParseConnectURI("ohlao://connect?key=sk-1234567890abcdef&endpoint=https://evil.example.org")
	if err != nil || untrusted.Trusted {
		t.Fatalf("expected untrusted third-party host, got err=%v trusted=%v", err, untrusted.Trusted)
	}
}
