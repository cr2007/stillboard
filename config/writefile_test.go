package config

import (
	"os"
	"path/filepath"
	"testing"
)

// A WriteFile that fails at the rename removes its temp file, so no stray copy of the data (the API key file goes
// through WriteFile) stays.
func TestWriteFileFailedRename(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	if err := os.Mkdir(p, 0o700); err != nil { // a folder in the way makes the rename fail
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(p, []byte("secret")); err == nil {
		t.Fatal("WriteFile over a folder = nil, want an error")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}
