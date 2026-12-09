package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRuntimeDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes on Windows; Run calls runtimeDir on Linux only")
	}
	private, open := filepath.Join(t.TempDir(), "p"), filepath.Join(t.TempDir(), "o")
	if err := os.Mkdir(private, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	runtimeDir(open)
	if got := os.Getenv("XDG_RUNTIME_DIR"); got != "" {
		t.Fatalf("a 0755 folder was used: %q", got)
	}
	runtimeDir(private)
	if got := os.Getenv("XDG_RUNTIME_DIR"); got != private {
		t.Fatalf("got %q, want %q", got, private)
	}
	runtimeDir(open) // a value that is set stays
	if got := os.Getenv("XDG_RUNTIME_DIR"); got != private {
		t.Fatalf("a set value changed to %q", got)
	}
}
