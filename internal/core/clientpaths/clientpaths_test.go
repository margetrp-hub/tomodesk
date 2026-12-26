package clientpaths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClientPathOverridesAndBackup(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(tmp, "cx"))
	if CodexHomeDir() != filepath.Join(tmp, "cx") {
		t.Fatalf("unexpected CodexHomeDir: %s", CodexHomeDir())
	}
	src := filepath.Join(tmp, "a.json")
	_ = os.WriteFile(src, []byte(`{"ok":true}`), 0o600)
	if err := BackupOnce0600(src); err != nil {
		t.Fatal(err)
	}
	if !HasBackup(src) {
		t.Fatal("expected backup file to exist")
	}
}
