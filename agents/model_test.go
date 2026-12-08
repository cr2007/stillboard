package agents

import (
	"encoding/json"
	"fmt"
	"reflect"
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

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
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

func TestOrder(t *testing.T) {
	e := ag("5", "e", "done", 5*time.Minute)
	e.FinishedUnread = true
	m := Build([]Agent{
		ag("1", "a", "working", 18*time.Minute), ag("2", "b", "working", 2*time.Minute),
		ag("3", "c", "needs_input", 4*time.Minute), ag("4", "d", "idle", time.Hour), e,
	}, now)
	if got := names(m); !eq(got, []string{"c", "e", "a", "b", "d"}) {
		t.Fatalf("order %v", got)
	}
}

func child(a Agent, lead string) Agent { a.Root = &Ref{Window: lead}; return a }

func TestTreeShowsTwoChildren(t *testing.T) {
	c1 := child(ag("2", "C1", "working", time.Minute), "1")
	c2 := child(ag("3", "C2", "working", 3*time.Minute), "1")
	m := Build([]Agent{ag("4", "W", "working", 30*time.Minute), ag("1", "L", "working", 10*time.Minute), c2, c1}, now)
	if got := names(m); !eq(got, []string{"W", "L", "C2", "C1"}) {
		t.Fatalf("order %v", got)
	}
	if m.Rows[0].Child || m.Rows[1].Child || !m.Rows[2].Child || !m.Rows[3].Child || m.Rows[2].More != 0 {
		t.Fatalf("rows %+v", m.Rows)
	}
}

func TestTreeCollapsesThreeOrMore(t *testing.T) {
	d := child(ag("3", "D", "done", 2*time.Minute), "1")
	d.FinishedUnread = true
	m := Build([]Agent{
		ag("1", "L", "working", time.Minute),
		child(ag("2", "A", "working", time.Minute), "1"), d,
		child(ag("4", "B", "working", 3*time.Minute), "1"), child(ag("5", "I", "idle", 4*time.Minute), "1"),
	}, now)
	if got := names(m); !eq(got, []string{"L", "D"}) {
		t.Fatalf("order %v", got)
	}
	if !m.Rows[1].Child || m.Rows[1].More != 3 {
		t.Fatalf("row %+v", m.Rows[1])
	}
	if m.Counts != [3]int{0, 1, 3} {
		t.Fatalf("counts %v", m.Counts)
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
	if m.Overlay == nil || m.Overlay.Name != "B" || m.MoreNeedYou != 1 {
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

func TestOrderNeedsInputFirst(t *testing.T) {
	m := Build([]Agent{
		ag("1", "limit", "limit_reached", 2*time.Hour), ag("2", "err", "errored", 7*time.Minute),
		ag("3", "needs3m", "needs_input", 3*time.Minute), ag("4", "needs90s", "needs_input", 90*time.Second),
	}, now)
	if got := names(m); !eq(got, []string{"needs3m", "needs90s", "limit", "err"}) {
		t.Fatalf("order %v", got)
	}
}

func TestUnknownTime(t *testing.T) {
	unk := Agent{Window: "1", Name: "unk", State: "working"}
	m := Build([]Agent{unk, ag("2", "known", "working", 5*time.Minute)}, now)
	if got := names(m); !eq(got, []string{"known", "unk"}) {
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

func TestLabel(t *testing.T) {
	a := Agent{Window: "6df48c29-a41b-46ad-b4bc-d2025cc1d431", Name: "claude"}
	b := Agent{Window: "dfbecb9b-0000", Name: "claude"}
	c := Agent{Window: "11111111-2", Name: "solo"}
	d := Agent{Window: "22222222-3", Cwd: "/work/x"}
	e := Agent{Window: "6df48c29-a41b-46ad-b4bc-d2025cc1d431"}
	m := Build([]Agent{a, b, c, d, e}, now)
	for want, ag := range map[string]Agent{"claude 6df48c29": a, "claude dfbecb9b": b, "solo": c, "x": d, "6df48c29": e} {
		if got := m.Label(ag); got != want {
			t.Errorf("Label = %q, want %q", got, want)
		}
	}
}

func FuzzBuild(f *testing.F) {
	f.Add(uint8(3), int64(0), uint8(1), true)
	f.Add(uint8(13), int64(1796653680000000000), uint8(2), false)
	states := []string{"needs_input", "errored", "limit_reached", "done", "working", "idle", "none"}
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
		if m.Counts[0]+m.Counts[1]+m.Counts[2] != m.Active {
			t.Fatalf("counts %v active %d", m.Counts, m.Active)
		}
		total := 0
		for _, r := range m.Rows {
			total += 1 + r.More
		}
		if total != len(list) {
			t.Fatalf("rows stand for %d of %d agents", total, len(list))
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

func TestStateWordUnknownBlockedBy(t *testing.T) {
	a := Agent{State: "needs_input", BlockedBy: "other"}
	if got := StateWord(a, time.UTC); got != "needs you" {
		t.Errorf("StateWord = %q, want %q", got, "needs you")
	}
}

func TestLabelSameFolder(t *testing.T) {
	a := Agent{Window: "6df48c29-1111", Cwd: "/work/x"}
	b := Agent{Window: "dfbecb9b-2222", Cwd: "/other/x"}
	c := Agent{Window: "11111111-3333", Name: "x"}
	m := Build([]Agent{a, b, c}, now)
	for want, ag := range map[string]Agent{"x 6df48c29": a, "x dfbecb9b": b, "x 11111111": c} {
		if got := m.Label(ag); got != want {
			t.Errorf("Label = %q, want %q", got, want)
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
		{"future", []Agent{ag("1", "a", "needs_input", -time.Minute)}, at("14:33:20")},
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

func TestSubagentRows(t *testing.T) {
	for _, tc := range []struct {
		running int
		names   []string
		more    int
	}{
		{1, []string{"L", "s0"}, 0},
		{2, []string{"L", "s1", "s0"}, 0},
		{4, []string{"L", "s3"}, 3},
	} {
		l := ag("1", "L", "working", time.Minute)
		for i := range tc.running {
			l.SubagentList = append(l.SubagentList, sub(fmt.Sprint("a", i), fmt.Sprint("s", i), "running", time.Duration(i+1)*time.Minute))
		}
		l.SubagentList = append(l.SubagentList, sub("x", "finished", "done", time.Hour))
		m := Build([]Agent{l, ag("2", "W", "working", 10*time.Second)}, now)
		got := names(m)
		if !eq(got[:len(got)-1], tc.names) {
			t.Errorf("%d running: rows %v, want %v then W", tc.running, got, tc.names)
			continue
		}
		r := m.Rows[1]
		if !r.Child || !r.Agent.Sub || r.More != tc.more || r.Word != Working {
			t.Errorf("%d running: row %+v", tc.running, r)
		}
		if m.Counts != [3]int{0, 0, 2} || m.Active != 2 || m.Working != 2 || m.Overlay != nil || m.Last == nil || m.Last.Window != "2" {
			t.Errorf("%d running: counts %v active %d working %d overlay %v last %+v", tc.running, m.Counts, m.Active, m.Working, m.Overlay, m.Last)
		}
	}
}

func TestSubagentAgent(t *testing.T) {
	l := ag("1", "L", "idle", time.Hour)
	l.SubagentList = []Subagent{sub("a", "run with API_KEY=abc123", "running", 5*time.Minute)}
	m := Build([]Agent{l}, now)
	if len(m.Rows) != 2 {
		t.Fatalf("rows %+v", m.Rows)
	}
	want := Agent{Window: "1/a", Name: "run with API_KEY=***", State: "working", StateAt: l.SubagentList[0].StartedAt, Root: &Ref{Window: "1"}, Sub: true}
	if got := m.Rows[1].Agent; !reflect.DeepEqual(got, want) {
		t.Errorf("agent %+v, want %+v", got, want)
	}
	if m.Counts != [3]int{} || m.Active != 0 || m.Last == nil || m.Last.Window != "1" {
		t.Errorf("counts %v active %d last %+v", m.Counts, m.Active, m.Last)
	}
	l.SubagentList[0].Description = " "
	if got := Build([]Agent{l}, now).Rows[1].Agent.Name; got != "subagent" {
		t.Errorf("empty description: name %q, want %q", got, "subagent")
	}
}

func TestSubagentsNextToChildPanes(t *testing.T) {
	l := ag("1", "L", "working", time.Hour)
	l.SubagentList = []Subagent{sub("a", "S", "running", 5*time.Minute)}
	c := child(ag("2", "C", "working", 2*time.Minute), "1")
	if got := names(Build([]Agent{l, c}, now)); !eq(got, []string{"L", "S", "C"}) {
		t.Errorf("one pane, one subagent: %v", got)
	}
	d := child(ag("3", "D", "needs_input", time.Minute), "1")
	m := Build([]Agent{l, c, d}, now)
	if got := names(m); !eq(got, []string{"L", "D"}) || m.Rows[1].More != 2 {
		t.Errorf("two panes, one subagent: %v, more %d", got, m.Rows[1].More)
	}
}

// A subagent shows only under the pane that owns it. The subagents of a child pane are a "+N" on its row.
func TestChildPaneSubagentsStayOnItsRow(t *testing.T) {
	l := ag("1", "L", "done", time.Hour)
	c := child(ag("2", "C", "done", 2*time.Minute), "1")
	c.FinishedUnread = true
	c.Subagents = 1
	c.SubagentList = []Subagent{sub("b", "T", "running", 10*time.Minute)}
	m := Build([]Agent{l, c}, now)
	if got := names(m); !eq(got, []string{"L", "C"}) || m.Rows[0].More != 0 || m.Rows[1].More != 1 {
		t.Errorf("subagent of a child pane: %v, rows %+v, want [L C] with C +1", got, m.Rows)
	}
	// a running count with no list still shows on the child row
	c.Subagents, c.SubagentList = 2, nil
	if m := Build([]Agent{l, c}, now); len(m.Rows) != 2 || m.Rows[1].More != 2 {
		t.Errorf("child count with no list: rows %+v", m.Rows)
	}
}

func TestSubagentsNotListed(t *testing.T) {
	l := ag("1", "L", "working", time.Hour)
	l.Subagents = 20
	for i := range 16 {
		l.SubagentList = append(l.SubagentList, sub(fmt.Sprint("a", i), fmt.Sprint("s", i), "running", time.Duration(i+1)*time.Minute))
	}
	m := Build([]Agent{l}, now)
	if got := names(m); !eq(got, []string{"L", "s15"}) || m.Rows[0].More != 0 || m.Rows[1].More != 19 {
		t.Errorf("20 running, 16 listed: %v, more %d and %d, want [L s15], 0 and 19", got, m.Rows[0].More, m.Rows[1].More)
	}
	// the missing ones go on the last subagent row, never on a child pane
	l.Subagents, l.SubagentList = 3, l.SubagentList[:1]
	m = Build([]Agent{l, child(ag("2", "C", "working", 30*time.Second), "1")}, now)
	if got := names(m); !eq(got, []string{"L", "s0", "C"}) || m.Rows[1].More != 2 || m.Rows[2].More != 0 {
		t.Errorf("3 running, 1 listed, 1 pane: %v, rows %+v", got, m.Rows)
	}
	// with no subagent row, the count goes after the lead name
	for _, list := range [][]Subagent{nil, {sub("x", "finished", "done", time.Minute)}} {
		l.Subagents, l.SubagentList = 2, list
		if m := Build([]Agent{l}, now); len(m.Rows) != 1 || m.Rows[0].More != 2 {
			t.Errorf("count 2, list %v: rows %+v", list, m.Rows)
		}
	}
}

func TestIdleLeadWithSubagentsCountsAsWorking(t *testing.T) {
	l := ag("1", "L", "idle", time.Hour)
	l.Subagents, l.SubagentList = 1, []Subagent{sub("a", "S", "running", time.Minute)}
	d := ag("2", "D", "done", time.Hour)
	d.Subagents, d.FinishedUnread = 1, true // the word done stays done
	m := Build([]Agent{l, d}, now)
	if m.Counts != [3]int{0, 1, 1} || m.Working != 1 || m.Active != 2 {
		t.Errorf("counts %v working %d active %d, want [0 1 1], 1, 2", m.Counts, m.Working, m.Active)
	}
	if r := m.Rows[1]; r.Agent.Window != "1" || r.Word != Idle { // the done tree sorts first
		t.Errorf("lead row %+v, want its own word idle", r)
	}
}
