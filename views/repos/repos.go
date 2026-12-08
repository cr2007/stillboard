// Package repos is the repositories view: a board-style list of active public repositories, failing CI first.
package repos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/views"
)

func init() {
	views.Register("repos", func(cfg config.View, _ string) views.View {
		return New(Config{Private: cfg.Private, ActiveDays: cfg.ActiveDays}, ExecRunner)
	})
}

// Config holds the options of the view. The config package maps config.json to it.
type Config struct {
	Private    bool // show private repositories too
	ActiveDays int  // show repositories pushed in the last N days: 1 to 365, 0 means 30
}

// Runner runs gh with args and gives its standard output. Tests give a fake one.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// ExecRunner runs the real gh binary. gh keeps the token: stillboard never reads it.
func ExecRunner(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "gh", args...).Output()
}

type ci int

const (
	ciNone ci = iota
	ciPass
	ciRun
	ciFail
)

type repo struct {
	name, lang string
	ci         ci
	stars      int
	issues     int
	prs        int
	pushed     time.Time
}

type state int

const (
	stOK state = iota
	stOffline
	stRate
	stNoGH   // gh is not installed
	stNoAuth // gh is not logged in
)

const (
	every = 15 * time.Minute
	query = `query {
  rateLimit { remaining resetAt }
  viewer {
    repositories(first: 40, ownerAffiliations: OWNER, isFork: false, orderBy: {field: PUSHED_AT, direction: DESC}) {
      nodes {
        name isPrivate isFork isArchived stargazerCount pushedAt
        primaryLanguage { name }
        issues(states: OPEN) { totalCount }
        pullRequests(states: OPEN) { totalCount }
        defaultBranchRef { target { ... on Commit { statusCheckRollup { state } } } }
      }
    }
  }
}`
)

// View is the repositories view. It satisfies the views.View interface by its method set.
type View struct {
	cfg Config
	run Runner

	mu      sync.Mutex
	repos   []repo
	have    bool      // a fetch gave data
	dataAt  time.Time // time of the last good data
	changed time.Time // time of the last fetch that changed the data: "updated" shows it, so a fetch with the same data paints the same frame
	tried   time.Time // time of the last fetch try
	retryAt time.Time // set by a rate limit: the next try
	st      state
}

// New makes the view. It limits ActiveDays to 1..365 (0 means 30).
func New(cfg Config, run Runner) *View {
	switch {
	case cfg.ActiveDays == 0:
		cfg.ActiveDays = 30
	case cfg.ActiveDays < 1:
		cfg.ActiveDays = 1
	case cfg.ActiveDays > 365:
		cfg.ActiveDays = 365
	}
	return &View{cfg: cfg, run: run}
}

func (v *View) Name() string { return "repos" }

type node struct {
	Name            string
	IsPrivate       bool
	IsFork          bool
	IsArchived      bool
	StargazerCount  int
	PushedAt        time.Time
	PrimaryLanguage *struct{ Name string }
	Issues          struct{ TotalCount int }
	PullRequests    struct{ TotalCount int }
	DefaultBranch   *struct {
		Target struct {
			StatusCheckRollup *struct{ State string }
		}
	} `json:"defaultBranchRef"`
}

type reply struct {
	Data struct {
		RateLimit struct {
			Remaining int
			ResetAt   time.Time
		}
		Viewer struct {
			Repositories struct{ Nodes []node }
		}
	}
	Errors []struct{ Type, Message string }
}

func ciOf(s string) ci {
	switch s {
	case "SUCCESS":
		return ciPass
	case "FAILURE", "ERROR":
		return ciFail
	case "PENDING", "EXPECTED":
		return ciRun
	}
	return ciNone
}

// build filters the nodes and sorts them: failing CI first, then the newest push.
func build(nodes []node, cfg Config, now time.Time) []repo {
	limit := now.Add(-time.Duration(cfg.ActiveDays) * 24 * time.Hour)
	var out []repo
	for _, n := range nodes {
		if n.IsFork || n.IsArchived || (n.IsPrivate && !cfg.Private) || n.PushedAt.Before(limit) {
			continue
		}
		r := repo{name: n.Name, stars: n.StargazerCount, issues: n.Issues.TotalCount, prs: n.PullRequests.TotalCount, pushed: n.PushedAt}
		if n.PrimaryLanguage != nil {
			r.lang = n.PrimaryLanguage.Name
		}
		if n.DefaultBranch != nil && n.DefaultBranch.Target.StatusCheckRollup != nil {
			r.ci = ciOf(n.DefaultBranch.Target.StatusCheckRollup.State)
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if fi, fj := out[i].ci == ciFail, out[j].ci == ciFail; fi != fj {
			return fi
		}
		return out[i].pushed.After(out[j].pushed)
	})
	return out
}

// Fetch gets new data. On an error it keeps the last good data and sets the failure state.
func (v *View) Fetch(ctx context.Context, now time.Time) error {
	out, err := v.run(ctx, "api", "graphql", "--hostname", "github.com", "-f", "query="+query)
	v.mu.Lock()
	defer v.mu.Unlock()
	v.tried = now
	v.retryAt = time.Time{}
	var r reply
	if err == nil {
		if err = json.Unmarshal(out, &r); err == nil && len(r.Errors) > 0 {
			err = errors.New(r.Errors[0].Message)
		}
	}
	if err != nil {
		var ee *exec.ExitError
		text := strings.ToLower(err.Error() + string(out))
		switch {
		case errors.Is(err, exec.ErrNotFound):
			v.st = stNoGH
		case errors.As(err, &ee) && ee.ExitCode() == 4:
			v.st = stNoAuth
		case strings.Contains(text, "rate limit") || strings.Contains(text, "rate_limited"):
			v.st = stRate
			v.retryAt = now.Add(every) // the reset time is not known here
		default:
			v.st = stOffline
		}
		return err
	}
	rs := build(r.Data.Viewer.Repositories.Nodes, v.cfg, now)
	if !v.have || !slices.Equal(rs, v.repos) {
		v.changed = now
	}
	v.repos, v.have, v.dataAt, v.st = rs, true, now, stOK
	if r.Data.RateLimit.Remaining == 0 && !r.Data.RateLimit.ResetAt.IsZero() {
		v.st, v.retryAt = stRate, r.Data.RateLimit.ResetAt
	}
	return nil
}

// Bar gives the title bar text. The instance shows the data time when the last fetch failed.
func (v *View) Bar(now time.Time) (title, instance string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	title = "Repositories"
	if v.st == stNoGH || v.st == stNoAuth {
		return title, ""
	}
	if !v.have { // a failed first fetch shows its sign with no data time
		return title, map[state]string{stOffline: "offline", stRate: "rate limit"}[v.st]
	}
	when := views.Stamp(v.dataAt, now)
	switch v.st {
	case stOffline:
		return title, "offline, data " + when
	case stRate:
		return title, "rate limit, data " + when
	}
	return title, fmt.Sprintf("pushed in %d days  |  updated %s", v.cfg.ActiveDays, views.Stamp(v.changed, now)) // board.Layout keeps the last part on a narrow bar
}

// Next gives the time of the next fetch, or the next midnight when that comes first (the ages change then).
func (v *View) Next(now time.Time) time.Time {
	v.mu.Lock()
	defer v.mu.Unlock()
	next := v.tried.Add(every)
	if !v.retryAt.IsZero() {
		next = v.retryAt
	}
	y, m, d := now.Date()
	if mid := time.Date(y, m, d+1, 0, 0, 0, 0, now.Location()); mid.Before(next) {
		next = mid
	}
	return next
}
