package views

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// GHState is the result of the last gh run of the contributions or repos view.
type GHState int

// The states of [GHState]. [GHFailure] gives all but GHOK.
const (
	GHOK        GHState = iota // the run gave data
	GHOffline                  // any other failure, such as no network
	GHMissing                  // gh is not installed
	GHNoLogin                  // gh exits with code 4, or GitHub refuses the token (401)
	GHRateLimit                // the answer or the error text names a rate limit
)

// Bar gives the title bar text of a failed fetch, with the time at of the last good data when there is one. It is ""
// for a state with no such text.
func (s GHState) Bar(at, now time.Time) string {
	text := map[GHState]string{GHOffline: "offline", GHRateLimit: "rate limit"}[s]
	if text != "" && !at.IsZero() {
		text += ", data " + Stamp(at, now)
	}
	return text
}

// Notice gives the text that replaces the data when gh cannot work at all, else "".
func (s GHState) Notice() string {
	switch s {
	case GHMissing:
		return "Install the GitHub CLI (gh)"
	case GHNoLogin:
		return "Run gh auth login on this machine"
	}
	return ""
}

// GHRunner runs gh with args and gives its standard output. Tests give a fake one.
type GHRunner func(ctx context.Context, args ...string) ([]byte, error)

// RunGH is the [GHRunner] of the real gh from [GHPath]. The error of a failed run keeps the stderr text. gh keeps
// the token: stillboard never reads it.
func RunGH(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, GHPath(), args...)
	cmd.WaitDelay = 5 * time.Second // a child of gh that keeps the pipe open cannot hold the fetch after ctx ends
	return cmd.Output()
}

// ResetBy gives the GitHub rate limit reset time, at most 1 h after now: GitHub resets each hour, so a later time is
// wrong data, and it must not stop the fetches until a restart.
func ResetBy(reset, now time.Time) time.Time {
	if lim := now.Add(time.Hour); reset.After(lim) {
		return lim
	}
	return reset
}

// GHFailure sorts the error of a gh run. out is its standard output; the standard error of an exit error counts too.
func GHFailure(err error, out []byte) GHState {
	var ee *exec.ExitError
	isExit := errors.As(err, &ee)
	text := strings.ToLower(err.Error() + string(out))
	if isExit {
		text += strings.ToLower(string(ee.Stderr))
	}
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return GHMissing
	case isExit && ee.ExitCode() == 4:
		return GHNoLogin
	case strings.Contains(text, "bad credentials") || strings.Contains(text, "http 401"): // an expired or revoked token
		return GHNoLogin
	case strings.Contains(text, "rate limit") || strings.Contains(text, "rate_limited"):
		return GHRateLimit
	}
	return GHOffline
}

// GHPath gives the program to run for gh: the one on PATH, else one in a Homebrew folder (see brewDirs). When gh
// is nowhere, it gives "gh", and the run fails with [exec.ErrNotFound] (see [GHFailure]).
func GHPath() string { return lookGH(brewDirs(runtime.GOOS)...) }

// brewDirs gives the Homebrew folders of goos. An app that Finder starts on macOS can get a short PATH with no
// /opt/homebrew/bin, and MyGo does not widen PATH. Windows gets none: there these paths are under the current drive.
func brewDirs(goos string) []string {
	if goos == "darwin" || goos == "linux" {
		return []string{"/opt/homebrew/bin", "/usr/local/bin"}
	}
	return nil
}

// lookGH is [GHPath] with the fallback folders as arguments, for the test.
func lookGH(dirs ...string) string {
	if p, err := exec.LookPath("gh"); err == nil {
		return p
	}
	for _, d := range dirs {
		if p, err := exec.LookPath(filepath.Join(d, "gh")); err == nil {
			return p
		}
	}
	return "gh"
}
