package structure_test

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestTestsRemainSeparateFromImplementation(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if skipDirectory(root, path, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(entry.Name(), "_test.go") || strings.HasSuffix(entry.Name(), ".test.mjs") {
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			t.Errorf("move test to the matching directory under tests/: %s", relative)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// skipDirectory keeps generated files, fixtures and the canonical test tree out of the scan.
func skipDirectory(root, path, name string) bool {
	if path == root {
		return false
	}
	if path == filepath.Join(root, "tests") || strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "node_modules", "vendor", "dist", "testdata":
		return true
	default:
		return false
	}
}
