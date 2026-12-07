package board

import (
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
)

// Notice paints a one-line frame: the board title bar ("Agents", "updated HH:MM") and line in the middle.
func Notice(c *screen.Canvas, line string, now time.Time) {
	label, rest := barText(agents.Model{}, now, barRoom(c))
	lay := titleBar(c, label, rest, agents.Idle)
	ts := topStyle(line, lay.Dx())
	if ts.Width(line) > lay.Dx() { // the text must stay whole on a narrow board: drop to the title style
		ts = screen.TitleBase
	}
	line = Fit(ts, line, lay.Dx())
	x := lay.Min.X + (lay.Dx()-ts.Width(line))/2
	c.Text(x, lay.Min.Y+(lay.Dy()-ts.LineHeight)/2, ts, line)
}
