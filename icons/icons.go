// Package icons paints the pixel icons for the agent states.
package icons

import (
	"math"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
)

// set paints one pixel: ink is 1, paper is 0.
func set(c *screen.Canvas, x, y int, ink bool) {
	v := uint8(0)
	if ink {
		v = 1
	}
	c.SetColorIndex(x, y, v)
}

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

// line paints a w px thick line from (x0, y0) to (x1, y1), in fractions of the icon size n.
func line(c *screen.Canvas, ox, oy, n int, x0, y0, x1, y1 float64, w int) {
	steps := n * 2
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := ox + int(math.Round((x0+(x1-x0)*t)*float64(n)-float64(w)/2))
		y := oy + int(math.Round((y0+(y1-y0)*t)*float64(n)-float64(w)/2))
		for dx := 0; dx < w; dx++ {
			for dy := 0; dy < w; dy++ {
				set(c, x+dx, y+dy, true)
			}
		}
	}
}

// Draw paints an n x n icon for the state k, with its top-left at (x, y).
func Draw(c *screen.Canvas, x, y, n int, k agents.Word) {
	// Step 1: the ring. NeedsYou fills it and Idle dashes it.
	r := float64(n) / 2
	cx, cy := r-0.5, r-0.5
	switch k {
	case agents.NeedsYou:
		disc(c, x, y, r, r, r-0.3, 0)
	case agents.Idle: // dashed ring: 12 segments, every second one left out
		for py := 0; py < n; py++ {
			for px := 0; px < n; px++ {
				d := math.Hypot(float64(px)-cx, float64(py)-cy)
				seg := int((math.Atan2(float64(py)-cy, float64(px)-cx) + math.Pi) / (2 * math.Pi) * 12)
				if d <= r-0.3 && d >= r-2.3 && seg%2 == 0 {
					set(c, x+px, y+py, true)
				}
			}
		}
	default:
		disc(c, x, y, r, r, r-0.3, 2)
	}
	// Step 2: the mark inside the ring.
	w := 2
	switch k {
	case agents.NeedsYou: // "!" cut out of the filled circle
		bang(c, x, y, n)
	case agents.Done: // check mark; the short arm starts high so that the ink centre is on the ring centre
		line(c, x, y, n, 0.29, 0.455, 0.44, 0.65, w)
		line(c, x, y, n, 0.44, 0.65, 0.72, 0.33, w)
	case agents.Working, agents.Unknown: // three dots, or one dot when the state is unknown
		// An even n puts the centre between pixels, where a square dot of odd width cannot sit: discs on the centre at a
		// whole-pixel pitch get one shape each and stay centred (round 4 px dots at 24, 2 px dots at 20 and 14).
		pitch, rd, dots := n/4, float64(n)/13, 1
		if k == agents.Unknown {
			dots = 0
		}
		for i := -dots; i <= dots; i++ {
			disc(c, x, y, r+float64(i*pitch), r, rd, 0)
		}
	}
}

// bang cuts the "!" out of an n px icon in whole pixels: a bar, a gap and a square dot as wide as the bar.
// The bar is heavier than the dot, so the box centre and the ink centre cannot both be on the circle centre.
// bang tries two bar lengths and each top row, and keeps the one where the worse of the two is closest.
func bang(c *screen.Canvas, x, y, n int) {
	w := 2
	if n >= 24 {
		w = 4 // an even bar sits on the centre of an even n
	}
	gap := max(1, int(math.Round(float64(n)/12)))
	mid, long := float64(n-1)/2, int(math.Round(0.4*float64(n)))
	bar, top, best := long, 0, math.Inf(1)
	for l := long - 1; l <= long; l++ {
		h := l + gap + w
		for t := 0; t+h <= n; t++ {
			box := float64(t) + float64(h-1)/2 - mid
			ink := (float64(l)*(float64(t)+float64(l-1)/2)+float64(w)*(float64(t+h-w)+float64(w-1)/2))/float64(l+w) - mid
			if e := max(math.Abs(box), math.Abs(ink)); e < best {
				bar, top, best = l, t, e
			}
		}
	}
	x0, dot := x+(n-w)/2, y+top+bar+gap
	for dx := 0; dx < w; dx++ {
		for dy := 0; dy < bar; dy++ {
			set(c, x0+dx, y+top+dy, false)
		}
		for dy := 0; dy < w; dy++ {
			set(c, x0+dx, dot+dy, false)
		}
	}
}
