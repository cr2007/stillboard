package icons

import (
	"math"

	"github.com/cr2007/go-opendisplay/screen"
)

// Glyph is a repository count icon. The shapes follow the GitHub Octicons git-pull-request, issue-opened and star
// (MIT licence, see fonts/LICENSES); the pixels are drawn here for the sizes of the board.
type Glyph int

// The count glyphs.
const (
	PullRequest Glyph = iota
	Issue
	Star
)

// disc paints a ring of w px (a filled disc when w is 0) with its centre at (cx, cy) px from (ox, oy).
func disc(c *screen.Canvas, ox, oy int, cx, cy, r, w float64) {
	for py := int(cy - r - 1); py <= int(cy+r+1); py++ {
		for px := int(cx - r - 1); px <= int(cx+r+1); px++ {
			d := math.Hypot(float64(px)+0.5-cx, float64(py)+0.5-cy)
			if d <= r && (w == 0 || d >= r-w) {
				set(c, ox+px, oy+py, true)
			}
		}
	}
}

// inPoly reports whether (x, y) is inside the polygon p (even-odd rule).
func inPoly(p [][2]float64, x, y float64) (in bool) {
	for i, j := 0, len(p)-1; i < len(p); j, i = i, i+1 {
		if (p[i][1] > y) != (p[j][1] > y) && x < (p[j][0]-p[i][0])*(y-p[i][1])/(p[j][1]-p[i][1])+p[i][0] {
			in = !in
		}
	}
	return in
}

// DrawGlyph paints an n x n icon g with its top-left at (x, y), in ink.
func DrawGlyph(c *screen.Canvas, x, y, n int, g Glyph) {
	switch g {
	case PullRequest:
		pullRequest(c, x, y, n)
	case Issue:
		issue(c, x, y, n)
	case Star:
		star(c, x, y, n)
	}
}

// pullRequest paints two rings on a stem at the left, and a ring at the right with a stem and an up arrow.
func pullRequest(c *screen.Canvas, x, y, n int) {
	f := float64(n)
	r, rw, w := math.Max(f*0.19, 2.6), 1.0, 1
	if n >= 20 {
		rw, w = 1.6, 2
	}
	for _, p := range [][2]float64{{0.25, 0.2}, {0.25, 0.8}, {0.75, 0.8}} {
		disc(c, x, y, p[0]*f, p[1]*f, r, rw)
	}
	ry := r / f
	line(c, x, y, n, 0.25, 0.2+ry, 0.25, 0.8-ry, w)
	line(c, x, y, n, 0.75, 0.8-ry, 0.75, 0.12, w)
	line(c, x, y, n, 0.75, 0.12, 0.58, 0.29, w) // an up head: it reads better than the Octicon bend at 14 px
	line(c, x, y, n, 0.75, 0.12, 0.92, 0.29, w)
}

// issue paints a ring with a small dot, as the Octicon.
func issue(c *screen.Canvas, x, y, n int) {
	// f/2-0.25 gives a top and bottom run of 4 px at 14 to 18 px: the full f/2 gave flat sides of 6 px. The dot is
	// about a tenth of the box, a 4 x 4 disc with no corners at 16 and 18 px.
	f := float64(n)
	w := 2.0
	if n < 14 {
		w = 1
	}
	disc(c, x, y, f/2, f/2, f/2-0.25, w)
	disc(c, x, y, f/2, f/2, f*0.08+0.45, 0)
}

// star paints a filled five point star.
func star(c *screen.Canvas, x, y, n int) {
	f := float64(n)
	var p [][2]float64
	for i := range 10 {
		a := -math.Pi/2 + float64(i)*math.Pi/5
		r := 0.5
		if i%2 == 1 {
			r = 0.22
		}
		p = append(p, [2]float64{0.5 + r*math.Cos(a), 0.5 + r*1.02*math.Sin(a)})
	}
	for py := 0; py < n; py++ {
		for px := 0; px < n; px++ {
			if inPoly(p, (float64(px)+0.5)/f, (float64(py)+0.5)/f) {
				set(c, x+px, y+py, true)
			}
		}
	}
}
