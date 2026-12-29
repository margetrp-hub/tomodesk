package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVaultMemoryCRUDAndFrontmatter(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("AG_APPDATA", tmp)

	saved, err := SaveVaultMemory(VaultMemoryItem{
		Title:    "Go 编码偏好",
		Category: "preference",
		Scope:    "global",
		Content:  "优先使用标准库，参考 [[项目架构规范]] 与 #golang 约定。",
		Tags:     []string{"规范"},
		Pinned:   true,
	})
	if err != nil {
		t.Fatalf("SaveVaultMemory failed: %v", err)
	}
	if !strings.HasSuffix(saved.Path, ".md") {
		t.Fatalf("expected .md file, got %s", saved.Path)
	}
	if len(saved.Links) != 1 || saved.Links[0] != "项目架构规范" {
		t.Fatalf("expected wikilink parsed, got %+v", saved.Links)
	}

	items, dir := ListVaultMemories()
	if len(items) != 1 || dir == "" {
		t.Fatalf("expected 1 vault item in %s, got %d", dir, len(items))
	}
	if items[0].Title != "Go 编码偏好" || !items[0].Pinned {
		t.Fatalf("roundtrip mismatch: %+v", items[0])
	}

	// Path traversal rejection
	if err := DeleteVaultMemory("../escape"); err == nil {
		t.Fatal("expected traversal ID to fail")
	}
	if err := DeleteVaultMemory(saved.ID); err != nil {
		t.Fatalf("DeleteVaultMemory failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, saved.ID+".md")); !os.IsNotExist(err) {
		t.Fatalf("expected deleted file to not exist")
	}
}
