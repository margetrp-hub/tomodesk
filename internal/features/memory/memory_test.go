package memory

import "testing"

func TestNormalizeStatuslineThemeAndRedactSecrets(t *testing.T) {
	if NormalizeStatuslineTheme("NORD") != "nord" || NormalizeStatuslineTheme("unknown") != "obsidian" {
		t.Fatal("unexpected NormalizeStatuslineTheme")
	}
	redacted := RedactDiagnosticSecrets("key=sk-1234567890abcdef123456") // gitleaks:allow
	if redacted == "key=sk-1234567890abcdef123456" { // gitleaks:allow
		t.Fatalf("expected secret redacted, got %q", redacted)
	}
}
