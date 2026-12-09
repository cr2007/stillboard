//go:build linux

package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeBwrap(t *testing.T, out string, err error) {
	t.Helper()
	dir := t.TempDir()
	if e := os.WriteFile(filepath.Join(dir, "bwrap"), []byte("#!/bin/sh\n"), 0o755); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", dir)
	old := runBwrap
	runBwrap = func(context.Context, string, ...string) (string, error) { return out, err }
	t.Cleanup(func() { runBwrap = old })
}

func TestSandboxProblem(t *testing.T) {
	t.Setenv("WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS", "")
	blocked := errors.New("exit status 1")

	t.Run("ok", func(t *testing.T) {
		fakeBwrap(t, "", nil)
		if m := sandboxProblem(); m != "" {
			t.Fatalf("got %q", m)
		}
	})
	t.Run("blocked", func(t *testing.T) {
		fakeBwrap(t, "bwrap: setting up uid map: Permission denied", blocked)
		exe, _ := os.Executable()
		exe, _ = filepath.EvalSymlinks(exe)
		m := sandboxProblem()
		for _, want := range []string{exe, ".deb", "userns,", "WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1"} {
			if !strings.Contains(m, want) {
				t.Errorf("message lacks %q:\n%s", want, m)
			}
		}
	})
	t.Run("other failure", func(t *testing.T) {
		fakeBwrap(t, "bwrap: no such thing", blocked)
		if m := sandboxProblem(); m != "" {
			t.Fatalf("got %q", m)
		}
	})
	t.Run("bwrap missing", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if m := sandboxProblem(); m != "" {
			t.Fatalf("got %q", m)
		}
	})
	t.Run("env set", func(t *testing.T) {
		fakeBwrap(t, "setting up uid map", blocked)
		t.Setenv("WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS", "1")
		if m := sandboxProblem(); m != "" {
			t.Fatalf("got %q", m)
		}
	})
}
