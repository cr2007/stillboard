package views

import (
	"errors"
	"os/exec"
	"strings"
	"time"
)

// Kinds of a failed gh run, for the notices of the contributions and repos views.
const (
	GHOffline   = iota // any other failure, such as no network
	GHMissing          // gh is not installed
	GHNoLogin          // gh exits with code 4: no login
	GHRateLimit        // the answer or the error text names a rate limit
)

// ResetBy gives the GitHub rate limit reset time, at most 1 h after now: GitHub resets each hour, so a later time is
// wrong data, and it must not stop the fetches until a restart.
func ResetBy(reset, now time.Time) time.Time {
	if lim := now.Add(time.Hour); reset.After(lim) {
		return lim
	}
	return reset
}

// GHFailure sorts the error of a gh run. out is its standard output; the standard error of an exit error counts too.
func GHFailure(err error, out []byte) int {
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
	case strings.Contains(text, "rate limit") || strings.Contains(text, "rate_limited"):
		return GHRateLimit
	}
	return GHOffline
}
