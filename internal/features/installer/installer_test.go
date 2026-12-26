package installer

import (
	"strings"
	"testing"
)

func TestCatalogLookupAndSecretScrub(t *testing.T) {
	ids := SortedBootstrapAppIDs()
	if len(ids) < 15 {
		t.Fatalf("expected >=15 bootstrap catalog items, got %d", len(ids))
	}
	item, ok := LookupBootstrapCatalogItem("claude")
	if !ok || item.AppID != "claude" {
		t.Fatalf("expected claude catalog item, got %+v %v", item, ok)
	}
	scrubbed := ScrubBootstrapSecret("err Bearer abcdefgh123456 sk-secret12345678", "my-extra-secret")
	if strings.Contains(scrubbed, "sk-secret12345678") || strings.Contains(scrubbed, "abcdefgh123456") {
		t.Fatalf("secret not scrubbed: %q", scrubbed)
	}
}

func TestValidateBootstrapHTTPSURL(t *testing.T) {
	if _, err := ValidateBootstrapHTTPSURL("https://nodejs.org/dist/index.json"); err != nil {
		t.Fatalf("expected nodejs.org allowed: %v", err)
	}
	if _, err := ValidateBootstrapHTTPSURL("http://evil.example.com/a.exe"); err == nil {
		t.Fatalf("expected non-whitelisted http url rejected")
	}
}
