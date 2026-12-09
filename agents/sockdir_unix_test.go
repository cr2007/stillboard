//go:build !windows

package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A socket folder that other accounts can write, or a link, can hold a socket of another account.
func TestDialRefusesSharedFolder(t *testing.T) {
	dir := t.TempDir()
	open := filepath.Join(dir, "open")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := dial(t.Context(), filepath.Join(open, "tuios.sock")); err == nil || !strings.Contains(err.Error(), "other accounts can write") {
		t.Errorf("0777 folder: %v", err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if _, err := dial(t.Context(), filepath.Join(link, "tuios.sock")); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Errorf("link: %v", err)
	}
}
