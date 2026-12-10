package board

import (
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
)

// The compact top line starts 2 px into its box, so it gets 2 px less room. TestPaintPropMargin found this input:
// "1 needs you" ran into the right margin of a 100 x 107 board.
func TestCompactLineInBox(t *testing.T) {
	l := []agents.Agent{{Window: "a", State: "needs_input"}, {Window: "b", State: "done"}, {Window: "c", State: "done"}}
	c := screen.NewSize(100, 107, false)
	Paint(c, agents.Build(l, now), now)
	for y := range 107 {
		for x := 97; x < 100; x++ {
			if c.ColorIndexAt(x, y) == 1 {
				t.Fatalf("ink at (%d, %d), in the 3 px margin", x, y)
			}
		}
	}
}
