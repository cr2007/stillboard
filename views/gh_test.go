package views

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestResetBy(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	if got := ResetBy(now.Add(20*time.Minute), now); !got.Equal(now.Add(20 * time.Minute)) {
		t.Errorf("a near reset changed: %v", got)
	}
	if got := ResetBy(now.AddDate(1, 0, 0), now); !got.Equal(now.Add(time.Hour)) {
		t.Errorf("a far reset: %v", got)
	}
}

func TestGHFailure(t *testing.T) {
	run := func(script string) error {
		_, err := exec.Command("sh", "-c", script).Output() // Output keeps stderr in the ExitError
		return err
	}
	for _, c := range []struct {
		name string
		err  error
		out  string
		want GHState
	}{
		{"not installed", fmt.Errorf("run: %w", exec.ErrNotFound), "", GHMissing},
		{"no login", run("exit 4"), "", GHNoLogin},
		{"rate limit on stderr only", run("echo 'API rate limit exceeded' >&2; exit 1"), "", GHRateLimit},
		{"graphql RATE_LIMITED", errors.New("graphql error"), `{"errors":[{"type":"RATE_LIMITED"}]}`, GHRateLimit},
		{"network", run("echo 'dial tcp: no route' >&2; exit 1"), "", GHOffline},
		{"bad credentials", run("echo 'gh: Bad credentials (HTTP 401)' >&2; exit 1"), "", GHNoLogin},
		{"401 in the answer", errors.New("exit status 1"), `{"message":"Bad credentials","status":"401"}`, GHNoLogin},
	} {
		if got := GHFailure(c.err, []byte(c.out)); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

// A short PATH has no gh: [GHPath] then looks in the Homebrew folders. PATH wins when it has gh.
func TestLookGH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fallback folders are Unix paths")
	}
	fake := func(dir string) string {
		p := filepath.Join(dir, "gh")
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	onPath, brew := t.TempDir(), t.TempDir()
	t.Setenv("PATH", t.TempDir())
	if got := lookGH(brew); got != "gh" {
		t.Errorf("gh nowhere: got %q, want %q", got, "gh")
	}
	want := fake(brew)
	if got := lookGH("/nonexistent", brew); got != want {
		t.Errorf("fallback: got %q, want %q", got, want)
	}
	t.Setenv("PATH", onPath)
	wantPath := fake(onPath)
	if got := lookGH(brew); got != wantPath {
		t.Errorf("PATH: got %q, want %q", got, wantPath)
	}
}

// RunGH runs gh through [GHPath]: a gh on PATH runs and its output comes back. Both gh views use it.
func TestRunGH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake gh is a shell script")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\necho \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	out, err := RunGH(context.Background(), "api")
	if err != nil || string(out) != "api\n" {
		t.Fatalf("got %q, %v", out, err)
	}
}

// A gh that hangs ends with the context: the fetch of a view does not wait for ever.
func TestRunGHHang(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake gh is a shell script")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	t0 := time.Now()
	if _, err := RunGH(ctx); err == nil || time.Since(t0) > 3*time.Second {
		t.Errorf("err %v after %v", err, time.Since(t0))
	}
}

// Windows gets no Homebrew folder: a path with no drive is under the current drive root, where another local user
// may plant a gh.exe.
func TestBrewDirs(t *testing.T) {
	brew := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	for goos, want := range map[string][]string{"darwin": brew, "linux": brew, "windows": nil} {
		if got := brewDirs(goos); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", goos, got, want)
		}
	}
}

// The notice replaces the data only when gh cannot work at all: a passing fault keeps the last data on the display.
func TestGHNotice(t *testing.T) {
	for s, want := range map[GHState]bool{GHOK: false, GHOffline: false, GHRateLimit: false, GHMissing: true, GHNoLogin: true} {
		if got := s.Notice(); (got != "") != want {
			t.Errorf("state %d: notice %q", s, got)
		}
	}
}
