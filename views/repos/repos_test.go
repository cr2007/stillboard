package repos

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/internal/golden"
	"github.com/cr2007/stillboard/views"
)

var now = time.Date(2026, 12, 8, 14, 32, 0, 0, time.UTC)

func node1(name, lang, state string, days, stars, issues, prs int) string {
	roll := "null"
	if state != "" {
		roll = fmt.Sprintf(`{"state":%q}`, state)
	}
	return fmt.Sprintf(`{"name":%q,"isPrivate":false,"isFork":false,"isArchived":false,"stargazerCount":%d,"pushedAt":%q,
"primaryLanguage":{"name":%q},"issues":{"totalCount":%d},"pullRequests":{"totalCount":%d},
"defaultBranchRef":{"target":{"statusCheckRollup":%s}}}`,
		name, stars, now.Add(-time.Duration(days)*24*time.Hour).Format(time.RFC3339), lang, issues, prs, roll)
}

func reply1(remaining int, nodes ...string) []byte {
	return []byte(fmt.Sprintf(`{"data":{"rateLimit":{"remaining":%d,"resetAt":%q},"viewer":{"repositories":{"nodes":[%s]}}}}`,
		remaining, now.Add(time.Hour).Format(time.RFC3339), strings.Join(nodes, ",")))
}

// invented data
func sample() []string {
	return []string{
		node1("lantern-sync", "Go", "SUCCESS", 0, 12, 1, 2),
		node1("tide-tables", "Python", "FAILURE", 1, 3, 0, 0),
		node1("paper-clock", "TypeScript", "PENDING", 2, 41, 3, 1),
		node1("moss-parser", "Rust", "SUCCESS", 5, 7, 0, 0),
		node1("kite-notes", "Typst", "", 9, 0, 0, 0),
		node1("brass-gauge", "Go", "SUCCESS", 20, 5, 0, 1),
		node1("old-wharf", "C", "FAILURE", 90, 1, 0, 0), // too old
	}
}

func fake(out []byte, err error) views.GHRunner {
	return func(context.Context, ...string) ([]byte, error) { return out, err }
}

func fetched(t *testing.T, cfg Config) *View {
	t.Helper()
	v := New(cfg, fake(reply1(100, sample()...), nil))
	if err := v.Fetch(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFilter(t *testing.T) {
	n := []node{
		{Name: "ok", PushedAt: now.Add(-time.Hour)},
		{Name: "fork", IsFork: true, PushedAt: now},
		{Name: "arch", IsArchived: true, PushedAt: now},
		{Name: "priv", IsPrivate: true, PushedAt: now},
		{Name: "old", PushedAt: now.Add(-31 * 24 * time.Hour)},
	}
	names := func(cfg Config) (s []string) {
		for _, r := range build(n, cfg, now) {
			s = append(s, r.name)
		}
		return
	}
	if got := fmt.Sprint(names(Config{ActiveDays: 30})); got != "[ok]" {
		t.Errorf("default: %s", got)
	}
	if got := fmt.Sprint(names(Config{ActiveDays: 30, Private: true})); got != "[priv ok]" {
		t.Errorf("private: %s", got)
	}
	if got := fmt.Sprint(names(Config{ActiveDays: 365})); got != "[ok old]" {
		t.Errorf("365 days: %s", got)
	}
	if v := New(Config{ActiveDays: 999}, nil); v.cfg.ActiveDays != 365 {
		t.Errorf("limit: %d", v.cfg.ActiveDays)
	}
	if v := New(Config{}, nil); v.cfg.ActiveDays != 30 {
		t.Errorf("default days: %d", v.cfg.ActiveDays)
	}
}

func TestSortAndCI(t *testing.T) {
	v := fetched(t, Config{})
	var got []string
	for _, r := range v.repos {
		got = append(got, fmt.Sprintf("%s:%s", r.name, r.ci))
	}
	want := "[tide-tables:failing lantern-sync:passing paper-clock:running moss-parser:passing kite-notes:no CI brass-gauge:passing]"
	if fmt.Sprint(got) != want {
		t.Errorf("got %v\nwant %s", got, want)
	}
	if line, prs, issues, stars := topLine(v.repos, false); line != "1 repo failing, 1 running" || prs != 4 || issues != 4 || stars != 68 {
		t.Errorf("top: %q %d %d %d", line, prs, issues, stars)
	}
	if line, _, _, _ := topLine(nil, false); line != "No active repos" {
		t.Errorf("no repos: %q", line)
	}
}

func TestAge(t *testing.T) {
	for d, want := range map[int]string{0: "today", 1: "1d", 13: "13d", 14: "2w", 62: "8w", 63: "2mo", 200: "6mo"} {
		if got := age(now.Add(-time.Duration(d)*24*time.Hour), now); got != want {
			t.Errorf("%d days: %q, want %q", d, got, want)
		}
	}
}

func TestFailureStates(t *testing.T) {
	v := fetched(t, Config{})
	if _, in := v.Bar(now); in != "pushed in 30 days  |  updated 14:32" {
		t.Errorf("ok: %q", in)
	}
	later := now.Add(time.Hour)
	// each failure keeps the last good data
	for _, c := range []struct {
		err  error
		inst string
		st   views.GHState
	}{
		{errors.New("dial tcp: no route"), "offline, data 14:32", views.GHOffline},
		{errors.New("API rate limit exceeded"), "rate limit, data 14:32", views.GHRateLimit},
		{exec.ErrNotFound, "", views.GHMissing},
		{exitErr(t, 4), "", views.GHNoLogin},
	} {
		v.run = fake(nil, c.err)
		if v.Fetch(context.Background(), later) == nil {
			t.Fatalf("%v: no error", c.err)
		}
		if v.st != c.st || len(v.repos) != 6 {
			t.Errorf("%v: state %d, %d repos", c.err, v.st, len(v.repos))
		}
		if _, in := v.Bar(later); in != c.inst {
			t.Errorf("%v: instance %q, want %q", c.err, in, c.inst)
		}
	}
	v.run = fake(nil, errors.New("down"))
	v.Fetch(context.Background(), now.Add(30*time.Hour))
	if _, in := v.Bar(now.Add(30 * time.Hour)); in != "offline, data 8 Dec" {
		t.Errorf("old data: %q", in)
	}
	// rate limit by the reply: next try after resetAt
	v.run = fake(reply1(0, sample()...), nil)
	if err := v.Fetch(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if _, in := v.Bar(now); in != "rate limit, data 14:32" || !v.Next(now).Equal(now.Add(time.Hour)) {
		t.Errorf("reply limit: %q, next %v", in, v.Next(now))
	}
	// recovery
	v.run = fake(reply1(100, sample()...), nil)
	v.Fetch(context.Background(), now)
	if v.st != views.GHOK || !v.Next(now).Equal(now.Add(every)) {
		t.Errorf("recovery: state %d, next %v", v.st, v.Next(now))
	}
}

// A fetch with the same data paints the same frame, so the loop sends nothing. New data changes "updated".
func TestSameDataSameFrame(t *testing.T) {
	v := fetched(t, Config{})
	paint := func(at time.Time) *screen.Canvas {
		c := screen.NewSize(800, 480, false)
		views.Frame(c, v, at)
		return c
	}
	before := paint(now)
	later := now.Add(every)
	if err := v.Fetch(context.Background(), later); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(paint(later).Pix, before.Pix) {
		t.Error("a fetch with the same data changed the frame")
	}
	v.run = fake(reply1(100, sample()[1:]...), nil)
	if err := v.Fetch(context.Background(), later); err != nil {
		t.Fatal(err)
	}
	if _, in := v.Bar(later); in != "pushed in 30 days  |  updated 14:47" {
		t.Errorf("new data: %q", in)
	}
}

// exitErr makes a real *exec.ExitError with the given code.
func exitErr(t *testing.T, code int) error {
	t.Helper()
	err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatal(err)
	}
	return err
}

func TestGolden(t *testing.T) {
	v := fetched(t, Config{})
	for _, s := range []image.Point{{800, 480}, {480, 800}, {296, 128}} {
		c := screen.NewSize(s.X, s.Y, false)
		views.Frame(c, v, now)
		golden.Check(t, c, fmt.Sprintf("repos-%dx%d.png", s.X, s.Y))
	}
	// the view in each quadrant of the real mashup: boxes of 323 and 401 px wide, or 202 x 337 on a tall panel
	for _, s := range []image.Point{{800, 480}, {480, 800}} {
		c := screen.NewSize(s.X, s.Y, false)
		views.Frame(c, &views.Mashup{Names: [4]string{"agents", "contributions", "repos", "stocks"}, Parts: [4]views.View{v, v, v, v}}, now)
		golden.Check(t, c, fmt.Sprintf("repos-mashup-%dx%d.png", s.X, s.Y))
	}
}

func TestGoldenNotice(t *testing.T) {
	v := New(Config{}, fake(nil, exec.ErrNotFound))
	v.Fetch(context.Background(), now)
	c := screen.NewSize(296, 128, false)
	views.Frame(c, v, now)
	golden.Check(t, c, "repos-nogh-296x128.png")
	v.st = views.GHNoLogin
	c = screen.NewSize(800, 480, false)
	views.Frame(c, v, now)
	golden.Check(t, c, "repos-noauth-800x480.png")
}

func TestNoDataPaintsNothing(t *testing.T) {
	c := screen.NewSize(296, 128, false)
	New(Config{}, nil).Paint(c, c.Bounds(), now)
	for y := 0; y < 128; y++ {
		for x := 0; x < 296; x++ {
			if c.ColorIndexAt(x, y) == 1 {
				t.Fatal("ink before the first fetch")
			}
		}
	}
}

// A failed first fetch has no data: the instance still shows the sign, with no data time.
func TestFirstFetchFails(t *testing.T) {
	for _, c := range []struct {
		err  error
		inst string
	}{{errors.New("dial tcp: no route"), "offline"}, {errors.New("API rate limit exceeded"), "rate limit"}, {exec.ErrNotFound, ""}} {
		v := New(Config{}, fake(nil, c.err))
		v.Fetch(context.Background(), now)
		if _, in := v.Bar(now); in != c.inst {
			t.Errorf("%v: instance %q, want %q", c.err, in, c.inst)
		}
	}
}

func TestCIOf(t *testing.T) {
	for s, want := range map[string]ci{"SUCCESS": ciPass, "FAILURE": ciFail, "ERROR": ciFail, "PENDING": ciRun, "EXPECTED": ciRun, "": ciNone, "NEW": ciNone} {
		if got := ciOf(s); got != want {
			t.Errorf("ciOf(%q) = %v, want %v", s, got, want)
		}
	}
}

// gh can exit 0 with a GraphQL error in the answer. It is a failed fetch: the view keeps its data.
func TestGraphQLError(t *testing.T) {
	v := fetched(t, Config{})
	later := now.Add(time.Hour)
	v.run = fake([]byte(`{"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded for user"}]}`), nil)
	if err := v.Fetch(context.Background(), later); err == nil {
		t.Fatal("no error")
	}
	if v.st != views.GHRateLimit || len(v.repos) != 6 || !v.Next(later).Equal(later.Add(every)) {
		t.Errorf("state %d, %d repos, next %v", v.st, len(v.repos), v.Next(later))
	}
}

// An answer with no repositories part is an error: the view keeps its list. A bad token says that a login is needed.
// HTML or cut JSON with exit code 0 also keeps the data and says offline.
func TestBadAnswerKeepsData(t *testing.T) {
	for _, c := range []struct {
		body string
		want views.GHState
	}{
		{`{}`, views.GHOffline}, {`{"data":null}`, views.GHOffline}, {`{"data":{"viewer":null}}`, views.GHOffline},
		{`{"data":{"viewer":{}}}`, views.GHOffline}, {`{"message":"Server Error"}`, views.GHOffline},
		{`{"message":"Bad credentials","status":"401"}`, views.GHNoLogin},
		{`<html>login</html>`, views.GHOffline}, {`{"data":{"viewer":{"reposi`, views.GHOffline},
	} {
		v := fetched(t, Config{})
		v.run = fake([]byte(c.body), nil)
		if err := v.Fetch(context.Background(), now.Add(time.Hour)); err == nil || v.st != c.want || len(v.repos) != 6 {
			t.Errorf("%s: err %v, state %d, %d repos", c.body, err, v.st, len(v.repos))
		}
	}
}

// With a full page of 40 repositories that ends inside the active days, older active repositories can be missing:
// the line must not say that no CI fails.
func TestCappedLine(t *testing.T) {
	for _, c := range []struct {
		n    int
		days int // the days since the push of the last (oldest) repository
		want string
	}{{pageSize, 5, "No failures in newest 40"}, {pageSize - 1, 5, "No CI failures"}, {pageSize, 40, "No CI failures"}} {
		var ns []string
		for i := range c.n {
			ns = append(ns, node1(fmt.Sprint("r", i), "Go", "SUCCESS", min(i, c.days), 0, 0, 0))
		}
		v := New(Config{}, fake(reply1(100, ns...), nil))
		if err := v.Fetch(context.Background(), now); err != nil {
			t.Fatal(err)
		}
		if line, _, _, _ := topLine(v.repos, v.capped); line != c.want {
			t.Errorf("%d repos, last %d days old: %q, want %q", c.n, c.days, line, c.want)
		}
	}
}

// Counts too wide for their tile words take the words away from all three tiles, so no number covers a word.
func TestGoldenBigCounts(t *testing.T) {
	v := New(Config{}, fake(reply1(100, node1("lantern-sync", "Go", "SUCCESS", 0, 12345, 1000, 2000)), nil))
	if err := v.Fetch(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	c := screen.NewSize(480, 800, false)
	views.Frame(c, v, now)
	golden.Check(t, c, "repos-bigcounts-480x800.png")
}

// A row whose counts do not fit drops the issues first, so the frame differs from the one with no issues only in the
// ISSUES tile (58 px high), not in the row.
func TestRowDropsIssues(t *testing.T) {
	paint := func(issues int) *screen.Canvas {
		v := New(Config{}, fake(reply1(100, node1("lantern-sync", "Go", "SUCCESS", 0, 0, issues, 1234567)), nil))
		if err := v.Fetch(context.Background(), now); err != nil {
			t.Fatal(err)
		}
		c := screen.NewSize(480, 800, false)
		views.Frame(c, v, now)
		return c
	}
	with, without := paint(7654321), paint(0)
	var diff image.Rectangle
	for y := range 800 {
		for x := range 480 {
			if with.ColorIndexAt(x, y) != without.ColorIndexAt(x, y) {
				diff = diff.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if diff.Dy() > 58 {
		t.Errorf("the issues show in the row: the frames differ in %v", diff)
	}
}
