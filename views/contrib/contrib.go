// Package contrib is the contribution graph view: month tiles of the GitHub calendar, in grey levels.
package contrib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os/exec"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/board"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/views"
)

func init() {
	views.Register("contributions", func(config.View, string) views.View { return New(nil) })
}

// Runner runs a command and gives its output. Tests give a fake one.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// ExecRunner runs the real command. The error of a failed run keeps the stderr text.
func ExecRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "gh" {
		name = views.GHPath()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 5 * time.Second // a child of gh that keeps the pipe open cannot hold the fetch after ctx ends
	return cmd.Output()
}

// query asks for the calendar of the gh user and the rate limit.
const query = `query { viewer { contributionsCollection { contributionCalendar { weeks { contributionDays { date contributionCount } } } } } rateLimit { remaining resetAt } }`

// failure is the state of the last fetch. Only noGH and noLogin replace the graph with a notice.
type failure int

const (
	ok failure = iota
	offline
	rateLimit
	noGH
	noLogin
)

const (
	refresh = 60 * time.Minute
	retry   = 10 * time.Minute
)

// day is the contribution count of one calendar day.
type day struct {
	date string // 2006-01-02
	n    int
}

// View is the contribution graph. A mutex guards its data.
type View struct {
	run Runner

	mu    sync.Mutex
	days  []day
	got   time.Time // time of the last good data
	upd   time.Time // time of the last fetch that changed the data: "updated" shows it, so the same data paints the same frame
	fail  failure
	next  time.Time
	fresh bool // a first fetch has ended
}

// New makes a view. A nil runner runs the real gh.
func New(run Runner) *View {
	if run == nil {
		run = ExecRunner
	}
	return &View{run: run}
}

// Name gives "contributions".
func (v *View) Name() string { return "contributions" }

// Fetch gets the calendar. On error it keeps the last good data and sets the failure state.
func (v *View) Fetch(ctx context.Context, now time.Time) error {
	// Step 1: run gh and read the answer.
	out, err := v.run(ctx, "gh", "api", "graphql", "--hostname", "github.com", "-f", "query="+query)
	var days []day
	var reset time.Time
	if err == nil {
		days, reset, err = parse(out)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.fresh = true
	// Step 2: on an error, keep the data and retry later.
	if err != nil {
		v.fail = classify(err, out)
		v.next = now.Add(retry)
		if v.fail == rateLimit {
			v.next = now.Add(30 * time.Minute)
		}
		return err
	}
	// Step 3: keep the new data, then set the next fetch.
	if !slices.Equal(days, v.days) {
		v.upd = now
	}
	v.days, v.got, v.fail = days, now, ok
	v.next = now.Add(refresh)
	if mid := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location()); mid.Before(v.next) {
		v.next = mid // the today ring moves at 00:00, and only a fetch makes the runner repaint
	}
	if !reset.IsZero() && reset.After(v.next) {
		v.next = views.ResetBy(reset, now)
	}
	return nil
}

// classify gives the failure state of a failed gh run. See [views.GHFailure].
func classify(err error, out []byte) failure {
	switch views.GHFailure(err, out) {
	case views.GHMissing:
		return noGH
	case views.GHNoLogin:
		return noLogin
	case views.GHRateLimit:
		return rateLimit
	}
	return offline
}

// parse reads the gh output. It gives the reset time only when the rate limit is spent.
func parse(out []byte) ([]day, time.Time, error) {
	var r struct {
		Data struct {
			Viewer struct {
				ContributionsCollection struct {
					ContributionCalendar struct {
						Weeks []struct {
							ContributionDays []struct {
								Date              string `json:"date"`
								ContributionCount int    `json:"contributionCount"`
							} `json:"contributionDays"`
						} `json:"weeks"`
					} `json:"contributionCalendar"`
				} `json:"contributionsCollection"`
			} `json:"viewer"`
			RateLimit struct {
				Remaining int       `json:"remaining"`
				ResetAt   time.Time `json:"resetAt"`
			} `json:"rateLimit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, time.Time{}, err
	}
	var days []day
	for _, w := range r.Data.Viewer.ContributionsCollection.ContributionCalendar.Weeks {
		for _, d := range w.ContributionDays {
			days = append(days, day{d.Date, d.ContributionCount})
		}
	}
	if len(days) == 0 {
		return nil, time.Time{}, errors.New("contrib: no calendar days in the answer")
	}
	var reset time.Time
	if r.Data.RateLimit.Remaining == 0 {
		reset = r.Data.RateLimit.ResetAt
	}
	return days, reset, nil
}

// Next is the next fetch. Fetch sets it no later than the next midnight.
func (v *View) Next(now time.Time) time.Time {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.next.IsZero() || v.next.Before(now) {
		return now
	}
	return v.next
}

// Bar gives the title bar text, with the failure state.
func (v *View) Bar(now time.Time) (title, instance string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	title = "Contributions"
	if v.got.IsZero() { // a failed first fetch shows its sign with no data time
		return title, map[failure]string{offline: "offline", rateLimit: "rate limit"}[v.fail]
	}
	stamp := views.Stamp(v.got, now)
	switch v.fail {
	case offline:
		return title, "offline, data " + stamp
	case rateLimit:
		return title, "rate limit, data " + stamp
	}
	return title, "updated " + views.Stamp(v.upd, now)
}

// Paint draws the graph, or a notice, or nothing before the first fetch ends.
func (v *View) Paint(c *screen.Canvas, box image.Rectangle, now time.Time) {
	v.mu.Lock()
	days, fail, fresh := v.days, v.fail, v.fresh
	v.mu.Unlock()
	switch {
	case fail == noGH:
		notice(c, box, "Install the GitHub CLI (gh)")
	case fail == noLogin:
		notice(c, box, "Run gh auth login on this machine")
	case fresh && len(days) > 0:
		paint(c, box, days, now)
	}
}

// notice paints line in the center of box.
func notice(c *screen.Canvas, box image.Rectangle, line string) {
	st := screen.TitleBase
	line = board.Fit(st, line, box.Dx())
	c.Text(box.Min.X+(box.Dx()-st.Width(line))/2, box.Min.Y+(box.Dy()-st.LineHeight)/2, st, line)
}

// small reports whether a box gets the compact layout (strip panels and mashup quadrants).
func small(b image.Rectangle) bool { return b.Dy() < 180 || b.Dx() < 300 }

// thresholds are the quartiles of the days with contributions. GitHub's own levels follow the maximum, so one
// busy day puts most days in level 1. Quartiles spread the four greys.
func thresholds(days []day) [3]int {
	var nz []int
	for _, d := range days {
		if d.n > 0 {
			nz = append(nz, d.n)
		}
	}
	sort.Ints(nz)
	if len(nz) == 0 {
		return [3]int{1, 1, 1}
	}
	return [3]int{nz[len(nz)/4], nz[len(nz)/2], nz[len(nz)*3/4]}
}

// level gives the grey level 0 to 4 of a day with n contributions.
func level(n int, th [3]int) int {
	switch {
	case n <= 0:
		return 0
	case n <= th[0]:
		return 1
	case n <= th[1]:
		return 2
	case n <= th[2]:
		return 3
	}
	return 4
}

// greys are the fills of the levels.
var greys = [5]screen.Gray{screen.White, screen.Gray60, screen.Gray45, screen.Gray25, screen.Black}

// cell paints one day. n < 0 is a day with no data (the future): nothing. An empty day is a small dot, so the
// month keeps its shape.
func cell(c *screen.Canvas, r image.Rectangle, n int, th [3]int, today bool) {
	if n < 0 {
		return
	}
	l := level(n, th)
	switch {
	case r.Dx() < 9: // too small for a framed grey pattern: dot, half, full
		switch {
		case l == 0 && r.Dx() >= 5:
			c.SetColorIndex((r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, 1)
		case l == 0:
		case l <= 2:
			c.Fill(r, screen.Checker, 0)
		default:
			c.Fill(r, screen.Black, 0)
		}
	case l == 0:
		cx, cy := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
		c.Fill(image.Rect(cx-1, cy-1, cx+1, cy+1), screen.Black, 0)
	default:
		c.Fill(r, greys[l], 0)
		c.StrokeRounded(r, 0)
	}
	if today {
		c.StrokeRounded(r.Inset(-2), 0)
	}
}

// index maps each date of days to its count.
func index(days []day) map[string]int {
	m := map[string]int{}
	for _, d := range days {
		m[d.date] = d.n
	}
	return m
}

// count gives the count of the day of t, or -1 when idx has no data for it.
func count(idx map[string]int, t time.Time) int {
	n, ok := idx[t.Format("2006-01-02")]
	if !ok {
		return -1
	}
	return n
}

// total gives the sum of all counts.
func total(days []day) (n int) {
	for _, d := range days {
		n += d.n
	}
	return
}

// streak counts the days in a row with contributions. Today may still come, so it counts from yesterday then.
func streak(idx map[string]int, now time.Time) (n int) {
	t := now
	if count(idx, t) <= 0 {
		t = t.AddDate(0, 0, -1)
	}
	for ; count(idx, t) > 0; t = t.AddDate(0, 0, -1) {
		n++
	}
	return
}

// lastMonths gives the first days of the last n months, oldest first, with the month of now last.
func lastMonths(now time.Time, n int) []time.Time {
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	out := make([]time.Time, n)
	for i := range out {
		out[i] = first.AddDate(0, i-n+1, 0)
	}
	return out
}

// monthTotal gives the contributions of the month that starts at m.
func monthTotal(idx map[string]int, m time.Time) (t int) {
	for d := m; d.Month() == m.Month(); d = d.AddDate(0, 0, 1) {
		t += max(0, count(idx, d))
	}
	return
}

// layout finds the column count that gives the largest day cell, and that size. Each row of tiles is full.
func layout(area image.Rectangle, nm, labH, gapX, gapY int) (cols, p int) {
	cols = 1
	best := 0
	for k := 1; k <= nm; k++ {
		if nm%k != 0 {
			continue
		}
		rows := nm / k
		q := min((area.Dx()-(k-1)*gapX)/k/7, ((area.Dy()-(rows-1)*gapY)/rows-labH)/6)
		if q >= best { // a tie takes more columns: one row of tiles reads better than tiles spread far apart
			best, cols = q, k
		}
	}
	return cols, min(best, 26)
}

// paint: month tiles as wall-calendar grids (weeks are rows, Sunday first), the month total above each tile.
func paint(c *screen.Canvas, box image.Rectangle, days []day, now time.Time) {
	// Step 1: get the counts and the level thresholds.
	sm := small(box)
	idx, th := index(days), thresholds(days)
	nm := 12
	if sm {
		nm = 4
	}
	// Step 2: paint the year total and the streak above the tiles.
	y := box.Min.Y
	if sm {
		st, year, run := screen.TitleBarText, views.Comma(total(days))+" in a year", fmt.Sprintf("%d day streak", streak(idx, now))
		lines := []string{year + ", " + run}
		if st.Width(lines[0]) > box.Dx()-4 && box.Dy() > box.Dx() { // a tall box has room for two lines: no cut
			lines = []string{year, run}
		}
		for _, l := range lines {
			c.Text(box.Min.X+2, y+1, st, board.Fit(st, l, box.Dx()-4))
			y += 22
		}
	} else {
		left := views.Comma(total(days)) + " contributions"
		vs := screen.ValueBase
		right := fmt.Sprintf("%d day streak", streak(idx, now))
		if vs.Width(left)+screen.LabelBase.Width(right)+20 > box.Dx() {
			vs = screen.ValueSmall
		}
		c.Text(box.Min.X, y, vs, left)
		c.Text(box.Max.X-screen.LabelBase.Width(right), y+vs.LineHeight-screen.LabelBase.LineHeight-2, screen.LabelBase, right)
		y += vs.LineHeight + screen.GapMedium
	}
	// Step 3: find the tile grid that gives the largest day cell.
	area := image.Rect(box.Min.X, y, box.Max.X, box.Max.Y)
	lab, labH, gapX, gapY := screen.LabelBase, 22, screen.GapMedium, screen.GapMedium
	if sm {
		lab, labH, gapX, gapY = screen.LabelSmall, 15, 8, 4
	}
	cols, p := layout(area, nm, labH, gapX, gapY)
	rows := (nm + cols - 1) / cols
	tw, th6 := 7*p, labH+6*p
	if gapX = 0; cols > 1 {
		gapX = (area.Dx() - cols*tw) / (cols - 1) // the tiles spread to both ends
	}
	oy := area.Min.Y + (area.Dy()-rows*th6-(rows-1)*gapY)/2
	g := 2
	if p < 8 {
		g = 1
	}
	// Step 4: paint each month tile: the name, the total, then the day cells.
	for i, m := range lastMonths(now, nm) {
		x := area.Min.X + i%cols*(tw+gapX)
		ty := oy + i/cols*(th6+gapY)
		c.Text(x, ty, lab, m.Format("Jan"))
		tot := views.Comma(monthTotal(idx, m))
		c.Text(x+tw-g-lab.Width(tot), ty, lab, tot)
		off := int(m.Weekday())
		for d := m; d.Month() == m.Month(); d = d.AddDate(0, 0, 1) {
			k := off + d.Day() - 1
			cx, cy := x+k%7*p, ty+labH+k/7*p
			today := d.Year() == now.Year() && d.YearDay() == now.YearDay()
			cell(c, image.Rect(cx, cy, cx+p-g, cy+p-g), count(idx, d), th, today)
		}
	}
}
