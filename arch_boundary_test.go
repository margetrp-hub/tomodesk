package tomodesk_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const modPrefix = "github.com/margetrp-hub/tomodesk/"

// TestArchitectureLayerBoundaries enforces strict downward-only package dependencies
// via AST inspection so layers can never silently tangle again.
func TestArchitectureLayerBoundaries(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "frontend" || name == "node_modules" || name == "dist" || name == "assets" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(p)
		f, perr := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
		if perr != nil {
			t.Errorf("parse %s failed: %v", rel, perr)
			return nil
		}
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if !strings.HasPrefix(path, modPrefix) {
				continue
			}
			sub := strings.TrimPrefix(path, modPrefix)
			switch {
			case strings.HasPrefix(rel, "pkg/edition/"):
				t.Errorf("BOUNDARY VIOLATION: %s (public SDK contract) must not import internal/module package %q", rel, path)
			case strings.HasPrefix(rel, "internal/platform/"):
				if strings.HasPrefix(sub, "internal/core/") || strings.HasPrefix(sub, "internal/features/") || strings.HasPrefix(sub, "internal/transport/") || strings.HasPrefix(sub, "internal/runtime") || strings.HasPrefix(sub, "editions/") || strings.HasPrefix(sub, "cmd/") {
					t.Errorf("BOUNDARY VIOLATION: platform layer %s cannot import higher layer %q", rel, path)
				}
			case strings.HasPrefix(rel, "internal/core/"):
				if strings.HasPrefix(sub, "internal/features/") || strings.HasPrefix(sub, "internal/transport/") || strings.HasPrefix(sub, "internal/runtime") || strings.HasPrefix(sub, "editions/") || strings.HasPrefix(sub, "cmd/") {
					t.Errorf("BOUNDARY VIOLATION: core layer %s cannot import higher layer %q", rel, path)
				}
			case strings.HasPrefix(rel, "internal/features/"):
				if strings.HasPrefix(sub, "internal/transport/") || strings.HasPrefix(sub, "internal/runtime") || strings.HasPrefix(sub, "editions/") || strings.HasPrefix(sub, "cmd/") {
					t.Errorf("BOUNDARY VIOLATION: feature %s cannot import transport/runtime/editions/cmd %q", rel, path)
				}
			case strings.HasPrefix(rel, "internal/transport/"):
				if strings.HasPrefix(sub, "editions/") || strings.HasPrefix(sub, "cmd/") {
					t.Errorf("BOUNDARY VIOLATION: transport %s cannot import editions/cmd %q", rel, path)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
