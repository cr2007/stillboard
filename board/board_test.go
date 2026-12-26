package board

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/icons"
	"github.com/cr2007/stillboard/internal/golden"
)

var now = time.Date(2026, 12, 7, 14, 32, 0, 0, time.UTC)

// fixture decodes testdata/agents.json and builds the model at now.
func fixture(t *testing.T) agents.Model {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r struct{ Agents []agents.Agent }
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return agents.Build(r.Agents, now)
}

func TestBoardGolden(t *testing.T) {
	// tall and strip sizes too: a display with rotation 90 or 270 paints a canvas taller than wide
	for _, s := range []image.Point{{800, 480}, {400, 300}, {480, 800}, {300, 400}, {128, 296}, {296, 128}, {250, 122}, {1600, 1200}, {1200, 1600}} {
		c := screen.NewSize(s.X, s.Y, false)
		Paint(c, fixture(t), now)
		golden.Check(t, c, fmt.Sprintf("board-%dx%d.png", s.X, s.Y))
	}
}

func TestBoardSmall(t *testing.T) {
	c := screen.NewSize(296, 128, false)
	Paint(c, fixture(t), now)
	for y := 10; y < 52; y++ {
		for x := 0; x < 296; x++ {
			if c.ColorIndexAt(x, y) == 1 {
				return
			}
		}
	}
	t.Error("no ink in rows 10 to 52: the top line is missing")
}

func TestTopLine(t *testing.T) {
	for _, tc := range []struct {
		m    agents.Model
		w    int
		want string
	}{
		{agents.Model{}, 800, "No agents working"},
		{agents.Model{Counts: [3]int{agents.Working: 5}, Active: 11}, 800, "5 of 11 agents working"},
		{agents.Model{Counts: [3]int{agents.Working: 5}, Active: 11}, 108, "5 of 11"},
		{agents.Model{}, 108, "No agents"},
		{agents.Model{Active: 1}, 800, "0 of 1 agent working"},
	} {
		if got := topLine(tc.m, tc.w); got != tc.want {
			t.Errorf("%d of %d in %d px: %q, want %q", tc.m.Counts[agents.Working], tc.m.Active, tc.w, got, tc.want)
		}
	}
}

func TestInstance(t *testing.T) {
	limit := agents.Model{Last: &agents.Agent{
		Name: "billing sync", State: "limit_reached", LimitResets: "2026-12-07T15:00:00Z",
		StateAt: time.Date(2026, 12, 7, 13, 52, 0, 0, time.UTC).UnixNano(),
	}}
	done := func(ago time.Duration) agents.Model {
		return agents.Build([]agents.Agent{{Window: "w", Name: "web", State: "done", FinishedUnread: true, StateAt: now.Add(-ago).UnixNano()}}, now)
	}
	for _, tc := range []struct {
		name        string
		m           agents.Model
		label, rest string
	}{
		{"fixture", fixture(t), "audit fixes", " done 14:31  |  updated Mon 14:32"},
		{"empty", agents.Model{}, "", "updated Mon 14:32"},
		{"limit", limit, "billing sync", " needs you 13:52  |  updated Mon 14:32"},
		// the day of the last event when it is not from today
		{"3 days", done(71 * time.Hour), "web", " done Fri 15:32  |  updated Mon 14:32"},
		{"10 days", done(10 * 24 * time.Hour), "web", " done 27 Nov  |  updated Mon 14:32"},
		// a quiet pane with running subagents: the word of its row
		{"subagents", agents.Build([]agents.Agent{{Window: "w", Name: "web", State: "idle", Subagents: 1,
			StateAt: now.Add(-time.Minute).UnixNano()}}, now), "web", " working 14:31  |  updated Mon 14:32"},
	} {
		if l, r := instance(tc.m, now); l != tc.label || r != tc.rest {
			t.Errorf("%s: %q, %q, want %q, %q", tc.name, l, r, tc.label, tc.rest)
		}
	}
}

func TestBarText(t *testing.T) {
	m := fixture(t)
	l, r := barText(m, now, 1000)
	if wl, wr := instance(m, now); l != wl || r != wr {
		t.Errorf("wide: %q, %q, want %q, %q", l, r, wl, wr)
	}
	if l, r := barText(m, now, 150); l != "" || r != "updated Mon 14:32" {
		t.Errorf("150 px: %q, %q, want the update time alone", l, r)
	}
}

func TestTopStyle(t *testing.T) {
	// Style holds a slice: compare Font and Size
	if st := topStyle("5 of 11 agents working", 780); st.Font != screen.ValueBase.Font || st.Size != screen.ValueBase.Size {
		t.Error("780 px: want ValueBase")
	}
	if st := topStyle("5 of 11 agents working", 380); st.Font != screen.ValueSmall.Font || st.Size != screen.ValueSmall.Size {
		t.Error("380 px: want ValueSmall")
	}
}

// TestBoardGoldens paints lists other than the fixture: one long row, emoji and shared labels, and subagent rows that
// shrink to fit the board.
func TestBoardGoldens(t *testing.T) {
	var long []agents.Agent
	for _, r := range fixture(t).Rows {
		if r.Agent.Window == "w12" && !r.Child {
			long = append(long, r.Agent)
		}
	}
	if len(long) != 1 {
		t.Fatalf("%d rows for w12, want 1", len(long))
	}
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixNano() }
	emoji := []agents.Agent{
		{Window: "w1", Name: "\U0001F98A fox review", State: "working", Cwd: "/work/fox", StateAt: ago(3 * time.Minute)},
		{Window: "w2", Name: "J", State: "idle", Cwd: "/work/j", StateAt: ago(9 * time.Minute)},
		{Window: "w3", Name: "", State: "idle", Cwd: "/work/untitled", StateAt: ago(20 * time.Minute)},
		{Window: "6df48c29-1111-4111-8111-111111111111", Name: "claude", State: "working", Cwd: "/work/a", StateAt: ago(2 * time.Minute)},
		{Window: "dfbecb9b-2222-4222-8222-222222222222", Name: "claude", State: "idle", Cwd: "/work/b", StateAt: ago(4 * time.Minute)},
		{Window: "w6", Name: "unknown time", State: "working", Cwd: "/work/u"},
	}
	wide := []image.Point{{800, 480}}
	for _, tc := range []struct {
		name  string
		list  []agents.Agent
		sizes []image.Point
	}{
		{"long", long, wide},
		{"emoji", emoji, wide},
		{"subagents", subagentPanes(), wide},
		{"subrows", subrowPanes(), []image.Point{{800, 480}, {480, 800}, {480, 640}, {128, 296}}},
	} {
		for _, s := range tc.sizes {
			c := screen.NewSize(s.X, s.Y, false)
			Paint(c, agents.Build(tc.list, now), now)
			golden.Check(t, c, fmt.Sprintf("board-%s-%dx%d.png", tc.name, s.X, s.Y))
		}
	}
}

func TestPaintClears(t *testing.T) {
	c := screen.NewSize(800, 480, false)
	c.Fill(c.Bounds(), screen.Black, 0)
	Paint(c, fixture(t), now)
	if c.ColorIndexAt(780, 20) != 0 {
		t.Error("pixel (780, 20) is ink: Paint did not clear the canvas")
	}
}

// A long limit state drops the zone first, then "limit". A narrow column (152 px at 400x300) still fits it.
func TestStateText(t *testing.T) {
	st := titleBase
	s := "limit until 11:10am (Australia/Sydney)"
	for _, tc := range []struct {
		w    int
		want string // "": only check that it fits
	}{
		{1000, s},
		{textWidth(st, "limit until 11:10am"), "limit until 11:10am"},
		{160, "until 11:10am"}, // "limit until 11:10am" is wider than 160 px
		{textWidth(st, "until 11:10am"), "until 11:10am"},
		{152, ""}, {60, ""}, {20, ""},
	} {
		if got := stateText(st, s, tc.w); textWidth(st, got) > tc.w || tc.want != "" && got != tc.want {
			t.Errorf("%d px: %q, want %q", tc.w, got, tc.want)
		}
	}
}

// A reset on another day keeps its day and time: in the narrow column of a 400x300 board, "until" goes too.
func TestStateTextDay(t *testing.T) {
	if got := stateText(titleBase, "limit until Wed 23:58", 152); got != "Wed 23:58" {
		t.Errorf("%q, want %q", got, "Wed 23:58")
	}
}

func TestAgeText(t *testing.T) {
	if got := ageText(agents.Agent{}, now); got != "" {
		t.Errorf("StateAt 0: %q, want empty", got)
	}
	a := agents.Agent{StateAt: now.Add(-5 * time.Minute).UnixNano()}
	if got := ageText(a, now); got != "5m" {
		t.Errorf("5 minutes: %q", got)
	}
}

func TestBarEmoji(t *testing.T) {
	a := agents.Agent{Window: "w1", Name: "\U0001F98A fox", State: "working", Cwd: "/work/fox", StateAt: now.Add(-time.Minute).UnixNano()}
	m := agents.Build([]agents.Agent{a}, now)
	c := screen.NewSize(800, 480, false)
	Paint(c, m, now)
	// bar (10,430)-(790,470): the instance ends 10 px before the edge and starts with the emoji
	st := screen.TitleBarText
	l, r := instance(m, now)
	x0 := 790 - 10 - textWidth(st, l) - clockWidth(st, r)
	n := emojiSize(st)
	y := 430 + (40-st.LineHeight)/2 + 1 + (st.LineHeight-n)/2
	want := screen.NewSize(800, 480, false)
	icons.Emoji(want, x0+1, y, n)
	for py := y - 1; py < y+n+1; py++ {
		for px := x0; px < x0+n+2; px++ {
			if c.ColorIndexAt(px, py) != want.ColorIndexAt(px, py) {
				t.Fatalf("title bar emoji differs at (%d, %d)", px, py)
			}
		}
	}
	// the square is paper at its corners, and the bar around it has ink
	for _, p := range []image.Point{{x0, y - 1}, {x0 + n + 1, y - 1}, {x0, y + n}, {x0 + n + 1, y + n}} {
		if c.ColorIndexAt(p.X, p.Y) != 0 {
			t.Errorf("corner (%d, %d) of the paper square is ink", p.X, p.Y)
		}
	}
	ring := 0
	for px := x0 - 3; px < x0+n+5; px++ {
		ring += int(c.ColorIndexAt(px, y-2)) + int(c.ColorIndexAt(px, y+n+1))
	}
	if ring == 0 {
		t.Error("no ink on the bar around the paper square: the test does not prove the square")
	}
}

func TestBarArabicLabel(t *testing.T) {
	st := titleBarText
	for _, label := range []string{nur, "\u0633\u0644\u0627\u0645"} { // salaam has a lam-alef ligature
		a := agents.Agent{Window: "w1", Name: label, State: "working", Cwd: "/work/x", StateAt: now.Add(-time.Minute).UnixNano()}
		c := screen.NewSize(800, 480, false)
		Paint(c, agents.Build([]agents.Agent{a}, now), now)
		// bar (10,430)-(790,470): the shaped label, then the rest, end 10 px before the edge
		rest := " working 14:31  |  updated Mon 14:32"
		want := screen.NewSize(800, 480, false)
		want.FullView("", " ") // the bar background, as Paint draws it
		x := 780 - st.Width(shape(label)) - clockWidth(st, rest)
		top := 430 + (40-st.LineHeight)/2 + 1
		x += want.StrokedText(x, top, st, shape(label))
		want.StrokedText(x, top, st, rest)
		for py := 430; py < 470; py++ {
			for px := 400; px < 790; px++ {
				if c.ColorIndexAt(px, py) != want.ColorIndexAt(px, py) {
					t.Fatalf("%q: the bar differs at (%d, %d)", label, px, py)
				}
			}
		}
	}
}

func TestLabelDrawsNothing(t *testing.T) {
	thai := "\u0E2A\u0E27\u0E31\u0E2A\u0E14\u0E35"
	for _, tc := range []struct{ name, cwd, want string }{
		{thai, "/work/x", "x"},
		{"   ", "/work/x", "x"},
		{"   ", "", "w1"},
		{thai, "/work/" + thai, "w1"},
		{"\u05E9\u05DC\u05D5\u05DD", "/work/x", "x"}, // Hebrew
		{"\U0001F1E6", "/work/x", "x"},               // a lone regional indicator
		{"\u3164", "/work/x", "x"},                   // Hangul filler
		{"\U0001F98A", "/work/x", "\U0001F98A"},
		{"ok", "/work/x", "ok"},
	} {
		a := agents.Agent{Window: "w1", Name: tc.name, State: "working", Cwd: tc.cwd, StateAt: now.Add(-time.Minute).UnixNano()}
		if got, _ := instance(agents.Build([]agents.Agent{a}, now), now); got != tc.want {
			t.Errorf("name %q, cwd %q: label %q, want %q", tc.name, tc.cwd, got, tc.want)
		}
	}
}

func TestBarGapAfterTitle(t *testing.T) {
	// 440x300: bar (10,250)-(430,290); "Agents" starts at x 48. Find a label that leaves a gap of 10 to 19 px.
	end := 10 + 38 + titleBarText.Width("Agents")
	label, gap := "J", 1000
	for n := 0; n < 100; n++ {
		label += "i"
		l, r := instance(agents.Build([]agents.Agent{{Window: "w1", Name: label, State: "working", Cwd: "/work/j", StateAt: now.Add(-time.Minute).UnixNano()}}, now), now)
		gap = 420 - 10 - textWidth(titleBarText, l) - textWidth(titleBarText, r) - 38 - titleBarText.Width("Agents")
		if gap < 20 {
			break
		}
	}
	if gap < 10 {
		t.Fatalf("test setup: gap %d, label %q", gap, label)
	}
	a := agents.Agent{Window: "w1", Name: label, State: "working", Cwd: "/work/j", StateAt: now.Add(-time.Minute).UnixNano()}
	c := screen.NewSize(440, 300, false)
	Paint(c, agents.Build([]agents.Agent{a}, now), now)
	want := screen.NewSize(440, 300, false)
	Paint(want, agents.Build(nil, now), now)
	for y := 250; y < 290; y++ {
		for x := end; x < end+20; x++ {
			if c.ColorIndexAt(x, y) != want.ColorIndexAt(x, y) {
				t.Fatalf("label %q: ink within 20 px of \"Agents\" at (%d, %d)", label, x, y)
			}
		}
	}
}

// A label is the name, else the folder, else the short id. A label that two pane rows share gets the short id.
func TestLabelCollision(t *testing.T) {
	thai, hebrew := "สวัสดี", "שלום"
	for _, want := range []map[string]agents.Agent{
		{"claude 6df48c29": {Window: "6df48c29-a41b-46ad-b4bc-d2025cc1d431", Name: "claude"},
			"claude dfbecb9b": {Window: "dfbecb9b-0000", Name: "claude"}, "solo": {Window: "11111111-2", Name: "solo"},
			"x": {Window: "22222222-3", Cwd: "/work/x"}, "6df48c29": {Window: "6df48c29-a41b-46ad-b4bc-d2025cc1d431"}},
		// the same last folder part, and a name equal to it
		{"x 6df48c29": {Window: "6df48c29-1111", Cwd: "/work/x"}, "x dfbecb9b": {Window: "dfbecb9b-2222", Cwd: "/other/x"},
			"x 11111111": {Window: "11111111-3333", Name: "x"}},
		// names that draw nothing, over the same last folder part
		{"x 11111111": {Window: "11111111-aaaa", Name: thai, Cwd: "/work/x"},
			"x 22222222": {Window: "22222222-bbbb", Name: hebrew, Cwd: "/other/x"},
			"solo":       {Window: "33333333-cccc", Name: "solo", Cwd: "/work/y"}},
		// one such name twice: the folder and the short id, not an id after a name that draws nothing
		{"x 11111111": {Window: "11111111-aaaa", Name: thai, Cwd: "/work/x"},
			"x 22222222": {Window: "22222222-bbbb", Name: thai, Cwd: "/work/x"}},
	} {
		var list []agents.Agent
		for _, a := range want {
			list = append(list, a)
		}
		m := agents.Build(list, now)
		for l, a := range want {
			if got := labelOf(m, a, titleBase); got != l {
				t.Errorf("labelOf(%+v) = %q, want %q", a, got, l)
			}
		}
	}
}

// subagentPanes is one lead with a child pane and 1 subagent, and one lead with 3 subagents (and 1 done).
func subagentPanes() []agents.Agent {
	sub := func(id, desc, state string, age time.Duration) agents.Subagent {
		return agents.Subagent{ID: id, Description: desc, State: state, StartedAt: now.Add(-age).UnixNano()}
	}
	return []agents.Agent{
		{Window: "w1", Name: "parser rewrite", State: "working", Cwd: "/work/parser", StateAt: now.Add(-20 * time.Minute).UnixNano(),
			Subagents: 1, SubagentList: []agents.Subagent{sub("a1", "find every caller of Parse", "running", 4*time.Minute)}},
		{Window: "w2", Name: "api tests", State: "working", Cwd: "/work/parser", StateAt: now.Add(-2 * time.Minute).UnixNano(),
			Root: &agents.Ref{Window: "w1"}},
		{Window: "w3", Name: "docs site", State: "working", Cwd: "/work/docs", StateAt: now.Add(-30 * time.Minute).UnixNano(),
			Subagents: 3, SubagentList: []agents.Subagent{
				sub("b0", "old task", "done", time.Hour),
				sub("b1", "check every link in the install and setup pages", "running", 12*time.Minute),
				sub("b2", "review the install page", "running", 6*time.Minute),
				sub("b3", "", "running", 2*time.Minute),
			}},
	}
}

func TestSubagentListReplacesCount(t *testing.T) {
	as := subagentPanes()
	want := screen.NewSize(800, 480, false)
	Paint(want, agents.Build(as, now), now)
	for i := range as {
		as[i].Subagents = 0
	}
	got := screen.NewSize(800, 480, false)
	Paint(got, agents.Build(as, now), now)
	for y := 0; y < 480; y++ {
		for x := 0; x < 800; x++ {
			if got.ColorIndexAt(x, y) != want.ColorIndexAt(x, y) {
				t.Fatalf("a lead with a subagent list draws its count: (%d, %d) differs", x, y)
			}
		}
	}
}

// A subagent row with no description, or one that draws nothing, shows "subagent". It shares the label with no short
// id, also with a pane of that name.
func TestSubagentLabel(t *testing.T) {
	l := agents.Agent{Window: "w1", Name: "lead", State: "working", StateAt: now.Add(-time.Hour).UnixNano(), SubagentList: []agents.Subagent{
		{ID: "a", State: "running", StartedAt: now.Add(-time.Minute).UnixNano()},
		{ID: "b", State: "running", StartedAt: now.Add(-2 * time.Minute).UnixNano()},
		{ID: "c", Description: "สวัสดี", State: "running", StartedAt: now.Add(-3 * time.Minute).UnixNano()},
	}}
	pane := agents.Agent{Window: "w2", Name: "subagent", State: "working", StateAt: now.Add(-3 * time.Minute).UnixNano()}
	m := agents.Build([]agents.Agent{l, pane}, now)
	rows, _, _ := agents.Page(m.Rows, 10, 0)
	for _, r := range rows {
		if got := labelOf(m, r.Agent, titleBase); r.Agent.Window != "w1" && got != "subagent" {
			t.Errorf("%s: label %q, want %q", r.Agent.Window, got, "subagent")
		}
	}
}

// subrowPanes: an unread done lead with subagents and 2 idle child panes, quiet and working leads with
// subagents, a child pane with its own subagent, and a pane that needs the person. Rows shrink to fit the board.
func subrowPanes() []agents.Agent {
	pane := func(win, name, state, cwd string, age time.Duration, descs ...string) agents.Agent {
		a := agents.Agent{Window: win, Name: name, State: state, Cwd: cwd, StateAt: now.Add(-age).UnixNano(), Subagents: len(descs),
			SubagentList: []agents.Subagent{{ID: win + "x", Description: "an old task", State: "done", StartedAt: now.Add(-2 * time.Hour).UnixNano()}}}
		for i, d := range descs {
			a.SubagentList = append(a.SubagentList, agents.Subagent{ID: fmt.Sprint(win, i), Description: d, State: "running",
				StartedAt: now.Add(-age/2 + time.Duration(i)*time.Minute).UnixNano()})
		}
		return a
	}
	deploy := pane("w1", "deploy-check", "needs_input", "/work/ops", 25*time.Minute)
	deploy.BlockedBy, deploy.Focused = "approval", true
	brief := pane("w6", "board brief", "done", "/work/site", 6*time.Minute, "fix the row layout")
	brief.Root = &agents.Ref{Window: "w5"}
	notes := pane("w2", "release-notes", "done", "/work/shop", 4*time.Minute, "fix the cart audit items", "fix the billing audit items",
		"fix the stock audit items")
	notes.FinishedUnread = true
	shots := pane("w7", "screen shots", "idle", "/work/shop", 42*time.Hour)
	tour := pane("w8", "tour draft", "idle", "/work/shop", 41*time.Hour)
	shots.Root, tour.Root = &agents.Ref{Window: "w2"}, &agents.Ref{Window: "w2"}
	return []agents.Agent{
		deploy, notes, shots, tour,
		pane("w3", "data-migration", "idle", "/work/warehouse", 30*time.Minute, "move the order tables", "move the user tables",
			"check the foreign keys", "find old indexes"),
		pane("w4", "api-tests", "working", "/work/api", 22*time.Minute, "find flaky tests"),
		pane("w5", "review queue", "done", "/work/site", 40*time.Minute),
		brief,
	}
}

// The last row says "N more agents", then "N more" when that does not fit. It never puts "+N" after a name.
func TestMoreText(t *testing.T) {
	for _, tc := range []struct {
		more, w int
		want    string
	}{
		{7, 700, "7 more agents"},
		{1, 700, "1 more agent"},
		{7, screen.TitleBase.Width("7 more agents") - 1, "7 more"},
	} {
		if got := moreText(screen.TitleBase, tc.more, tc.w); got != tc.want {
			t.Errorf("%d in %d px: %q, want %q", tc.more, tc.w, got, tc.want)
		}
	}
}

// The overlay line says "N more agents need you", never "+N". Shorter forms only when it does not fit.
func TestMoreNeedText(t *testing.T) {
	for _, tc := range []struct {
		more, w int
		want    string
	}{
		{3, 400, "3 more agents need you"},
		{1, 400, "1 more agent needs you"},
		{3, 160, "3 more need you"},
		{3, 90, "3 more"},
	} {
		if got := moreNeedText(tc.more, tc.w); got != tc.want {
			t.Errorf("moreNeedText(%d, %d) = %q, want %q", tc.more, tc.w, got, tc.want)
		}
	}
}

// A strip shows at least 3 rows, or 2 rows and a fold row, and no tiles.
func TestCompactRows(t *testing.T) {
	m := fixture(t)
	for _, s := range []image.Point{{296, 128}, {250, 122}, {128, 296}} {
		if !Compact(screen.NewSize(s.X, s.Y, false)) {
			t.Errorf("%v is not compact", s)
		}
	}
	if Compact(screen.NewSize(400, 300, false)) || Compact(screen.NewSize(800, 480, false)) {
		t.Error("400x300 or 800x480 is compact")
	}
	if got := compactLine(m, 280); got != "3 need you, 6 of 11 working" {
		t.Errorf("compactLine = %q", got)
	}
	if got := compactLine(m, 100); got != "3 need you" {
		t.Errorf("compactLine 100 = %q", got)
	}
}

// A board with room for fewer than 3 agent rows drops the top line, so one more row fits.
func TestCompactDropsTopLine(t *testing.T) {
	lay := func(w, h int) image.Rectangle { return image.Rect(3, 3, w-3, h-3-22-3) }
	if line, slots := compactPlan(lay(250, 122), 11); line || slots < 4 {
		t.Errorf("250x122: line %v, slots %d, want no line and 4 slots", line, slots)
	}
	if line, slots := compactPlan(lay(296, 128), 11); !line || slots != 4 {
		t.Errorf("296x128: line %v, slots %d, want the line and 4 slots", line, slots)
	}
	if line, _ := compactPlan(lay(250, 122), 3); !line {
		t.Error("3 rows fit with the line: it stays")
	}
}

// A child row on a narrow board takes a short tick, not the full tree indent.
func TestCompactChildIndent(t *testing.T) {
	if tiny.indent > 8 {
		t.Errorf("tiny indent %d, want 8 or less", tiny.indent)
	}
	c := screen.NewSize(128, 296, false)
	r := agents.Row{Agent: agents.Agent{Name: "child", State: "working", StateAt: now.UnixNano()}, Word: agents.Working, Child: true}
	row(c, image.Rect(3, 3, 125, 100), agents.Model{}, r, 20, now, tiny)
	ink := false
	for x := 3; x < 3+tiny.indent; x++ {
		for y := 10; y < 30; y++ {
			ink = ink || c.ColorIndexAt(x, y) == 1
		}
	}
	if !ink {
		t.Error("no tick before the child icon")
	}
}

// An urgent lead with its subagent row cut shows the count after its state word when the column has room.
func TestStateWithNote(t *testing.T) {
	st := screen.TitleBase
	if got := stateWithNote(st, "approval", "2 subagents", 400); got != "approval, 2 subagents" {
		t.Errorf("room: %q", got)
	}
	if got := stateWithNote(st, "approval", "2 subagents", textWidth(st, "approval")+5); got != "approval" {
		t.Errorf("no room: %q", got)
	}
	if got := stateWithNote(st, "approval", "", 400); got != "approval" {
		t.Errorf("no note: %q", got)
	}
}

// Pages 2 and later show "page K of N" in the title bar; after the last page comes page 1. The compact board too.
func TestBoardPages(t *testing.T) {
	var list []agents.Agent
	for i := range 14 {
		list = append(list, agents.Agent{Window: fmt.Sprint(i), Name: fmt.Sprint("agent ", i), State: "working",
			StateAt: now.Add(-time.Duration(20-i) * time.Minute).UnixNano()})
	}
	for _, s := range []image.Point{{800, 480}, {296, 128}} {
		m := agents.Build(list, now)
		first := screen.NewSize(s.X, s.Y, false)
		pages := Paint(first, m, now)
		if pages < 2 {
			t.Fatalf("%v: %d pages, want 2 or more", s, pages)
		}
		m.Page = 1
		second := screen.NewSize(s.X, s.Y, false)
		Paint(second, m, now)
		if s.X == 800 {
			golden.Check(t, second, "board-page2-800x480.png")
		}
		m.Page = pages
		wrap := screen.NewSize(s.X, s.Y, false)
		Paint(wrap, m, now)
		if bytes.Equal(first.Pix, second.Pix) || !bytes.Equal(first.Pix, wrap.Pix) {
			t.Errorf("%v: page 2 equals page 1, or page %d is not page 1", s, pages+1)
		}
	}
	if n := Paint(screen.NewSize(800, 480, false), agents.Build(list[:3], now), now); n != 1 {
		t.Errorf("3 agents fit: %d pages, want 1", n)
	}
	for _, tc := range []struct {
		page, pages int
		want        string
	}{{0, 1, "Agents"}, {0, 3, "Agents"}, {1, 3, "Agents, page 2 of 3"}, {5, 3, "Agents, page 3 of 3"}} {
		if got := pageTitle(tc.page, tc.pages); got != tc.want {
			t.Errorf("pageTitle(%d, %d) = %q, want %q", tc.page, tc.pages, got, tc.want)
		}
	}
}

// On a board under 320 px wide a limit row has no state column: it shows its reset time at the right end.
func TestNarrowLimitRow(t *testing.T) {
	for _, tc := range []struct {
		name    string
		w, h    int
		resets  string
		st      screen.Style
		compact bool
	}{
		{"compact", 296, 128, "", text16, true}, // the tiny row: only a short state goes before the name
		{"regular", 330, 480, "2026-12-07T15:00:00Z", titleBase, false},
	} {
		c := screen.NewSize(tc.w, tc.h, false)
		a := agents.Agent{Window: "w1", Name: "api", State: "limit_reached", LimitResets: tc.resets}
		m := agents.Build([]agents.Agent{a}, now)
		right := tc.w
		if tc.compact {
			PaintRows(c, c.Bounds(), m, now)
		} else {
			Paint(c, m, now)
			right -= screen.Gap
		}
		s := agents.StateWord(a, now)
		x := right - textWidth(tc.st, s)
		found := false
		for y := 0; y+tc.st.LineHeight <= tc.h && !found; y++ {
			found = inkIn(c, image.Rect(x, y, right, y+tc.st.LineHeight)) > 0 && shows(c, x, y, right, tc.st, s)
		}
		if !found {
			t.Errorf("%s: no %q at the right end", tc.name, s)
		}
	}
}

// The footer keeps its place when only the digits of a time change ("1" is narrower than the other digits).
func TestBarKeepsPlace(t *testing.T) {
	bar := func(rest string) *screen.Canvas {
		c := screen.NewSize(800, 40, false)
		drawBar(c, c.Bounds(), fullBar, "Agents", agents.Idle, "audit fixes", rest)
		return c
	}
	a, b := bar(" done 11:11  |  updated Mon 11:11"), bar(" done 14:32  |  updated Mon 14:32")
	for y := range 40 {
		for x := range 500 { // the label is left of this column
			if a.ColorIndexAt(x, y) != b.ColorIndexAt(x, y) {
				t.Fatalf("pixel (%d, %d) moved", x, y)
			}
		}
	}
}

// A new minute changes the age only: the cut name of a narrow row and the name in the overlay head stay in place.
func TestAgeKeepsNames(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
		keep image.Rectangle // left of the age
	}{
		{"row", 128, 296, image.Rect(0, 0, 80, 60)},
		{"overlay head", 800, 480, image.Rect(100, 120, 640, 160)},
	} {
		paint := func(ago time.Duration) *screen.Canvas {
			a := agents.Agent{Window: "w1", Name: "a long pane name for a narrow row", State: "working", StateAt: now.Add(-ago).UnixNano()}
			c := screen.NewSize(tc.w, tc.h, false)
			if tc.w < 320 {
				Paint(c, agents.Build([]agents.Agent{a}, now), now)
			} else {
				overlayBox(c, a, "deploy check", 0, now, true, false)
			}
			return c
		}
		a, b := paint(time.Minute), paint(44*time.Minute)
		for y := tc.keep.Min.Y; y < tc.keep.Max.Y; y++ {
			for x := tc.keep.Min.X; x < tc.keep.Max.X; x++ {
				if a.ColorIndexAt(x, y) != b.ColorIndexAt(x, y) {
					t.Fatalf("%s: pixel (%d, %d) moved", tc.name, x, y)
				}
			}
		}
	}
}
