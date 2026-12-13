package agents

import (
	"slices"
	"testing"
	"time"
)

// TestBuildTies checks the edge rules of Build: grandchild panes, Waiting, MoreNeedYou, ties and the Hold edge.
func TestBuildTies(t *testing.T) {
	t.Run("grandchild sits under its root", func(t *testing.T) {
		a := ag("A", "A", "working", time.Minute)
		b := child(ag("B", "B", "working", time.Minute), "A")
		c := child(ag("C", "C", "working", time.Minute), "B")
		m := Build([]Agent{c, b, a}, now)
		var got []string
		for _, r := range m.Rows {
			got = append(got, r.Agent.Name)
			if r.Child != (r.Agent.Name != "A") {
				t.Errorf("row %s: Child = %v", r.Agent.Name, r.Child)
			}
		}
		if !slices.Equal(got, []string{"A", "B", "C"}) {
			t.Fatalf("rows %v, want C flat under A", got)
		}
	})
	t.Run("Waiting counts needs_input", func(t *testing.T) {
		m := Build([]Agent{ag("1", "a", "needs_input", time.Minute)}, now)
		if m.Waiting != 1 || m.Working != 0 {
			t.Fatalf("waiting %d working %d, want 1, 0", m.Waiting, m.Working)
		}
	})
	t.Run("MoreNeedYou boundary", func(t *testing.T) {
		zero := Build(nil, now)
		one := Build([]Agent{ag("1", "a", "needs_input", time.Minute)}, now)
		two := Build([]Agent{ag("1", "a", "needs_input", time.Minute), ag("2", "b", "needs_input", time.Minute)}, now)
		if zero.MoreNeedYou != 0 || one.MoreNeedYou != 0 || two.MoreNeedYou != 1 {
			t.Fatalf("more %d, %d, %d; want 0, 0, 1", zero.MoreNeedYou, one.MoreNeedYou, two.MoreNeedYou)
		}
	})
	t.Run("Overlay and Last ties go to the first agent", func(t *testing.T) {
		list := []Agent{ag("1", "a", "needs_input", time.Minute), ag("2", "b", "needs_input", time.Minute)}
		m := Build(list, now)
		if m.Overlay.Name != "a" || m.Last.Name != "a" {
			t.Fatalf("overlay %s last %s, want a, a", m.Overlay.Name, m.Last.Name)
		}
	})
	t.Run("Hold edge is not held", func(t *testing.T) {
		m := Build([]Agent{ag("1", "a", "needs_input", Hold)}, now)
		if m.Overlay == nil || !m.NextHold.IsZero() {
			t.Fatalf("overlay %v next hold %v; an agent exactly Hold old must pass", m.Overlay, m.NextHold)
		}
	})
}

// TestFoldCounts checks the counts in "N more panes" and "N more subagents", and the pick on equal pane counts.
func TestFoldCounts(t *testing.T) {
	pane := func(win, lead string) Agent { return child(ag(win, win, "working", time.Minute), lead) }
	t.Run("more panes", func(t *testing.T) {
		m := Build([]Agent{ag("L", "L", "working", time.Minute), pane("p1", "L"), pane("p2", "L"), pane("p3", "L"), pane("p4", "L")}, now)
		got := show(m, 3)
		if !slices.Contains(got, "3 more panes:working") {
			t.Fatalf("rows %v", got)
		}
	})
	t.Run("one pane row", func(t *testing.T) {
		m := Build([]Agent{ag("L", "L", "working", time.Minute), pane("p1", "L"), pane("p2", "L"), pane("p3", "L")}, now)
		if got := show(m, 2); !slices.Contains(got, "3 panes:working") {
			t.Fatalf("rows %v", got)
		}
	})
	t.Run("equal pane counts fold the first tree", func(t *testing.T) {
		var list []Agent
		for _, l := range []string{"A", "B"} {
			list = append(list, ag(l, l, "working", time.Minute))
			for _, p := range []string{"1", "2", "3"} {
				list = append(list, pane(l+p, l))
			}
		}
		got := show(Build(list, now), 7)
		if !slices.Contains(got, "2 more panes:working") || slices.Index(got, "2 more panes:working") > slices.Index(got, "B") {
			t.Fatalf("rows %v, want the fold under A", got)
		}
	})
	t.Run("more subagents", func(t *testing.T) {
		m := Build([]Agent{withSubs(ag("L", "L", "working", time.Minute), 4*time.Minute, 3*time.Minute, 2*time.Minute, time.Minute)}, now)
		got := show(m, 3)
		if !slices.Contains(got, "3 more subagents") {
			t.Fatalf("rows %v", got)
		}
	})
	t.Run("one subagent row", func(t *testing.T) {
		m := Build([]Agent{withSubs(ag("L", "L", "working", time.Minute), 4*time.Minute, 3*time.Minute, time.Minute)}, now)
		if got := show(m, 2); !slices.Contains(got, "3 subagents") {
			t.Fatalf("rows %v", got)
		}
	})
}
