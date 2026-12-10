package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"pgregory.net/rapid"
)

// Class: a file or folder that other accounts can open (see docs/bug-classes.md).
// Rule: for any mode that MyGo or an old install left, private makes the config and log folders 0700 and crash.log
// 0600, and runtimeDir takes a runtime folder only when it is 0700.

func TestPrivateProp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes on Windows")
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	rapid.Check(t, func(t *rapid.T) {
		root, err := os.MkdirTemp("", "stillboard-private-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(root)
		cfg := filepath.Join(root, "stillboard")
		logs := filepath.Join(cfg, "logs")
		mode := func(name string) os.FileMode { return os.FileMode(0o700 | rapid.IntRange(0, 0o77).Draw(t, name)) }
		if rapid.Bool().Draw(t, "exists") {
			os.MkdirAll(logs, 0o700)
			if rapid.Bool().Draw(t, "crash.log") {
				os.WriteFile(filepath.Join(logs, "crash.log"), nil, 0o600)
				os.Chmod(filepath.Join(logs, "crash.log"), mode("crash.log mode")&0o666|0o600)
			}
			os.Chmod(logs, mode("logs mode"))
			os.Chmod(cfg, mode("config mode"))
		}
		private(cfg, logs)
		for p, want := range map[string]os.FileMode{cfg: 0o700, logs: 0o700, filepath.Join(logs, "crash.log"): 0o600} {
			if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
				t.Fatalf("%s: mode %v, %v; want %o", p, fi.Mode(), err, want)
			}
		}
		run := mode("runtime mode")
		os.Chmod(root, run)
		runtimeDir(root)
		if got := os.Getenv("XDG_RUNTIME_DIR"); (got == root) != (run == 0o700) {
			t.Fatalf("runtime folder mode %o: XDG_RUNTIME_DIR %q", run, got)
		}
		os.Setenv("XDG_RUNTIME_DIR", "")
		os.Chmod(root, 0o700)
	})
}
