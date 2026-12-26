package agents

import (
	"slices"
	"testing"
	"time"
)

// TestBuildTies checks the edge rules of Build: grandchild panes, Waiting, ties and the Hold edge (TestOverlay has MoreNeedYou).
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
		if m.Waiting != 1 || m.Counts[Working] != 0 {
			t.Fatalf("waiting %d working %d, want 1, 0", m.Waiting, m.Counts[Working])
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

// TestFoldCounts checks that the first tree folds its panes when two trees have as many.
func TestFoldCounts(t *testing.T) {
	pane := func(win, lead string) Agent { return child(ag(win, win, "working", time.Minute), lead) }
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
}
