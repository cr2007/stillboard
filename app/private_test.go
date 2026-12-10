package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes on Windows")
	}
	cfg := filepath.Join(t.TempDir(), "stillboard")
	logs := filepath.Join(cfg, "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil { // as MyGo makes them
		t.Fatal(err)
	}
	private(cfg, logs)
	for _, p := range []string{cfg, logs} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v", p, fi.Mode(), err)
		}
	}
	if fi, err := os.Stat(filepath.Join(logs, "crash.log")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("crash.log: %v %v", fi, err)
	}
}
