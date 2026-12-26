package memory

import "testing"

func TestNormalizeStatuslineThemeAndRedactSecrets(t *testing.T) {
	if NormalizeStatuslineTheme("NORD") != "nord" || NormalizeStatuslineTheme("unknown") != "obsidian" {
		t.Fatal("unexpected NormalizeStatuslineTheme")
	}
	redacted := RedactDiagnosticSecrets("key=sk-1234567890abcdef123456")
	if redacted == "key=sk-1234567890abcdef123456" {
		t.Fatalf("expected secret redacted, got %q", redacted)
	}
}
