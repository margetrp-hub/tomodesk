package accounts

import (
	"testing"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	coresettings "github.com/margetrp-hub/tomodesk/internal/core/settings"
)

func TestAccountsSiteWhitelistAndSSRFBlock(t *testing.T) {
	svc := NewService(&appctx.Host{
		OfficialAccountSites: func() []string { return []string{"https://ohlaoai.com"} },
		OfficialAccountHosts: func() map[string]bool { return map[string]bool{"ohlaoai.com": true} },
		SettingsSnapshot: func() coresettings.Settings {
			return coresettings.Settings{CustomSites: []string{"https://relay.example.com"}}
		},
	}, Deps{})

	if got, err := svc.ValidateSiteURL("HTTPS://OHLAOAI.COM/"); err != nil || got != "https://ohlaoai.com" {
		t.Fatalf("expected official site allowed, got (%q, %v)", got, err)
	}
	if got, err := svc.ValidateSiteURL("https://relay.example.com"); err != nil || got != "https://relay.example.com" {
		t.Fatalf("expected custom site allowed, got (%q, %v)", got, err)
	}
	if _, err := svc.ValidateSiteURL("http://127.0.0.1:8080"); err == nil {
		t.Fatal("expected loopback URL blocked")
	}
}
