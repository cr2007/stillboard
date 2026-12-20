package agents

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 7, 14, 32, 0, 0, time.UTC)

func ag(win, name, state string, age time.Duration) Agent {
	return Agent{Window: win, Name: name, State: state, StateAt: now.Add(-age).UnixNano()}
}

func names(m Model) []string {
	var out []string
	for _, r := range m.Rows {
		out = append(out, r.Agent.Name)
	}
	return out
}

func TestCounts(t *testing.T) {
	bl := ag("5", "bl", "working", time.Minute)
	dn := ag("6", "dn", "done", time.Minute)
	dn.FinishedUnread = true
	m := Build([]Agent{
		ag("1", "a", "needs_input", time.Minute), ag("2", "b", "errored", time.Minute),
		ag("3", "c", "working", time.Minute), bl, dn,
		ag("7", "e", "done", time.Minute), ag("8", "f", "idle", time.Minute),
	}, now)
	// done+unread is Done, plain done is Idle
	if m.Counts != [3]int{2, 1, 2} || m.Working != 2 || m.Active != 5 {
		t.Fatalf("counts %v working %d active %d", m.Counts, m.Working, m.Active)
	}
}

// Rows sort by word, needs_input before the other urgent states, then the oldest first.
func TestOrder(t *testing.T) {
	e := ag("5", "e", "done", 5*time.Minute)
	e.FinishedUnread = true
	for _, tc := range []struct {
		list []Agent
		want []string
	}{
		{[]Agent{ag("1", "a", "working", 18*time.Minute), ag("2", "b", "working", 2*time.Minute),
			ag("3", "c", "needs_input", 4*time.Minute), ag("4", "d", "idle", time.Hour), e}, []string{"c", "e", "a", "b", "d"}},
		{[]Agent{ag("1", "limit", "limit_reached", 2*time.Hour), ag("2", "err", "errored", 7*time.Minute),
			ag("3", "needs3m", "needs_input", 3*time.Minute), ag("4", "needs90s", "needs_input", 90*time.Second)},
			[]string{"needs3m", "needs90s", "limit", "err"}},
	} {
		if got := names(Build(tc.list, now)); !slices.Equal(got, tc.want) {
			t.Errorf("order %v, want %v", got, tc.want)
		}
	}
}

func child(a Agent, lead string) Agent { a.Root = &Ref{Window: lead}; return a }

func TestTreeShowsTwoChildren(t *testing.T) {
	c1 := child(ag("2", "C1", "working", time.Minute), "1")
	c2 := child(ag("3", "C2", "working", 3*time.Minute), "1")
	m := Build([]Agent{ag("4", "W", "working", 30*time.Minute), ag("1", "L", "working", 10*time.Minute), c2, c1}, now)
	if got := names(m); !slices.Equal(got, []string{"W", "L", "C2", "C1"}) {
		t.Fatalf("order %v", got)
	}
	if m.Rows[0].Child || m.Rows[1].Child || !m.Rows[2].Child || !m.Rows[3].Child {
		t.Fatalf("rows %+v", m.Rows)
	}
}

// Build gives every child pane a row, idle ones last. Fit folds them only when they do not fit.
func TestTreeShowsEveryChild(t *testing.T) {
	d := child(ag("3", "D", "done", 2*time.Minute), "1")
	d.FinishedUnread = true
	m := Build([]Agent{
		ag("1", "L", "working", time.Minute),
		child(ag("2", "A", "working", time.Minute), "1"), d,
		child(ag("4", "B", "working", 3*time.Minute), "1"), child(ag("5", "I", "idle", 4*time.Minute), "1"),
	}, now)
	if got := names(m); !slices.Equal(got, []string{"L", "D", "B", "A", "I"}) {
		t.Fatalf("order %v", got)
	}
	if got := show(m, 30); !slices.Equal(got, []string{"L", "D", "B", "A", "I"}) {
		t.Errorf("30 slots: %v", got)
	}
	if m.Counts != [3]int{0, 1, 3} {
		t.Fatalf("counts %v", m.Counts)
	}
}

// Child panes that do not fit fold into a row of their own, never into "+N" after a name. The fold row has the
// word of its most urgent pane.
func TestChildPanesFoldIntoTheirOwnRow(t *testing.T) {
	n := child(ag("2", "N", "needs_input", 5*time.Minute), "1")
	d := child(ag("3", "D", "done", 4*time.Minute), "1")
	d.FinishedUnread = true
	list := []Agent{ag("1", "L", "working", time.Hour), n, d,
		child(ag("4", "W1", "working", 3*time.Minute), "1"), child(ag("5", "W2", "working", 2*time.Minute), "1"),
		child(ag("6", "W3", "working", time.Minute), "1")}
	m := Build(list, now)
	for _, tc := range []struct {
		slots int
		want  []string
	}{
		{6, []string{"L", "N", "D", "W1", "W2", "W3"}},
		{5, []string{"L", "N", "D", "W1", "2 more panes:working"}},
		{3, []string{"L", "N", "4 more panes:done"}},
		{2, []string{"L", "5 panes:needs you"}},
		{1, []string{"6 more agents"}},
	} {
		if got := show(m, tc.slots); !slices.Equal(got, tc.want) {
			t.Errorf("%d slots: %v, want %v", tc.slots, got, tc.want)
		}
	}
	rows, _, _ := Page(m.Rows, 3, 0)
	if r := rows[2]; !r.Child || !r.Agent.Sub || r.Word != Done || r.Agent.StateAt != d.StateAt {
		t.Errorf("fold row %+v, want the word and age of D", r)
	}
}

func TestOrphanChildIsTopLevel(t *testing.T) {
	m := Build([]Agent{child(ag("2", "O", "working", time.Minute), "gone")}, now)
	if len(m.Rows) != 1 || m.Rows[0].Child {
		t.Fatalf("rows %+v", m.Rows)
	}
}

func TestOverlayPick(t *testing.T) {
	d := ag("4", "D", "needs_input", 2*time.Minute)
	d.Focused = true
	m := Build([]Agent{
		ag("1", "A", "needs_input", 30*time.Second), ag("2", "B", "needs_input", 5*time.Minute),
		ag("3", "C", "needs_input", 10*time.Second), d, ag("5", "E", "errored", 10*time.Minute),
		ag("6", "F", "needs_input", -time.Minute),
	}, now)
	if m.Overlay == nil || m.Overlay.Name != "B" || m.MoreNeedYou != 2 { // F starts in the future: it counts as passed
		t.Fatalf("overlay %+v more %d", m.Overlay, m.MoreNeedYou)
	}
}

func TestOverlayNoneForErrorAndLimit(t *testing.T) {
	m := Build([]Agent{ag("1", "a", "errored", time.Hour), ag("2", "b", "limit_reached", time.Hour)}, now)
	if m.Overlay != nil {
		t.Fatalf("overlay %+v", m.Overlay)
	}
}

func TestLast(t *testing.T) {
	m := Build([]Agent{ag("1", "a", "idle", time.Hour), ag("2", "b", "working", time.Second), ag("3", "c", "idle", time.Minute)}, now)
	if m.Last == nil || m.Last.Name != "b" {
		t.Fatalf("last %+v", m.Last)
	}
	if Build(nil, now).Last != nil {
		t.Fatal("empty list must give nil Last")
	}
}

func TestUnknownTime(t *testing.T) {
	unk := Agent{Window: "1", Name: "unk", State: "working"}
	m := Build([]Agent{unk, ag("2", "known", "working", 5*time.Minute)}, now)
	if got := names(m); !slices.Equal(got, []string{"known", "unk"}) {
		t.Fatalf("order %v", got)
	}
	if Build([]Agent{unk, {Window: "3", State: "idle"}}, now).Last != nil {
		t.Fatal("Last must be nil when no time is known")
	}
	nu := Agent{Window: "4", Name: "nu", State: "needs_input"}
	if m := Build([]Agent{nu}, now); m.Overlay == nil || m.Overlay.Name != "nu" {
		t.Fatalf("overlay %+v", m.Overlay)
	}
	m = Build([]Agent{nu, ag("5", "k", "needs_input", time.Minute)}, now)
	if m.Overlay.Name != "k" || m.MoreNeedYou != 1 {
		t.Fatalf("overlay %+v more %d", m.Overlay, m.MoreNeedYou)
	}
	// a known one that has not passed the hold does not block the unknown one
	m = Build([]Agent{nu, ag("6", "fresh", "needs_input", time.Second)}, now)
	if m.Overlay.Name != "nu" || m.MoreNeedYou != 0 {
		t.Fatalf("overlay %+v more %d", m.Overlay, m.MoreNeedYou)
	}
}

// A label is the name, else the folder, else the short id. A label that two agents share gets the short id.
func TestLabel(t *testing.T) {
	for _, want := range []map[string]Agent{
		{"claude 6df48c29": {Window: "6df48c29-a41b-46ad-b4bc-d2025cc1d431", Name: "claude"},
			"claude dfbecb9b": {Window: "dfbecb9b-0000", Name: "claude"}, "solo": {Window: "11111111-2", Name: "solo"},
			"x": {Window: "22222222-3", Cwd: "/work/x"}, "6df48c29": {Window: "6df48c29-a41b-46ad-b4bc-d2025cc1d431"}},
		// the same last folder part, and a name equal to it
		{"x 6df48c29": {Window: "6df48c29-1111", Cwd: "/work/x"}, "x dfbecb9b": {Window: "dfbecb9b-2222", Cwd: "/other/x"},
			"x 11111111": {Window: "11111111-3333", Name: "x"}},
	} {
		var list []Agent
		for _, a := range want {
			list = append(list, a)
		}
		m := Build(list, now)
		for l, a := range want {
			if got := m.Label(a); got != l {
				t.Errorf("Label(%+v) = %q, want %q", a, got, l)
			}
		}
	}
}

func FuzzBuild(f *testing.F) {
	f.Add(uint8(3), int64(0), uint8(1), true)
	f.Add(uint8(13), int64(1796653680000000000), uint8(2), false)
	states := []string{"needs_input", "errored", "limit_reached", "done", "working", "idle", "none", "unknown"}
	f.Fuzz(func(t *testing.T, n uint8, at int64, seed uint8, unread bool) {
		var list []Agent
		for i := 0; i < int(n%20); i++ {
			a := Agent{Window: string(rune('a' + i)), Name: "n", State: states[(i+int(seed))%len(states)],
				StateAt: at * int64(i%3), FinishedUnread: unread, Focused: i%4 == 0}
			if i > 0 && (i+int(seed))%3 != 0 {
				a.Root = &Ref{Window: string(rune('a' + (i+int(seed))%int(n%20)))}
			}
			list = append(list, a)
		}
		m := Build(list, now)
		unknown := 0
		for _, a := range list {
			if WordOf(a) == Unknown || word(a) == Unknown {
				unknown++
			}
		}
		if m.Counts[0]+m.Counts[1]+m.Counts[2]+unknown != m.Active {
			t.Fatalf("counts %v active %d", m.Counts, m.Active)
		}
		if len(m.Rows) != len(list) {
			t.Fatalf("%d rows for %d agents", len(m.Rows), len(list))
		}
		for slots := 1; slots <= len(list)+1; slots++ { // with 0 slots there is no room for "N more agents"
			rows, more, _ := Page(m.Rows, slots, 0)
			total := more
			for _, r := range rows {
				var k int
				switch _, err := fmt.Sscanf(r.Agent.Name, "%d", &k); {
				case !r.Agent.Sub:
					total++
				case err == nil && (strings.HasSuffix(r.Agent.Name, " pane") || strings.HasSuffix(r.Agent.Name, " panes")):
					total += k
				}
			}
			if total != len(list) || len(rows) > slots || more > 0 && len(rows) >= slots {
				t.Fatalf("%d slots: %d rows and %d more stand for %d of %d agents", slots, len(rows), more, total, len(list))
			}
		}
		for _, a := range list {
			_ = m.Label(a)
		}
	})
}

func TestUnknownTimeOverlayByWindow(t *testing.T) {
	a := Agent{Window: "a", Name: "first", State: "needs_input"}
	b := Agent{Window: "b", Name: "second", State: "needs_input"}
	for _, list := range [][]Agent{{a, b}, {b, a}} {
		if m := Build(list, now); m.Overlay.Name != "first" || m.MoreNeedYou != 1 {
			t.Errorf("order %s%s: overlay %q more %d", list[0].Window, list[1].Window, m.Overlay.Name, m.MoreNeedYou)
		}
	}
}

func TestNextHold(t *testing.T) {
	at := func(s string) time.Time {
		d, err := time.Parse("15:04:05", s)
		if err != nil {
			t.Fatal(err)
		}
		return time.Date(2026, 12, 7, d.Hour(), d.Minute(), d.Second(), 0, time.UTC)
	}
	focused := ag("1", "a", "needs_input", 5*time.Second)
	focused.Focused = true
	unknown := Agent{Window: "1", Name: "a", State: "needs_input", StateAt: 0}
	cases := []struct {
		name string
		list []Agent
		want time.Time
	}{
		{"one held", []Agent{ag("1", "a", "needs_input", 5*time.Second)}, at("14:32:15")},
		{"earliest of two", []Agent{ag("1", "a", "needs_input", 5*time.Second), ag("2", "b", "needs_input", 12*time.Second)}, at("14:32:08")},
		{"focused", []Agent{focused}, time.Time{}},
		{"already past", []Agent{ag("1", "a", "needs_input", 30*time.Second)}, time.Time{}},
		{"no time", []Agent{unknown}, time.Time{}},
		{"errored", []Agent{ag("1", "a", "errored", 5*time.Second)}, time.Time{}},
		{"future", []Agent{ag("1", "a", "needs_input", -time.Minute)}, time.Time{}},
	}
	for _, c := range cases {
		if got := Build(c.list, now).NextHold; !got.Equal(c.want) {
			t.Errorf("%s: NextHold = %v, want %v", c.name, got, c.want)
		}
	}
}

func sub(id, desc, state string, age time.Duration) Subagent {
	return Subagent{ID: id, Description: desc, State: state, StartedAt: now.Add(-age).UnixNano()}
}

func TestSubagentDecode(t *testing.T) {
	var a Agent
	in := `{"window_id":"1","subagent_list":[{"id":"s1","type":"Explore","description":"find the parser","state":"running","started_at":5,"ended_at":0,"tools":3}]}`
	if err := json.Unmarshal([]byte(in), &a); err != nil {
		t.Fatal(err)
	}
	if want := []Subagent{{ID: "s1", Description: "find the parser", State: "running", StartedAt: 5}}; !reflect.DeepEqual(a.SubagentList, want) {
		t.Fatalf("list %+v, want %+v", a.SubagentList, want)
	}
}

// show gives the rows that Fit picks for slots, one string each: the name, and ":" and the state text when the
// row has one. The last string is "N more agents" when rows do not fit.
func show(m Model, slots int) []string {
	rows, more, _ := Page(m.Rows, slots, 0)
	var out []string
	for _, r := range rows {
		s := r.Agent.Name
		if r.State != "" {
			s += ":" + r.State
		}
		out = append(out, s)
	}
	if more > 0 {
		out = append(out, fmt.Sprintf("%d more agents", more))
	}
	return out
}

func withSubs(a Agent, ages ...time.Duration) Agent {
	for i, age := range ages {
		a.SubagentList = append(a.SubagentList, sub(fmt.Sprint(a.Window, "s", i), fmt.Sprint(a.Name, i), "running", age))
	}
	a.SubagentList = append(a.SubagentList, sub(a.Window+"x", "finished", "done", time.Hour))
	a.Subagents = len(ages)
	return a
}

// subFixture: a needs-you pane, a read done lead with 3 subagents, an idle lead with 4, a working lead with 1,
// and a read done lead with a child pane that has its own subagent.
func subFixture() []Agent {
	n := ag("1", "N", "needs_input", 25*time.Minute)
	n.Focused = true
	return []Agent{
		n,
		withSubs(ag("2", "R", "done", time.Hour), 12*time.Minute, 8*time.Minute, 5*time.Minute),
		withSubs(ag("3", "D", "idle", 30*time.Minute), 19*time.Minute, 16*time.Minute, 14*time.Minute, 10*time.Minute),
		withSubs(ag("4", "A", "working", 22*time.Minute), 3*time.Minute),
		ag("5", "Q", "done", 40*time.Minute),
		withSubs(child(ag("6", "K", "done", 6*time.Minute), "5"), time.Minute),
	}
}

func TestSubagentShrinkOrder(t *testing.T) {
	m := Build(subFixture(), now)
	for _, tc := range []struct {
		size  string
		slots int
		want  []string
	}{
		{"480x800", 16, []string{"N", "R:working", "R0", "R1", "R2", "D:working", "D0", "D1", "D2", "D3",
			"A", "A0", "Q", "K:1 subagent"}},
		{"480x640", 12, []string{"N", "R:working", "R0", "R1", "R2", "D:working", "D0", "3 more subagents",
			"A", "A0", "Q", "K:1 subagent"}},
		{"800x480", 8, []string{"N", "R:working", "3 subagents", "D:4 subagents", "A", "A0", "Q", "K:1 subagent"}},
		// no subagent row fits: no pane goes off the board for them, then "+N more" for the panes
		{"128x296", 4, []string{"N", "R:3 subagents", "D:4 subagents", "3 more agents"}},
		{"296x128", 0, nil},
	} {
		if got := show(m, tc.slots); !slices.Equal(got, tc.want) {
			t.Errorf("%s, %d slots: %v, want %v", tc.size, tc.slots, got, tc.want)
		}
	}
	// a working lead with no subagent row: the count is its state word
	if got := show(Build(subFixture()[3:4], now), 1); !slices.Equal(got, []string{"A:1 subagent"}) {
		t.Errorf("working lead, 1 slot: %v", got)
	}
}

// A quiet lead with running subagents is working: icon, state word and counts agree.
func TestQuietLeadWithSubagentsIsWorking(t *testing.T) {
	m := Build(subFixture(), now)
	if m.Counts != [3]int{1, 0, 4} || m.Working != 4 || m.Active != 5 {
		t.Errorf("counts %v working %d active %d, want [1 0 4], 4, 5", m.Counts, m.Working, m.Active)
	}
	for _, r := range m.Rows {
		want := map[string]Word{"N": NeedsYou, "R": Working, "D": Working, "A": Working, "Q": Idle, "K": Working}[r.Agent.Name]
		if r.Word != want {
			t.Errorf("%s: word %v, want %v", r.Agent.Name, r.Word, want)
		}
	}
	// the row age is the time since its first subagent started; the last event keeps the pane time
	if r := m.Rows[1]; r.Agent.StateAt != now.Add(-12*time.Minute).UnixNano() {
		t.Errorf("R age from %v", time.Unix(0, r.Agent.StateAt))
	}
	if m.Last == nil || m.Last.Name != "K" || m.Last.StateAt != now.Add(-6*time.Minute).UnixNano() {
		t.Errorf("last %+v", m.Last)
	}
}

// A lead that needs the person, or that is done and unread, keeps its word. Its subagents show under it.
func TestUrgentLeadKeepsWordWithSubagents(t *testing.T) {
	for _, l := range []Agent{ag("1", "L", "needs_input", time.Hour), ag("1", "L", "done", time.Hour)} {
		l.FinishedUnread = true
		l = withSubs(l, 5*time.Minute, 2*time.Minute)
		m := Build([]Agent{l}, now)
		if w := WordOf(l); m.Rows[0].Word != w || m.Counts[w] != 1 || m.Working != 0 {
			t.Errorf("%s: row %+v counts %v", l.State, m.Rows[0], m.Counts)
		}
		if got := show(m, 3); !slices.Equal(got, []string{"L", "L0", "L1"}) {
			t.Errorf("%s, 3 slots: %v", l.State, got)
		}
		// the word stays, and the smallest form of the subagents is one row, never "+N" after the name
		if got := show(m, 2); !slices.Equal(got, []string{"L", "2 subagents"}) {
			t.Errorf("%s, 2 slots: %v", l.State, got)
		}
		if got := show(m, 1); !slices.Equal(got, []string{"L"}) { // the pane stays; its subagent row gives way
			t.Errorf("%s, 1 slot: %v", l.State, got)
		}
	}
}

// Child panes and subagents count apart.
func TestChildPaneFoldWithSubagents(t *testing.T) {
	l := withSubs(ag("1", "L", "working", time.Hour), 5*time.Minute, 2*time.Minute)
	list := []Agent{l}
	for i, name := range []string{"C1", "C2", "C3"} {
		list = append(list, child(ag(fmt.Sprint(i+2), name, "working", time.Duration(i+1)*time.Minute), "1"))
	}
	m := Build(list, now)
	if got := show(m, 10); !slices.Equal(got, []string{"L", "L0", "L1", "C3", "C2", "C1"}) {
		t.Errorf("10 slots: %v", got)
	}
	// subagent rows give way first, then the child panes fold
	if got := show(m, 4); !slices.Equal(got, []string{"L:2 subagents", "C3", "C2", "C1"}) {
		t.Errorf("4 slots: %v", got)
	}
	if got := show(m, 2); !slices.Equal(got, []string{"L:2 subagents", "3 panes:working"}) {
		t.Errorf("2 slots: %v", got)
	}
}

// A subagent shows only under the pane that owns it. The subagents of a working child pane are the state word
// of its row. A child pane with an urgent word keeps it, with no "+N".
func TestChildPaneSubagentsStayOnItsRow(t *testing.T) {
	l := ag("1", "L", "done", time.Hour)
	c := withSubs(child(ag("2", "C", "idle", 2*time.Minute), "1"), 10*time.Minute)
	if got := show(Build([]Agent{l, c}, now), 10); !slices.Equal(got, []string{"L", "C:1 subagent"}) {
		t.Errorf("quiet child pane: %v", got)
	}
	c.State, c.FinishedUnread = "done", true
	if got := show(Build([]Agent{l, c}, now), 10); !slices.Equal(got, []string{"L", "C"}) {
		t.Errorf("unread done child pane: %v", got)
	}
	// a running count with no list still shows
	c.State, c.Subagents, c.SubagentList = "working", 2, nil
	if got := show(Build([]Agent{l, c}, now), 10); !slices.Equal(got, []string{"L", "C:2 subagents"}) {
		t.Errorf("child count with no list: %v", got)
	}
}

func TestSubagentsNotListed(t *testing.T) {
	l := ag("1", "L", "working", time.Hour)
	for i := range 16 {
		l.SubagentList = append(l.SubagentList, sub(fmt.Sprint("a", i), fmt.Sprint("s", i), "running", time.Duration(20-i)*time.Minute))
	}
	l.Subagents = 20 // tuios lists at most 16
	m := Build([]Agent{l}, now)
	got := show(m, 30)
	if len(got) != 18 || got[1] != "s0" || got[16] != "s15" || got[17] != "4 more subagents" {
		t.Errorf("20 running, 16 listed, 30 slots: %v", got)
	}
	if got := show(m, 4); !slices.Equal(got, []string{"L", "s0", "s1", "18 more subagents"}) {
		t.Errorf("20 running, 4 slots: %v", got)
	}
	l.Subagents = 17
	if got := show(Build([]Agent{l}, now), 30); len(got) != 18 || got[17] != "1 more subagent" {
		t.Errorf("17 running, 16 listed: %v", got)
	}
	// a count with no list: one row, then the state word
	l.Subagents, l.SubagentList = 20, nil
	if got := show(Build([]Agent{l}, now), 2); !slices.Equal(got, []string{"L", "20 subagents"}) {
		t.Errorf("count only, 2 slots: %v", got)
	}
	if got := show(Build([]Agent{l}, now), 1); !slices.Equal(got, []string{"L:20 subagents"}) {
		t.Errorf("count only, 1 slot: %v", got)
	}
}

func TestSubagentAgent(t *testing.T) {
	l := ag("1", "L", "idle", time.Hour)
	l.SubagentList = []Subagent{sub("a", "run with API_KEY=abc123", "running", 5*time.Minute)}
	rows, _, _ := Page(Build([]Agent{l}, now).Rows, 5, 0)
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	want := Agent{Window: "1/a", Name: "run with API_KEY=***", State: "working", StateAt: l.SubagentList[0].StartedAt, Root: &Ref{Window: "1"}, Sub: true}
	if got := rows[1].Agent; !reflect.DeepEqual(got, want) || rows[1].Word != Working || !rows[1].Child {
		t.Errorf("row %+v, want agent %+v", rows[1], want)
	}
	l.SubagentList[0].Description = " "
	if rows, _, _ := Page(Build([]Agent{l}, now).Rows, 5, 0); rows[1].Agent.Name != "subagent" {
		t.Errorf("empty description: name %q, want %q", rows[1].Agent.Name, "subagent")
	}
}

func TestFitPanes(t *testing.T) {
	rows := make([]Row, 10)
	if shown, more, _ := Page(rows, 4, 0); len(shown) != 3 || more != 7 {
		t.Errorf("10 rows, 4 slots: %d shown, more %d; want 3, 7", len(shown), more)
	}
	rows[9].Child = true // a lead with one child pane goes as a whole
	if shown, more, _ := Page(rows, 9, 0); len(shown) != 8 || more != 2 {
		t.Errorf("a lead and its child pane at the end, 9 slots: %d shown, more %d; want 8, 2", len(shown), more)
	}
	if shown, more, _ := Page(rows[:3], 4, 0); len(shown) != 3 || more != 0 {
		t.Errorf("3 rows, 4 slots: %d shown, more %d; want 3, 0", len(shown), more)
	}
	if shown, more, _ := Page(rows, 0, 0); len(shown) != 0 || more != 0 {
		t.Errorf("no slots: %d shown, more %d; want 0, 0", len(shown), more)
	}
}

// The live case: an unread done lead with 3 running subagents and 2 idle child panes. Idle child panes fold
// into one row before the last subagent row goes, then go to "+N more": running work outranks idle panes.
func TestIdlePanesFoldBeforeSubagents(t *testing.T) {
	x := withSubs(ag("3", "X", "done", 4*time.Minute), 48*time.Minute, 48*time.Minute, 44*time.Minute)
	x.FinishedUnread = true
	audit := ag("1", "audit", "done", 8*time.Minute)
	audit.FinishedUnread = true
	m := Build([]Agent{
		audit, withSubs(child(ag("2", "brief", "done", 22*time.Minute), "1"), 20*time.Minute, 10*time.Minute),
		x, child(ag("4", "I1", "idle", 42*time.Hour), "3"), child(ag("5", "I2", "idle", 42*time.Hour), "3"),
		withSubs(ag("6", "ait", "idle", 6*time.Minute), 6*time.Minute),
		withSubs(ag("7", "pg", "working", time.Minute), 7*time.Minute),
	}, now)
	for _, tc := range []struct {
		slots int
		want  []string
	}{
		{12, []string{"audit", "brief:2 subagents", "X", "X0", "X1", "X2", "I1", "I2", "ait:working", "ait0", "pg", "pg0"}},
		{11, []string{"audit", "brief:2 subagents", "X", "X0", "X1", "X2", "2 idle panes:idle", "ait:working", "ait0", "pg", "pg0"}},
		{8, []string{"audit", "brief:2 subagents", "X", "3 subagents", "2 idle panes:idle", "ait:1 subagent", "pg", "pg0"}},
		// then the subagent row of an urgent lead goes before a pane does; "N more agents" counts panes
		{6, []string{"audit", "brief:2 subagents", "X", "ait:1 subagent", "pg:1 subagent", "2 more agents"}},
		{5, []string{"audit", "brief:2 subagents", "X", "ait:1 subagent", "3 more agents"}},
	} {
		if got := show(m, tc.slots); !slices.Equal(got, tc.want) {
			t.Errorf("%d slots: %v, want %v", tc.slots, got, tc.want)
		}
	}
	// one idle child pane keeps its own row: a fold gives no room
	m = Build([]Agent{x, child(ag("4", "I1", "idle", 42*time.Hour), "3")}, now)
	if got := show(m, 3); !slices.Equal(got, []string{"X", "3 subagents", "I1"}) {
		t.Errorf("one idle pane, 3 slots: %v", got)
	}
}

// The last subagent row of an urgent lead never pushes a pane off the board. An idle pane at the end goes first.
func TestUrgentSubagentRowGivesWayToPanes(t *testing.T) {
	l := withSubs(ag("1", "L", "needs_input", time.Hour), 5*time.Minute, 2*time.Minute)
	m := Build([]Agent{l, ag("2", "W", "working", time.Minute), ag("3", "I", "idle", time.Hour)}, now)
	for _, tc := range []struct {
		slots int
		want  []string
	}{
		{5, []string{"L", "L0", "L1", "W", "I"}},
		{4, []string{"L", "2 subagents", "W", "I"}},
		{3, []string{"L", "W", "1 more agents"}},
	} {
		if got := show(m, tc.slots); !slices.Equal(got, tc.want) {
			t.Errorf("%d slots: %v, want %v", tc.slots, got, tc.want)
		}
	}
}

// When Fit cuts the "N subagents" row of an urgent lead, the lead row keeps the count as a note.
func TestCutSubagentRowLeavesNote(t *testing.T) {
	l := withSubs(ag("1", "L", "needs_input", time.Hour), 5*time.Minute, 2*time.Minute)
	m := Build([]Agent{l, ag("2", "W", "working", time.Minute), ag("3", "I", "idle", time.Hour)}, now)
	if rows, _, _ := Page(m.Rows, 3, 0); rows[0].Note != "2 subagents" {
		t.Errorf("note %q, want %q", rows[0].Note, "2 subagents")
	}
	if rows, _, _ := Page(m.Rows, 5, 0); rows[0].Note != "" {
		t.Errorf("note %q with the rows shown, want none", rows[0].Note)
	}
}

// Page k+1 is Fit on the trees that page k cut. After the last page comes page 1.
func TestPage(t *testing.T) {
	var list []Agent
	for i := range 7 {
		list = append(list, ag(fmt.Sprint(i), fmt.Sprint("W", i), "working", time.Duration(10-i)*time.Minute))
	}
	rows := Build(list, now).Rows
	for _, tc := range []struct {
		k, pages int
		want     []string
	}{
		{0, 3, []string{"W0", "W1", "5 more agents"}},
		{1, 3, []string{"W2", "W3", "3 more agents"}},
		{2, 3, []string{"W4", "W5", "W6"}},
		{3, 3, []string{"W0", "W1", "5 more agents"}},
	} {
		if got, pages := page(rows, 3, tc.k); !slices.Equal(got, tc.want) || pages != tc.pages {
			t.Errorf("page %d: %v of %d, want %v of %d", tc.k, got, pages, tc.want, tc.pages)
		}
	}
	if got, pages := page(rows, 9, 1); len(got) != 7 || pages != 1 {
		t.Errorf("all rows fit: %v of %d pages, want 7 rows of 1", got, pages)
	}
	if got, pages := page(rows, 1, 1); !slices.Equal(got, []string{"7 more agents"}) || pages != 1 {
		t.Errorf("no room for a tree: %v of %d pages, want only the count of 1", got, pages)
	}
}

// Idle child panes that page 1 folds or drops stay off: their lead is on page 1.
func TestPageIdleChildStaysOff(t *testing.T) {
	rows := Build([]Agent{ag("1", "L", "working", time.Hour), child(ag("2", "I", "idle", time.Hour), "1"),
		ag("3", "W1", "working", time.Minute), ag("4", "W2", "working", time.Minute), ag("5", "W3", "working", time.Minute)}, now).Rows
	if got, pages := page(rows, 3, 0); !slices.Equal(got, []string{"L", "W1", "3 more agents"}) || pages != 2 {
		t.Errorf("page 1: %v of %d", got, pages)
	}
	if got, _ := page(rows, 3, 1); !slices.Equal(got, []string{"W2", "W3"}) {
		t.Errorf("page 2: %v", got)
	}
}

func page(rows []Row, slots, k int) ([]string, int) {
	shown, more, pages := Page(rows, slots, k)
	var out []string
	for _, r := range shown {
		out = append(out, r.Agent.Name)
	}
	if more > 0 {
		out = append(out, fmt.Sprintf("%d more agents", more))
	}
	return out, pages
}

// A long Root chain costs linear time. rootOf used to scan the whole list for each step: 1000 agents took about 3 s.
func TestBuildLongChain(t *testing.T) {
	list := make([]Agent, 5000)
	for i := range list {
		list[i] = ag(fmt.Sprint("w", i), "", "working", time.Minute)
		if i > 0 {
			list[i].Root = &Ref{Window: fmt.Sprint("w", i-1)}
		}
	}
	start := time.Now()
	m := Build(list, now)
	// The quadratic walk took 3.1 s for 1000 agents, so over a minute for 5000. 20 s leaves room for a busy CI runner.
	if d := time.Since(start); d > 20*time.Second {
		t.Fatalf("Build took %v", d)
	}
	if len(m.Rows) == 0 || m.Rows[0].Agent.Window != "w0" {
		t.Fatalf("the chain does not sit under w0: %d rows", len(m.Rows))
	}
}

// The wall clock stepped back after the agent began to wait: a start in the future counts as passed, so the overlay opens.
func TestClockStepBackOpensOverlay(t *testing.T) {
	l := []Agent{{Window: "w", Name: "x", State: "needs_input", StateAt: now.Add(4 * time.Hour).UnixNano()}}
	if Build(l, now).Overlay == nil {
		t.Error("a wait that starts in the future holds the overlay")
	}
}

// A state that stillboard does not know counts as active, shows as its own word and opens no overlay.
func TestUnknownState(t *testing.T) {
	m := Build([]Agent{{Window: "a", Name: "a", State: "unknown", StateAt: now.Add(-time.Hour).UnixNano()}, ag("b", "b", "idle", time.Hour)}, now)
	if m.Active != 1 || m.Overlay != nil || m.Rows[0].Word != Unknown || m.Rows[1].Word != Idle || m.Counts != [3]int{} {
		t.Errorf("model %+v", m)
	}
}

// A question of a pane that its lead marked quiet opens no overlay. An approval of that pane still does.
func TestQuietQuestionNoOverlay(t *testing.T) {
	for by, want := range map[string]bool{"question": false, "approval": true} {
		a := ag("1", "q", "needs_input", time.Minute)
		a.Quiet, a.BlockedBy = true, by
		if got := Build([]Agent{a}, now).Overlay != nil; got != want {
			t.Errorf("quiet %s: overlay %v, want %v", by, got, want)
		}
	}
}
