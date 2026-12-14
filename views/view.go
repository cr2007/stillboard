// Package views runs the data views (contributions, repositories, stocks) and the 2x2 mashup next to the agent
// board. Each data view is its own package. It registers itself with Register from an init function.
package views

import (
	"context"
	"fmt"
	"image"
	"slices"
	"strconv"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/board"
	"github.com/cr2007/stillboard/config"
)

// View is a data view. All methods are safe from any goroutine: a mutex in the view guards its data.
type View interface {
	Fetch(ctx context.Context, now time.Time) error             // gets new data; keeps the last good data on error
	Paint(c *screen.Canvas, box image.Rectangle, now time.Time) // compact layout when box is small
	Bar(now time.Time) (title, instance string)                 // title bar text, with the error state
	Next(now time.Time) time.Time                               // next fetch or time tick
}

// Maker makes a view from its config entry. dir is the folder of config.json; the stock key is the file KeyFile in it.
type Maker func(cfg config.View, dir string) View

// KeyFile is the file of the stock API key in the config folder, mode 0600. The app writes it; only the stocks view
// reads it. It never goes in config.json or in a log.
const KeyFile = "stocks.key"

var makers = map[string]Maker{}

// Register makes the data view name known to the loop and the app. A view package calls it from its init function.
// It panics when name is not a data view name of the config, or when name has a maker already.
func Register(name string, make Maker) {
	if !slices.Contains(config.ViewNames, name) || name == "agents" || name == "mashup" {
		panic(fmt.Sprintf("views: %q is not a data view", name))
	}
	if makers[name] != nil {
		panic(fmt.Sprintf("views: %q is registered twice", name))
	}
	makers[name] = make
}

// Built gives the names of the views that this program can show, in the default config order.
func Built() []string {
	var out []string
	for _, n := range config.ViewNames {
		if n == "agents" || n == "mashup" || makers[n] != nil {
			out = append(out, n)
		}
	}
	return out
}

// Comma gives n with a comma between each group of three digits: 1234567 gives "1,234,567". n is 0 or more.
func Comma(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// Stamp gives at for a title bar instance: "15:04" on the day of now, else "2 Jan". It changes only at a day step, so
// a paint at a later time on the same day gives the same frame.
func Stamp(at, now time.Time) string {
	at = at.In(now.Location())
	if y, m, d := at.Date(); y == now.Year() && m == now.Month() && d == now.Day() {
		return at.Format("15:04")
	}
	return at.Format("2 Jan")
}

// Frame clears c and paints v: the title bar from v.Bar, then v.Paint in the layout box. A view with no title and no
// instance (the mashup) gets the whole canvas.
func Frame(c *screen.Canvas, v View, now time.Time) {
	title, instance := v.Bar(now)
	if title == "" && instance == "" {
		c.Fill(c.Bounds(), screen.White, 0)
		v.Paint(c, c.Bounds(), now)
		return
	}
	box := board.Layout(c, title, instance)
	if c.Bounds().Dx() >= 320 && c.Bounds().Dy() >= 200 { // a full layout, not the compact one
		box = box.Inset(Margin)
	}
	v.Paint(c, box, now)
}

// Compact reports whether a data view paints its compact layout in box: under 180 px high or 300 px wide, as on a
// strip panel or in a mashup quadrant.
func Compact(box image.Rectangle) bool { return box.Dy() < 180 || box.Dx() < 300 }

// Margin is the extra space, in px, between the full layout box and the title bar edge. The data views share it, so
// they keep off the panel edge by the same amount (screen.Gap + Margin).
const Margin = 6
