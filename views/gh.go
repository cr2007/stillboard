package views

import (
	"errors"
	"os/exec"
	"strings"
)

// Kinds of a failed gh run, for the notices of the contributions and repos views.
const (
	GHOffline   = iota
	GHMissing   // gh is not installed
	GHNoLogin   // gh exits with code 4: no login
	GHRateLimit // the answer or the error text names a rate limit
)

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
