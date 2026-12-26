package security

import (
	"path/filepath"
	"testing"
)

func TestPublicHTTPSGuardAndSafeResolve(t *testing.T) {
	for _, bad := range []string{
		"",
		"http://example.com/a.zip",
		"https://127.0.0.1/a.zip",
		"https://192.168.1.5/a.zip",
		"https://localhost:8443/a.zip",
		"https://user:pass@example.com/a.zip",
	} {
		if _, err := ValidatePublicHTTPSURL(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
	if _, err := ValidatePublicHTTPSURL("https://craft.nisoogo.cv/workshop-index.json"); err != nil {
		t.Fatalf("expected public https URL valid, got %v", err)
	}
	if !IsValidSHA256Hex("0ed4453a365ba870c840c4cb84444b05c75122f5d35a3c0ce88b1137db90f2f6") {
		t.Fatalf("expected valid sha256")
	}
	if IsValidSHA256Hex("not-a-sha") {
		t.Fatalf("expected invalid sha256 rejected")
	}

	root := t.TempDir()
	if _, err := SafeResolveWithin(root, "../../etc/passwd"); err == nil {
		t.Fatalf("expected path traversal rejected")
	}
	got, err := SafeResolveWithin(root, "pets/fox/spritesheet.webp")
	if err != nil || filepath.Base(got) != "spritesheet.webp" {
		t.Fatalf("expected valid resolved path, got %q err=%v", got, err)
	}
}
