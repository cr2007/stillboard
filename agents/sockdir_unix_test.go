//go:build !windows

package agents

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A socket folder that other accounts can open, or a link, can hold a socket of another account.
func TestDialRefusesSharedFolder(t *testing.T) {
	dir := t.TempDir()
	open := filepath.Join(dir, "open")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := dial(t.Context(), filepath.Join(open, "tuios.sock")); err == nil || !strings.Contains(err.Error(), "other accounts can open") {
		t.Errorf("0777 folder: %v", err)
	}
	if err := os.Chmod(open, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := dial(t.Context(), filepath.Join(open, "tuios.sock")); err == nil || !strings.Contains(err.Error(), "other accounts can open") {
		t.Errorf("0750 folder: %v", err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if _, err := dial(t.Context(), filepath.Join(link, "tuios.sock")); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Errorf("link: %v", err)
	}
}

// /run/user/UID counts only when it is a private folder of this user, and never on macOS.
func TestSocketPathRunUser(t *testing.T) {
	root := t.TempDir()
	defer func(old string) { runUserRoot = old }(runUserRoot)
	runUserRoot = root
	uid := strconv.Itoa(os.Getuid())
	getenv := func(string) string { return "" }
	tmp := filepath.Join("/tmp", "tuios-"+uid, "tuios.sock")
	if got := socketPath("linux", getenv); got != tmp {
		t.Errorf("no /run/user: got %q", got)
	}
	run := filepath.Join(root, uid)
	if err := os.Mkdir(run, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := socketPath("linux", getenv); got != filepath.Join(run, "tuios", "tuios.sock") {
		t.Errorf("private /run/user: got %q", got)
	}
	if got := socketPath("darwin", getenv); got != tmp {
		t.Errorf("macOS: got %q", got)
	}
	if err := os.Chmod(run, 0o750); err != nil {
		t.Fatal(err)
	}
	if got := socketPath("linux", getenv); got != tmp {
		t.Errorf("open /run/user: got %q", got)
	}
}

// A missing folder is refused. If it passed, another account could make it after the check and before the connect.
func TestPrivateDirMissing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "none")
	if err := privateDir(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing folder: %v", err)
	}
	if _, err := dial(t.Context(), filepath.Join(dir, "tuios.sock")); err == nil || !strings.Contains(err.Error(), "tuios is not running") {
		t.Errorf("dial: %v", err)
	}
}
