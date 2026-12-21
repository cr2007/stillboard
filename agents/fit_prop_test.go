package agents

import (
	"fmt"
	"testing"

	"pgregory.net/rapid"
)

// panes counts the panes that the shown rows stand for: a fold row "3 idle panes" stands for 3, a subagent row for none.
func panes(shown []Row) int {
	n := 0
	for _, r := range shown {
		var k int
		switch _, err := fmt.Sscanf(r.Agent.Name, "%d ", &k); {
		case !r.Agent.Sub:
			n++
		case len(r.Agent.Window) > 5 && r.Agent.Window[len(r.Agent.Window)-5:] == "/fold" && err == nil:
			n += k
		}
	}
	return n
}

// Rule: the rows of fit have room, and no pane goes away with no sign: it has a row, is in a fold row, or is in "N
// more agents". The trees that go are the last ones, so no pane goes before a less urgent one.
func TestFitProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		rows := Build(genList(t), now).Rows
		slots := rapid.IntRange(1, 24).Draw(t, "slots")
		shown, more, cut := fit(rows, slots)
		used := len(shown)
		if more > 0 {
			used++ // the "N more agents" row
		}
		if used > slots {
			t.Fatalf("%d rows in %d slots", used, slots)
		}
		if n := panes(shown); n+more != len(rows) {
			t.Fatalf("%d panes shown and %d more, want %d", n, more, len(rows))
		}
		if n := len(cut); n > 0 {
			for i, r := range cut {
				if w := rows[len(rows)-n+i].Agent.Window; r.Agent.Window != w {
					t.Fatalf("cut %d is %q, want the end of the list: %q", i, r.Agent.Window, w)
				}
			}
		}
	})
}

// Rule: the pages of the board show each lead once, in the order of the list. With 2 slots a lead and its pane have no
// room next to "N more agents", so the page can be empty; every display size has 4 slots or more.
func TestPageProp(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		rows := Build(genList(t), now).Rows
		slots := rapid.IntRange(3, 24).Draw(t, "slots")
		var want, got []string
		for _, r := range rows {
			if !r.Child {
				want = append(want, r.Agent.Window)
			}
		}
		_, _, n := Page(rows, slots, 0)
		for k := range n {
			shown, _, _ := Page(rows, slots, k)
			for _, r := range shown {
				if !r.Child {
					got = append(got, r.Agent.Window)
				}
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("the pages show the leads %v, want %v", got, want)
		}
	})
}
