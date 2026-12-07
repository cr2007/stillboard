package agents

import (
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
	bl.BlockedBy = "x"
	dn := ag("6", "dn", "done", time.Minute)
	dn.FinishedUnread = true
	m := Build([]Agent{
		ag("1", "a", "needs_input", time.Minute), ag("2", "b", "errored", time.Minute),
		ag("3", "c", "working", time.Minute), bl, dn,
		ag("7", "e", "done", time.Minute), ag("8", "f", "idle", time.Minute),
	}, now)
	// done+unread is Done, plain done is Idle; here dn adds one Done and bl one Blocked
	if m.Counts != [4]int{2, 1, 1, 1} || m.Working != 1 || m.Active != 5 {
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
	c1.BlockedBy = "x"
	c2 := child(ag("3", "C2", "working", 3*time.Minute), "1")
	m := Build([]Agent{ag("4", "W", "working", 30*time.Minute), ag("1", "L", "working", 10*time.Minute), c2, c1}, now)
	if got := names(m); !eq(got, []string{"L", "C1", "C2", "W"}) {
		t.Fatalf("order %v", got)
	}
	if m.Rows[0].Child || !m.Rows[1].Child || !m.Rows[2].Child || m.Rows[1].More != 0 {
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
	if m.Counts != [4]int{0, 0, 1, 3} {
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
