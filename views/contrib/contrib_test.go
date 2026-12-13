package contrib

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/views"
)

var update = flag.Bool("update", false, "write the golden PNG files")

var now = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

// calendar makes invented data: 53 weeks ending on the Saturday after now, a repeating count pattern.
func calendar() []byte {
	type d struct {
		Date              string `json:"date"`
		ContributionCount int    `json:"contributionCount"`
	}
	var weeks []map[string][]d
	start := now.AddDate(0, 0, -int(now.Weekday())-52*7)
	pat := []int{0, 3, 1, 7, 0, 12, 2, 0, 5, 20, 1, 0, 9, 4}
	for w := 0; w < 53; w++ {
		var days []d
		for i := 0; i < 7; i++ {
			t := start.AddDate(0, 0, w*7+i)
			if t.After(now) {
				continue // the future is not in the data
			}
			days = append(days, d{t.Format("2006-01-02"), pat[(w*7+i*3)%len(pat)]})
		}
		weeks = append(weeks, map[string][]d{"contributionDays": days})
	}
	out := map[string]any{"data": map[string]any{
		"viewer":    map[string]any{"contributionsCollection": map[string]any{"contributionCalendar": map[string]any{"weeks": weeks}}},
		"rateLimit": map[string]any{"remaining": 4999, "resetAt": "2026-12-08T11:00:00Z"},
	}}
	b, _ := json.Marshal(out)
	return b
}

func ok200(context.Context, string, ...string) ([]byte, error) { return calendar(), nil }

func fail(err error) Runner {
	return func(context.Context, string, ...string) ([]byte, error) { return nil, err }
}

func TestThresholdsAndLevels(t *testing.T) {
	var days []day
	for i, n := range []int{0, 0, 1, 2, 3, 4, 5, 6, 7, 8, 100} {
		days = append(days, day{fmt.Sprint(i), n})
	}
	th := thresholds(days) // nine active days: 1..8 and 100
	if th != [3]int{3, 5, 7} {
		t.Fatalf("thresholds %v", th)
	}
	for n, want := range map[int]int{-1: 0, 0: 0, 1: 1, 2: 1, 3: 1, 4: 2, 5: 2, 6: 3, 7: 3, 8: 4, 100: 4} {
		if got := level(n, th); got != want {
			t.Errorf("level(%d) = %d, want %d", n, got, want)
		}
	}
	if thresholds(nil) != [3]int{1, 1, 1} {
		t.Error("no active day: want 1,1,1")
	}
}

func TestMonthLayout(t *testing.T) {
	ms := lastMonths(now, 4)
	if ms[0].Month() != time.September || ms[3].Month() != time.December || ms[3].Day() != 1 {
		t.Fatalf("months %v", ms)
	}
	if got := lastMonths(now, 12)[0]; got.Month() != time.January || got.Year() != 2026 {
		t.Fatalf("first of 12 months %v", got)
	}
	// 1 Dec 2026 is a Tuesday: the tile starts at column 2.
	if ms[3].Weekday() != time.Tuesday {
		t.Fatal("weekday")
	}
	cols, p := layout(image.Rect(0, 0, 323, 155), 4, 15, 8, 4) // the narrow mashup box: one row, not 3 and 1
	if cols != 4 || p < 10 {
		t.Errorf("quadrant layout %d cols, cell %d", cols, p)
	}
	if cols, _ := layout(image.Rect(0, 0, 480, 600), 12, 22, 16, 8); cols > 3 {
		t.Errorf("tall layout has %d cols", cols)
	}
	idx := index([]day{{"2026-12-06", 2}, {"2026-12-07", 1}, {"2026-12-08", 0}})
	if n := streak(idx, now); n != 2 { // today is empty: count from yesterday
		t.Errorf("streak %d", n)
	}
	if n := monthTotal(idx, ms[3]); n != 3 {
		t.Errorf("month total %d", n)
	}
	if !small(image.Rect(0, 0, 365, 173)) || !small(image.Rect(0, 0, 500, 100)) || small(image.Rect(0, 0, 400, 300)) {
		t.Error("compact rule")
	}
}

// A fetch late in the day comes back at midnight, so the today ring moves then.
func TestNextFetchAtMidnight(t *testing.T) {
	v := New(ok200)
	late := time.Date(2026, 12, 8, 23, 30, 0, 0, time.UTC)
	if err := v.Fetch(context.Background(), late); err != nil {
		t.Fatal(err)
	}
	mid := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	for _, at := range []time.Time{late, mid} { // at 00:00 the fetch is due, not 00:30
		if got := v.Next(at); !got.Equal(mid) {
			t.Errorf("Next(%v) = %v", at, got)
		}
	}
}

func TestFailureStates(t *testing.T) {
	ctx := context.Background()
	v := New(ok200)
	if err := v.Fetch(ctx, now); err != nil {
		t.Fatal(err)
	}
	if _, inst := v.Bar(now); inst != "updated 10:00" {
		t.Errorf("instance %q", inst)
	}
	if n := v.Next(now); n != now.Add(time.Hour) {
		t.Errorf("next %v", n)
	}
	later := now.Add(2 * time.Hour)
	for _, c := range []struct {
		name string
		err  error
		want failure
		inst string
		wait time.Duration // to the next try
	}{
		{"offline", errors.New("dial tcp: no route"), offline, "offline, data 10:00", retry},
		{"rate limit", errors.New("API rate limit exceeded"), rateLimit, "rate limit, data 10:00", 30 * time.Minute},
		{"no gh", &exec.Error{Name: "gh", Err: exec.ErrNotFound}, noGH, "updated 10:00", retry},
		{"no login", fakeExit(t, 4), noLogin, "updated 10:00", retry},
	} {
		v.run = fail(c.err)
		if err := v.Fetch(ctx, later); err == nil {
			t.Errorf("%s: want an error", c.name)
		}
		if v.fail != c.want {
			t.Errorf("%s: state %d, want %d", c.name, v.fail, c.want)
		}
		if _, inst := v.Bar(later); inst != c.inst {
			t.Errorf("%s: instance %q, want %q", c.name, inst, c.inst)
		}
		if len(v.days) == 0 {
			t.Errorf("%s: last good data lost", c.name)
		}
		if n := v.Next(later); !n.Equal(later.Add(c.wait)) {
			t.Errorf("%s: next try %v, want %v", c.name, n, later.Add(c.wait))
		}
	}
	// a day later the offline sign shows the date
	v.run = fail(errors.New("offline"))
	_ = v.Fetch(ctx, now.Add(30*time.Hour))
	if _, inst := v.Bar(now.Add(30 * time.Hour)); inst != "offline, data 8 Dec" {
		t.Errorf("old data instance %q", inst)
	}
	// a spent rate limit sets the next try after resetAt
	v2 := New(func(context.Context, string, ...string) ([]byte, error) {
		return []byte(strings.Replace(string(calendar()), `"remaining":4999`, `"remaining":0`, 1)), nil
	})
	_ = v2.Fetch(ctx, now)
	if want := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC); v2.next != want {
		t.Errorf("next after limit %v", v2.next)
	}
	// bad JSON is an offline-style error, not a crash
	if err := New(func(context.Context, string, ...string) ([]byte, error) { return []byte("{"), nil }).Fetch(ctx, now); err == nil {
		t.Error("bad JSON: want an error")
	}
}

// An hourly fetch with the same data paints the same frame, so the loop sends nothing. New data changes "updated".
func TestSameDataSameFrame(t *testing.T) {
	v := New(ok200)
	paint := func(at time.Time) *screen.Canvas {
		c := screen.NewSize(800, 480, false)
		views.Frame(c, v, at)
		return c
	}
	ctx, later := context.Background(), now.Add(time.Hour)
	if err := v.Fetch(ctx, now); err != nil {
		t.Fatal(err)
	}
	before := paint(now)
	if err := v.Fetch(ctx, later); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(paint(later).Pix, before.Pix) {
		t.Error("a fetch with the same data changed the frame")
	}
	v.run = func(context.Context, string, ...string) ([]byte, error) {
		return []byte(strings.Replace(string(calendar()), `"contributionCount":20`, `"contributionCount":21`, 1)), nil
	}
	if err := v.Fetch(ctx, later); err != nil {
		t.Fatal(err)
	}
	if _, inst := v.Bar(later); inst != "updated 11:00" {
		t.Errorf("new data: %q", inst)
	}
}

// fakeExit makes a real *exec.ExitError with the given code.
func fakeExit(t *testing.T, code int) error {
	t.Helper()
	err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatal("no exit error")
	}
	return err
}

func TestNoGraphBeforeFirstFetch(t *testing.T) {
	c := screen.NewSize(365, 173, false)
	New(ok200).Paint(c, c.Bounds(), now)
	if inked(c) != 0 {
		t.Error("ink before the first fetch")
	}
}

func inked(c *screen.Canvas) (n int) {
	for y := c.Rect.Min.Y; y < c.Rect.Max.Y; y++ {
		for x := c.Rect.Min.X; x < c.Rect.Max.X; x++ {
			if c.ColorIndexAt(x, y) == 1 {
				n++
			}
		}
	}
	return
}

func TestGolden(t *testing.T) {
	v := New(ok200)
	if err := v.Fetch(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	for _, s := range []image.Point{{800, 480}, {480, 800}, {296, 128}} {
		c := screen.NewSize(s.X, s.Y, false)
		views.Frame(c, v, now)
		golden(t, c, fmt.Sprintf("contrib-%dx%d.png", s.X, s.Y))
	}
	// the view in each quadrant of the real mashup: boxes of 323 and 401 px wide, or 202 x 337 on a tall panel
	for _, s := range []image.Point{{800, 480}, {480, 800}} {
		c := screen.NewSize(s.X, s.Y, false)
		views.Frame(c, &views.Mashup{Names: [4]string{"agents", "contributions", "repos", "stocks"}, Parts: [4]views.View{v, v, v, v}}, now)
		golden(t, c, fmt.Sprintf("contrib-mashup-%dx%d.png", s.X, s.Y))
	}

	n := New(fail(&exec.Error{Name: "gh", Err: exec.ErrNotFound}))
	_ = n.Fetch(context.Background(), now)
	c := screen.NewSize(800, 480, false)
	views.Frame(c, n, now)
	golden(t, c, "contrib-nogh-800x480.png")
}

func writePNG(t *testing.T, path string, c *screen.Canvas) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, c.Paletted); err != nil {
		t.Fatal(err)
	}
}

// golden writes testdata/name with -update. Else it compares c with testdata/name, ink or paper per pixel.
func golden(t *testing.T, c *screen.Canvas, name string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		writePNG(t, path, c)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if want.Bounds() != c.Bounds() {
		t.Fatalf("%s: size %v, want %v", name, c.Bounds(), want.Bounds())
	}
	diff := 0
	for y := c.Rect.Min.Y; y < c.Rect.Max.Y; y++ {
		for x := c.Rect.Min.X; x < c.Rect.Max.X; x++ {
			ink := color.GrayModel.Convert(want.At(x, y)).(color.Gray).Y < 128
			if ink != (c.ColorIndexAt(x, y) == 1) {
				diff++
			}
		}
	}
	if diff > 0 {
		t.Errorf("%s: %d pixels differ", name, diff)
	}
}

// A failed first fetch has no data: the instance still shows the sign, with no data time.
func TestFirstFetchFails(t *testing.T) {
	for _, c := range []struct {
		err  error
		inst string
	}{{errors.New("dial tcp: no route"), "offline"}, {errors.New("API rate limit exceeded"), "rate limit"}, {&exec.Error{Name: "gh", Err: exec.ErrNotFound}, ""}} {
		v := New(fail(c.err))
		v.Fetch(context.Background(), now)
		if _, inst := v.Bar(now); inst != c.inst {
			t.Errorf("%v: instance %q, want %q", c.err, inst, c.inst)
		}
	}
}

// ExecRunner runs "gh" through [views.GHPath]: a gh on PATH runs and its output comes back.
func TestExecRunnerRunsGH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake gh is a shell script")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\necho \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	out, err := ExecRunner(context.Background(), "gh", "api")
	if err != nil || string(out) != "api\n" {
		t.Fatalf("got %q, %v", out, err)
	}
}
