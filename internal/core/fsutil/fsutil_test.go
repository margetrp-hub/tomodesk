package fsutil

import (
	"path/filepath"
	"testing"
)

func TestJSONMapAndBackupHelpers(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "cfg.json")
	if BackupPath(p) != p+".bak-ohlao" {
		t.Fatalf("unexpected backup path: %s", BackupPath(p))
	}
	m := map[string]any{"url": "https://a.example?x=1&y=2"}
	EnsureSubMap(m, "nested")["k"] = "v"
	if err := WriteJSONMap(p, m); err != nil {
		t.Fatal(err)
	}
	if !Exists(p) {
		t.Fatal("expected written file to exist")
	}
	got, err := ReadJSONMap(p)
	if err != nil || got["url"] != "https://a.example?x=1&y=2" {
		t.Fatalf("unexpected ReadJSONMap: %v %v", got, err)
	}
}
