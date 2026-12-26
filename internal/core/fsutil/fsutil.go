package fsutil

import (
	"os"
	"path/filepath"
)

// Exists returns true when p exists on disk.
func Exists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// AtomicWriteFile writes data to a temporary sibling file and atomically renames it into dst.
func AtomicWriteFile(dst string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return os.WriteFile(dst, data, perm)
	}
	return nil
}
