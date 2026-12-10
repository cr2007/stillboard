package buttons

import (
	"testing"

	"github.com/cr2007/stillboard/agents"
)

// With no overlay, a press skips the focused pane and takes the next one in board order.
func TestGreenSkipsFocusInBoardOrder(t *testing.T) {
	x, y, z := ag("x", "errored"), ag("y", "errored"), ag("z", "errored")
	y.StateAt += 10
	z.StateAt += 20
	focused := func(a agents.Agent) agents.Agent { a.Focused = true; return a }
	for _, tc := range []struct {
		name string
		m    agents.Model
		last string
		want string
	}{
		{"first focused", model(focused(x), y, z), "", "y"},
		{"after last, focused", model(x, focused(y), z), "x", "z"},
	} {
		got, ok := GreenTarget(tc.m, tc.last)
		if !ok || got.Window != tc.want {
			t.Errorf("%s: got %q %v, want %q", tc.name, got.Window, ok, tc.want)
		}
	}
}
