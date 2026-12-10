package views

import (
	"context"
	"image"
	"strings"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/board"
)

// Agents is the agent board as a view, for a mashup quadrant: the compact rows in the box. With Down set it paints
// "tuios is not running" in their place. At, when set, is the paint time of the rows and of "updated": the loop keeps
// the time of the last agent tick or change, so a fetch of another quadrant paints the same rows.
type Agents struct {
	M    agents.Model
	Down bool
	At   time.Time
}

// Name gives "agents".
func (Agents) Name() string { return "agents" }

// Fetch does nothing: the loop gives the rows in M.
func (Agents) Fetch(context.Context, time.Time) error { return nil }

// Next gives the zero time: the board has no fetch.
func (Agents) Next(time.Time) time.Time { return time.Time{} }

// Bar gives the title and the "updated" time of the rows.
func (a Agents) Bar(now time.Time) (string, string) {
	return "Agents", "updated " + a.at(now).Format("15:04")
}

// Paint draws the compact agent rows in box, or the tuios notice when Down is set.
func (a Agents) Paint(c *screen.Canvas, box image.Rectangle, now time.Time) {
	if a.Down {
		board.NoticeIn(c, box, "tuios is not running")
		return
	}
	board.PaintRows(c, box, a.M, a.at(now))
}

// at gives At, or now when At is zero.
func (a Agents) at(now time.Time) time.Time {
	if a.At.IsZero() {
		return now
	}
	return a.At
}

// Mashup paints 4 views in a 2x2 grid, row by row. Each quadrant has a dotted frame and the compact title bar of its
// view; the view paints in the box above the bar. A part is nil when this program does not have that view.
type Mashup struct {
	Names [4]string
	Parts [4]View
}

// Name gives "mashup".
func (*Mashup) Name() string { return "mashup" }

// Fetch does nothing: each part has its own runner.
func (*Mashup) Fetch(context.Context, time.Time) error { return nil }

// Next gives the zero time: the mashup has no fetch.
func (*Mashup) Next(time.Time) time.Time { return time.Time{} }

// Bar gives no text, so [Frame] gives the whole canvas. Each quadrant has its own bar.
func (*Mashup) Bar(time.Time) (string, string) { return "", "" }

// Paint draws the 4 quadrants in box. A nil part shows "not built".
func (m *Mashup) Paint(c *screen.Canvas, box image.Rectangle, now time.Time) {
	for i, cell := range quadrants(box, m.Names) {
		c.DottedFrame(cell)
		r := cell.Inset(quadPad)
		v := m.Parts[i]
		if v == nil {
			board.Cell(c, r, strings.ToUpper(m.Names[i][:1])+m.Names[i][1:], "not built")
			continue
		}
		title, instance := v.Bar(now)
		v.Paint(c, board.Cell(c, r, title, instance), now)
	}
}

const (
	quadGap = 8  // between the quadrants, and around them
	quadPad = 10 // from the dotted frame to the title bar (board.Cell adds 3 px)
)

// weight is the share of a row that a view gets on a wide canvas. The stock lines and the month tiles want width.
// At 9/20 of an 800 px row, the agent rows keep their state column (a box of 320 px or more).
var weight = map[string]int{"agents": 9, "repos": 9, "contributions": 11, "stocks": 11}

// quadrants gives the 4 cells of box, row by row. On a wide canvas each row splits by the weights of its two views;
// on a tall one it splits in half.
func quadrants(box image.Rectangle, names [4]string) [4]image.Rectangle {
	in := box.Inset(quadGap)
	h := (in.Dy() - quadGap) / 2
	var out [4]image.Rectangle
	for row := range 2 {
		a, b := weight[names[2*row]], weight[names[2*row+1]]
		if a == 0 || b == 0 || box.Dx() <= box.Dy() {
			a, b = 1, 1
		}
		w := (in.Dx() - quadGap) * a / (a + b)
		y := in.Min.Y + row*(h+quadGap)
		out[2*row] = image.Rect(in.Min.X, y, in.Min.X+w, y+h)
		out[2*row+1] = image.Rect(in.Min.X+w+quadGap, y, in.Max.X, y+h)
	}
	return out
}
