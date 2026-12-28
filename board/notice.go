package board

import (
	"image"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
)

// DownNotice is the frame text while tuios does not answer: the loop, the app preview and the mashup show it.
const DownNotice = "tuios is not running"

// Notice paints a one-line frame: the board title bar ("Agents", "updated HH:MM") and line in the middle.
func Notice(c *screen.Canvas, line string, now time.Time) {
	bar, lay := fullFrame(c)
	_, rest := barText(agents.Model{}, now, fullBar.room(bar, "Agents", agents.Idle))
	drawBar(c, bar, fullBar, "Agents", agents.Idle, "", rest)
	NoticeIn(c, lay, line)
}

// NoticeIn paints line in the middle of box, as large as it fits whole: Inter 38, Inter 26, then TRMNL21.
func NoticeIn(c *screen.Canvas, box image.Rectangle, line string) {
	ts := topStyle(line, box.Dx())
	if ts.Width(line) > box.Dx() { // the text must stay whole on a narrow board: drop to the title style
		ts = screen.TitleBase
	}
	line = Fit(ts, line, box.Dx())
	x := box.Min.X + (box.Dx()-ts.Width(line))/2
	c.Text(x, box.Min.Y+(box.Dy()-ts.LineHeight)/2, ts, line)
}
