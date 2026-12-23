package stocks

import (
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/views"
)

// bold21 is the notice and fallback price style; text16 is the price style of the compact cells.
var (
	bold21 = screen.Style{Font: screen.TRMNL21Bold, Size: 21, LineHeight: 21}
	text16 = screen.Style{Font: screen.TRMNL16, Size: 16, LineHeight: 16}
)

// ink sets the pixel at (x, y) to black.
func ink(c *screen.Canvas, x, y int) { c.SetColorIndex(x, y, 1) }

// price rounds once, so 1.999 gives "2.00", not "1.00".
func price(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	whole, frac, ok := strings.Cut(s, ".")
	n, err := strconv.Atoi(whole)
	if !ok || err != nil {
		return s
	}
	return views.Comma(n) + "." + frac
}

// change gives the move of the last close against the one before, and its percent.
func (t tick) change() (chg, pct float64) {
	n := len(t.closes)
	if n < 2 {
		return 0, 0
	}
	chg = t.closes[n-1] - t.closes[n-2]
	return chg, chg / t.closes[n-2] * 100
}

// hasData reports whether t has a close.
func (t tick) hasData() bool { return len(t.closes) > 0 }

// currency gives the sign before a price: "$" for a ticker with no exchange suffix (US), else the currency of the
// exchange when it is sure, else "". The board font has the rupee and the euro sign.
func currency(sym string) string {
	i := strings.LastIndexByte(sym, '.')
	if i < 0 {
		return "$"
	}
	switch sym[i+1:] {
	case "BSE", "NSE":
		return "₹"
	case "LON":
		return "GBX " // London quotes are in pence
	case "DEX", "FRK", "PAR", "AMS":
		return "€"
	}
	return ""
}

// last gives the last close with its currency sign.
func (t tick) last() string { return currency(t.sym) + price(t.closes[len(t.closes)-1]) }

// short gives the last close in the longest form that fits w px: whole, then with no decimals, then with no sign
// too. A cut price reads as another price.
func (t tick) short(st screen.Style, w int) string {
	whole := views.Comma(int(math.Round(t.closes[len(t.closes)-1])))
	for _, s := range []string{t.last(), currency(t.sym) + whole} {
		if st.Width(s) <= w {
			return s
		}
	}
	return fit(st, whole, w)
}

// pctText gives the change of t in percent with its sign: "+1.25%", or the date of its last close when it is older
// than the newest close of another symbol (the bar names only that one).
func pctText(t tick) string {
	if t.old != "" {
		return t.old
	}
	_, p := t.change()
	return fmt.Sprintf("%+.2f%%", p)
}

// markOld sets old on each tick whose last close is older than the newest one of ts.
func markOld(ts []tick) {
	newest := ""
	for _, t := range ts {
		if n := len(t.dates); n > 0 && t.dates[n-1] > newest {
			newest = t.dates[n-1]
		}
	}
	for i, t := range ts {
		if n := len(t.dates); n > 0 && t.dates[n-1] < newest {
			if d, err := time.Parse("2006-01-02", t.dates[n-1]); err == nil {
				ts[i].old = d.Format("2 Jan")
			}
		}
	}
}

// fit cuts s until it is not wider than w.
func fit(st screen.Style, s string, w int) string {
	for len(s) > 1 && st.Width(s) > w {
		s = s[:len(s)-1]
	}
	return s
}

// symbol cuts the ticker symbol s to w px. The exchange part (".BSE") goes first: the person knows the markets.
func symbol(st screen.Style, s string, w int) string {
	if i := strings.IndexByte(s, '.'); i > 0 && st.Width(s) > w {
		s = s[:i]
	}
	return fit(st, s, w)
}

// tri paints an n px triangle at (x, y): up for a rise, down for a fall.
func tri(c *screen.Canvas, x, y, n int, up bool) {
	h := (n + 1) / 2
	for i := range h {
		row := y + i
		if !up {
			row = y + h - 1 - i
		}
		for dx := h - 1 - i; dx <= h-1+i && dx < n; dx++ {
			ink(c, x+dx, row+(n-h)/2)
		}
	}
}

// lineY gives the y of the line at x: the closes scale to the full height of r.
func lineY(r image.Rectangle, v []float64, x int) int {
	lo, hi := v[0], v[0]
	for _, p := range v {
		lo, hi = math.Min(lo, p), math.Max(hi, p)
	}
	if hi == lo {
		hi = lo + 1
	}
	t := float64(x-r.Min.X) / float64(max(r.Dx()-1, 1)) * float64(len(v)-1)
	i := max(min(int(t), len(v)-2), 0)
	f := v[i] + (v[i+1]-v[i])*(t-float64(i))
	return r.Max.Y - 2 - int(math.Round((f-lo)/(hi-lo)*float64(r.Dy()-4)))
}

// spark paints the closes as a 2 px line in r with a dot on the last close. fill puts light grey under it.
func spark(c *screen.Canvas, r image.Rectangle, v []float64, fill bool) {
	if len(v) < 2 {
		return
	}
	prev := lineY(r, v, r.Min.X)
	for x := r.Min.X; x < r.Max.X; x++ {
		y := lineY(r, v, x)
		if fill {
			for yy := y + 2; yy < r.Max.Y; yy++ {
				if screen.Gray70.Ink(x-r.Min.X, yy-r.Min.Y) {
					ink(c, x, yy)
				}
			}
		}
		for yy := min(prev, y); yy <= max(prev, y)+1; yy++ {
			ink(c, x, yy)
		}
		prev = y
	}
	ly := lineY(r, v, r.Max.X-1)
	c.Fill(image.Rect(r.Max.X-3, ly-2, r.Max.X+2, ly+3), screen.Black, 2)
}

// Paint draws the tiles in box, or a compact layout when [views.Compact] says so.
func (v *View) Paint(c *screen.Canvas, box image.Rectangle, now time.Time) {
	v.mu.Lock()
	ts, noKey := append([]tick(nil), v.ticks...), v.st == stNoKey
	v.mu.Unlock()
	markOld(ts)
	if noKey {
		paintNotice(c, box, "Set the stock key in the app")
		return
	}
	if len(ts) == 0 {
		return
	}
	switch {
	case !views.Compact(box):
		paintTiles(c, box, ts)
	case box.Dx() >= 340 || box.Dy() > box.Dx() && box.Dx() >= 180: // a wide or a tall mashup quadrant
		paintCells(c, box, ts)
	default:
		paintStrip(c, box, ts)
	}
}

// paintNotice paints s in the center of box, in a smaller style when it is too wide.
func paintNotice(c *screen.Canvas, box image.Rectangle, s string) {
	st := bold21
	if st.Width(s) > box.Dx() {
		st = screen.TitleBarText
	}
	c.Text(box.Min.X+(box.Dx()-st.Width(s))/2, box.Min.Y+(box.Dy()-st.LineHeight)/2, st, s)
}

// head paints the symbol at the left and the change at the right, with a triangle.
func head(c *screen.Canvas, in image.Rectangle, st screen.Style, t tick) {
	if !t.hasData() {
		c.Text(in.Min.X, in.Min.Y, st, symbol(st, t.sym, in.Dx()))
		return
	}
	chg, _ := t.change()
	p := pctText(t)
	tn := st.Size * 3 / 4
	px := in.Max.X - st.Width(p)
	c.Text(px, in.Min.Y, st, p)
	tri(c, px-tn-4, in.Min.Y+(st.LineHeight-tn)/2, tn, chg >= 0)
	c.Text(in.Min.X, in.Min.Y, st, symbol(st, t.sym, px-tn-10-in.Min.X))
}

// paintTiles is layout B at full size: 3 x 2 wide, 2 x 3 tall.
func paintTiles(c *screen.Canvas, box image.Rectangle, ts []tick) {
	cols, rows := 3, 2
	if box.Dx() < box.Dy() {
		cols, rows = 2, 3
	}
	gap := screen.GapMedium
	colR := screen.Columns(box, cols, gap)
	th := (box.Dy() - (rows-1)*gap) / rows
	n := min(len(ts), cols*rows)
	vs := bold21
	for _, st := range []screen.Style{screen.ValueLarge, screen.ValueBase, screen.ValueSmall, bold21} {
		vs = st
		fits := true
		for _, t := range ts[:n] {
			fits = fits && (!t.hasData() || st.Width(t.last()) <= colR[0].Dx()-24)
		}
		if fits {
			break
		}
	}
	for i, t := range ts[:n] {
		col := colR[i%cols]
		y := box.Min.Y + i/cols*(th+gap)
		tile(c, image.Rect(col.Min.X, y, col.Max.X, y+th), 12, 10, screen.LabelBase, vs, t)
	}
}

// tile paints one ticker in r: the symbol and the change on top, the price under them, the line with grey under it
// below. pad is the inner padding, radius the corner of the frame.
func tile(c *screen.Canvas, r image.Rectangle, pad, radius int, lab, vs screen.Style, t tick) {
	c.StrokeRounded(r, radius)
	in := r.Inset(pad)
	head(c, in, lab, t)
	py := in.Min.Y + lab.LineHeight + 4
	if !t.hasData() {
		c.Text(in.Min.X, py, vs, "no data")
		return
	}
	c.Text(in.Min.X, py, vs, t.short(vs, in.Dx()))
	if sy := py + vs.LineHeight + 6; sy+12 <= in.Max.Y {
		spark(c, image.Rect(in.Min.X, sy, in.Max.X-3, in.Max.Y), t.closes, true)
	}
}

// paintCells is the compact layout of a mashup quadrant: a cell per ticker in one column, or in two when the box is
// wide and one column gives cells under 50 px high. A wide cell has the text at the left and a filled line at the
// right; a tall cell is a small tile, with the line under the text.
func paintCells(c *screen.Canvas, box image.Rectangle, ts []tick) {
	// Step 1: find the columns, the cell count and the cell height.
	const gap, minH, leftW = 4, 50, 84
	n := len(ts)
	cols := 1
	if (box.Dy()-(n-1)*gap)/n < minH && box.Dx() >= 340 {
		cols = 2
	}
	n = min(n, cols*max(1, (box.Dy()+gap)/(minH+gap)))
	rows := (n + cols - 1) / cols
	colR := screen.Columns(box, cols, gap)
	ch := (box.Dy() - (rows-1)*gap) / rows
	// Step 2: paint each cell: a small tile when it is tall, else the text at the left and the line at the right.
	for i, t := range ts[:n] {
		col := colR[i%cols]
		y := box.Min.Y + i/cols*(ch+gap)
		r := image.Rect(col.Min.X, y, col.Max.X, y+ch)
		if ch > r.Dx()/2 {
			tile(c, r, 6, 6, screen.TitleBarText, text16, t)
			continue
		}
		c.StrokeRounded(r, 6)
		in := r.Inset(5)
		x := in.Min.X
		c.Text(x, in.Min.Y, screen.TitleBarText, symbol(screen.TitleBarText, t.sym, leftW))
		if !t.hasData() {
			c.Text(x, in.Min.Y+17, text16, "no data")
			continue
		}
		chg, _ := t.change()
		c.Text(x, in.Min.Y+16, text16, t.short(text16, leftW))
		lab := screen.LabelSmall
		tn := lab.Size * 3 / 4
		c.Text(x+tn+4, in.Min.Y+32, lab, pctText(t))
		tri(c, x, in.Min.Y+32+(lab.LineHeight-tn)/2, tn, chg >= 0)
		spark(c, image.Rect(x+leftW+4, in.Min.Y, in.Max.X-3, in.Max.Y), t.closes, true)
	}
}

// paintStrip is the compact layout for a 296 x 128 strip: 3 narrow tiles.
func paintStrip(c *screen.Canvas, box image.Rectangle, ts []tick) {
	const gap = 6
	colR := screen.Columns(box, 3, gap)
	for i, t := range ts[:min(len(ts), 3)] {
		r := image.Rect(colR[i].Min.X, box.Min.Y, colR[i].Max.X, box.Max.Y)
		c.StrokeRounded(r, 10)
		in := r.Inset(6)
		c.Text(in.Min.X, in.Min.Y, screen.TitleBarText, symbol(screen.TitleBarText, t.sym, in.Dx()))
		if !t.hasData() {
			c.Text(in.Min.X, in.Min.Y+17, text16, "no data")
			continue
		}
		chg, _ := t.change()
		c.Text(in.Min.X, in.Min.Y+17, text16, t.short(text16, in.Dx()))
		lab := screen.LabelSmall
		tn := lab.Size * 3 / 4
		tri(c, in.Min.X, in.Min.Y+34+(lab.LineHeight-tn)/2, tn, chg >= 0)
		c.Text(in.Min.X+tn+4, in.Min.Y+34, lab, pctText(t))
		if sy := in.Min.Y + 34 + lab.LineHeight + 4; sy+12 <= in.Max.Y {
			spark(c, image.Rect(in.Min.X, sy, in.Max.X-3, in.Max.Y), t.closes, true)
		}
	}
}
