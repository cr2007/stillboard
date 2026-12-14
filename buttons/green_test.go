package buttons

import (
	"testing"
	"time"

	"github.com/cr2007/stillboard/agents"
)

func ag(w, state string) agents.Agent {
	return agents.Agent{Window: w, State: state, StateAt: time.Unix(1_800_000_000, 0).UnixNano()}
}

func model(l ...agents.Agent) agents.Model { return agents.Build(l, time.Unix(1_800_001_000, 0)) }

func TestGreenTarget(t *testing.T) {
	a, b, c := ag("a", "needs_input"), ag("b", "needs_input"), ag("c", "errored")
	b.StateAt += 10
	c.StateAt += 20
	w := ag("w", "working")
	lim := ag("l", "limit_reached")
	lim.StateAt -= 100
	foc := ag("f", "needs_input")
	foc.Focused = true
	sub := ag("s", "working")
	sub.Subagents = 2
	focused := func(a agents.Agent) agents.Agent { a.Focused = true; return a }
	x, y, z := ag("x", "errored"), ag("y", "errored"), ag("z", "errored") // errored rows give no overlay
	y.StateAt += 10
	z.StateAt += 20

	cases := []struct {
		name string
		m    agents.Model
		last string
		want string // "" means next page
	}{
		{"none", model(w, ag("i", "idle")), "", ""},
		{"first", model(a, b, c, w), "", "a"},
		{"next", model(a, b, c, w), "a", "b"},
		{"overlay pane first", model(a, b, c, w), "b", "a"}, // a waits longest: the overlay names it
		{"board order with no overlay", model(ag("x", "errored"), ag("y", "errored"), ag("z", "errored")), "y", "z"},
		{"wraps", model(a, b, c, w), "c", "a"},
		{"last gone", model(a, b, c), "zz", "a"},
		{"limit skipped", model(lim, a), "", "a"},
		{"only limit", model(lim, w), "", ""},
		{"lone focused", model(foc, w), "f", ""},
		{"focused with others", model(a, foc), "a", "a"}, // f has the focus already: a press there changes nothing
		{"first focused", model(focused(a), b, c), "", "b"},
		{"overlay after the focus", model(a, focused(b), c), "b", "a"},
		{"next after the focus", model(focused(a), b, c), "b", "c"},
		{"wraps past the focus", model(a, b, focused(c)), "c", "a"},
		{"first focused, no overlay", model(focused(x), y, z), "", "y"},
		{"after last, focused, no overlay", model(x, focused(y), z), "x", "z"},
		{"subagent row not a pane", model(sub, a), "a", "a"},
	}
	for _, tc := range cases {
		got, ok := GreenTarget(tc.m, tc.last)
		if (tc.want == "") == ok || ok && got.Window != tc.want {
			t.Errorf("%s: got %q %v, want %q", tc.name, got.Window, ok, tc.want)
		}
	}
}
