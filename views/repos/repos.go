// Package repos is the repositories view: a board-style list of active public repositories, failing CI first.
package repos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/views"
)

func init() {
	views.Register("repos", func(cfg config.View, _ string) views.View {
		return New(Config{Private: cfg.Private, ActiveDays: cfg.ActiveDays}, views.RunGH)
	})
}

// Config holds the options of the view. The config package maps config.json to it.
type Config struct {
	Private    bool // show private repositories too
	ActiveDays int  // show repositories pushed in the last N days: 1 to 365, 0 means 30
}

// ci is the CI state of the default branch.
type ci int

const (
	ciNone ci = iota
	ciPass
	ciRun
	ciFail
)

// repo is one row of the view.
type repo struct {
	name, lang string
	ci         ci
	stars      int
	issues     int
	prs        int
	pushed     time.Time
}

const (
	every    = 15 * time.Minute // the time between two fetches
	pageSize = 40               // the repositories that the query asks for: the newest pushes
)

var query = fmt.Sprintf(`query {
  rateLimit { remaining resetAt }
  viewer {
    repositories(first: %d, ownerAffiliations: OWNER, isFork: false, orderBy: {field: PUSHED_AT, direction: DESC}) {
      nodes {
        name isPrivate isFork isArchived stargazerCount pushedAt
        primaryLanguage { name }
        issues(states: OPEN) { totalCount }
        pullRequests(states: OPEN) { totalCount }
        defaultBranchRef { target { ... on Commit { statusCheckRollup { state } } } }
      }
    }
  }
}`, pageSize)

// View is the repositories view. It satisfies the views.View interface by its method set.
type View struct {
	cfg Config
	run views.GHRunner

	mu      sync.Mutex
	repos   []repo
	have    bool      // a fetch gave data
	dataAt  time.Time // time of the last good data
	capped  bool      // the answer is a full page that ends inside the active days: older active repos may be missing
	changed time.Time // time of the last fetch that changed the data: "updated" shows it, so a fetch with the same data paints the same frame
	tried   time.Time // time of the last fetch try
	retryAt time.Time // set by a rate limit: the next try
	st      views.GHState
}

// New makes the view. It limits ActiveDays to 1..365 (0 means 30).
func New(cfg Config, run views.GHRunner) *View {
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

// node is one repository in the GraphQL answer.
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

// reply is the GraphQL answer.
type reply struct {
	Data struct {
		RateLimit struct {
			Remaining int
			ResetAt   time.Time
		}
		Viewer *struct {
			Repositories *struct{ Nodes []node }
		}
	}
	Errors []struct{ Type, Message string }
}

// ciOf gives the CI state of a statusCheckRollup state.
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

// parse reads the gh output. A GraphQL error and an answer with no repositories part are errors.
func parse(out []byte) (reply, error) {
	var r reply
	if err := json.Unmarshal(out, &r); err != nil {
		return r, err
	}
	if len(r.Errors) > 0 {
		return r, errors.New(r.Errors[0].Message)
	}
	if r.Data.Viewer == nil || r.Data.Viewer.Repositories == nil {
		return r, errors.New("repos: the answer has no repositories part")
	}
	return r, nil
}

// since gives the oldest push time that the view shows at now.
func (c Config) since(now time.Time) time.Time {
	return now.Add(-time.Duration(c.ActiveDays) * 24 * time.Hour)
}

// build filters the nodes and sorts them: failing CI first, then the newest push.
func build(nodes []node, cfg Config, now time.Time) []repo {
	limit := cfg.since(now)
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
	// Step 1: run gh and read the answer. A GraphQL error counts as a failed run.
	out, err := v.run(ctx, "api", "graphql", "--hostname", "github.com", "-f", "query="+query)
	v.mu.Lock()
	defer v.mu.Unlock()
	v.tried = now
	v.retryAt = time.Time{}
	var r reply
	if err == nil {
		r, err = parse(out)
	}
	// Step 2: on an error, keep the data and set the state.
	if err != nil {
		v.st = views.GHFailure(err, out)
		if v.st == views.GHRateLimit {
			v.retryAt = now.Add(every) // the reset time is not known here
		}
		return err
	}
	// Step 3: keep the new data. A spent rate limit waits for its reset.
	nodes := r.Data.Viewer.Repositories.Nodes
	rs := build(nodes, v.cfg, now)
	v.capped = len(nodes) >= pageSize && !nodes[len(nodes)-1].PushedAt.Before(v.cfg.since(now))
	if !v.have || !slices.Equal(rs, v.repos) {
		v.changed = now
	}
	v.repos, v.have, v.dataAt, v.st = rs, true, now, views.GHOK
	if r.Data.RateLimit.Remaining == 0 && !r.Data.RateLimit.ResetAt.IsZero() {
		v.st, v.retryAt = views.GHRateLimit, views.ResetBy(r.Data.RateLimit.ResetAt, now)
	}
	return nil
}

// Bar gives the title bar text. The instance shows the data time when the last fetch failed.
func (v *View) Bar(now time.Time) (title, instance string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	title = "Repositories"
	if v.st == views.GHMissing || v.st == views.GHNoLogin {
		return title, ""
	}
	if text := v.st.Bar(v.dataAt, now); text != "" || !v.have { // a failed first fetch shows its sign with no data time
		return title, text
	}
	return title, fmt.Sprintf("pushed in %d days  |  updated %s", v.cfg.ActiveDays, views.Stamp(v.changed, now)) // board.Layout keeps the last part on a narrow bar
}

// Next gives the time of the next fetch. Each fetch repaints, so the ages move within 15 minutes of midnight.
func (v *View) Next(now time.Time) time.Time {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.retryAt.IsZero() {
		return v.retryAt
	}
	return v.tried.Add(every)
}
