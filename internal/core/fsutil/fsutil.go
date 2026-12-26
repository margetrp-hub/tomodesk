package fsutil

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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

// ReadFileString reads p into a string, returning empty string on error.
func ReadFileString(p string) string {
	b, _ := os.ReadFile(p)
	return string(b)
}

// BackupPath returns the conventional TomoDesk/OHLAO backup sibling path.
func BackupPath(p string) string {
	return p + ".bak-ohlao"
}

// CopyFile copies src to dst creating/truncating dst with 0644 permissions.
func CopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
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

// MarshalJSONPrettyNoEscape encodes v with 2-space indent without HTML escaping.
func MarshalJSONPrettyNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ReadJSONMap parses a UTF-8 (optional BOM) JSON object file into a map.
func ReadJSONMap(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("解析 JSON 失败 (%s): %w", filepath.Base(path), err)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

// WriteJSONMap pretty-prints m without HTML escaping and atomically writes it with 0600 permissions.
func WriteJSONMap(path string, m map[string]any) error {
	raw, err := MarshalJSONPrettyNoEscape(m)
	if err != nil {
		return err
	}
	return AtomicWriteFile(path, raw, 0o600)
}

// EnsureSubMap returns parent[key] as a map, creating and attaching it if absent.
func EnsureSubMap(parent map[string]any, key string) map[string]any {
	if v, ok := parent[key].(map[string]any); ok && v != nil {
		return v
	}
	child := map[string]any{}
	parent[key] = child
	return child
}
