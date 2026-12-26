package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAtomicWriteFileAndExists(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "nested", "state.json")
	if Exists(dst) {
		t.Fatalf("expected file not to exist yet")
	}
	if err := AtomicWriteFile(dst, []byte(`{"ok":true}`), 0o600); err != nil {
		t.Fatalf("AtomicWriteFile failed: %v", err)
	}
	if !Exists(dst) {
		t.Fatalf("expected file to exist after AtomicWriteFile")
	}
	raw, err := os.ReadFile(dst)
	if err != nil || string(raw) != `{"ok":true}` {
		t.Fatalf("unexpected content: %q err=%v", string(raw), err)
	}
}
