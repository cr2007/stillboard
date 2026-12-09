package views

import (
	"errors"
	"fmt"
	"os/exec"
	"testing"
)

func TestGHFailure(t *testing.T) {
	run := func(script string) error {
		_, err := exec.Command("sh", "-c", script).Output() // Output keeps stderr in the ExitError
		return err
	}
	for _, c := range []struct {
		name string
		err  error
		out  string
		want int
	}{
		{"not installed", fmt.Errorf("run: %w", exec.ErrNotFound), "", GHMissing},
		{"no login", run("exit 4"), "", GHNoLogin},
		{"rate limit on stderr only", run("echo 'API rate limit exceeded' >&2; exit 1"), "", GHRateLimit},
		{"graphql RATE_LIMITED", errors.New("graphql error"), `{"errors":[{"type":"RATE_LIMITED"}]}`, GHRateLimit},
		{"network", run("echo 'dial tcp: no route' >&2; exit 1"), "", GHOffline},
	} {
		if got := GHFailure(c.err, []byte(c.out)); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}
