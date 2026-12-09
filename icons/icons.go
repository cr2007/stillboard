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

// line paints a w px thick line from (x0, y0) to (x1, y1), in fractions of the icon size n.
func line(c *screen.Canvas, ox, oy, n int, x0, y0, x1, y1 float64, w int, ink bool) {
	steps := n * 2
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := ox + int(math.Round((x0+(x1-x0)*t)*float64(n)-float64(w)/2))
		y := oy + int(math.Round((y0+(y1-y0)*t)*float64(n)-float64(w)/2))
		for dx := 0; dx < w; dx++ {
			for dy := 0; dy < w; dy++ {
				set(c, x+dx, y+dy, ink)
			}
		}
	}
}

// Draw paints an n x n icon for the state k, with its top-left at (x, y).
func Draw(c *screen.Canvas, x, y, n int, k agents.Word) {
	r := float64(n) / 2
	cx, cy := r-0.5, r-0.5
	for py := 0; py < n; py++ {
		for px := 0; px < n; px++ {
			d := math.Hypot(float64(px)-cx, float64(py)-cy)
			switch {
			case k == agents.NeedsYou && d <= r-0.3:
				set(c, x+px, y+py, true)
			case d <= r-0.3 && d >= r-2.3:
				if k == agents.Idle { // dashed ring: 12 segments, every second one left out
					seg := int((math.Atan2(float64(py)-cy, float64(px)-cx) + math.Pi) / (2 * math.Pi) * 12)
					if seg%2 == 1 {
						continue
					}
				}
				set(c, x+px, y+py, true)
			}
		}
	}
	w := 2
	switch k {
	case agents.NeedsYou: // "!" cut out of the filled circle
		bw := w
		if n >= 24 {
			bw = w + 2 // an even bar sits on the centre of an even n
		}
		line(c, x, y, n, 0.5, 0.23, 0.5, 0.52, bw, false) // 0.23: equal top and bottom margins
		line(c, x, y, n, 0.5, 0.74, 0.5, 0.75, bw, false)
	case agents.Done: // check mark, set 0.025 up so that its ink centre is on the ring centre
		line(c, x, y, n, 0.29, 0.495, 0.44, 0.645, w, true)
		line(c, x, y, n, 0.44, 0.645, 0.72, 0.325, w, true)
	case agents.Working: // three dots
		// An even n puts the centre between pixels, where a square dot of odd width cannot sit: discs on the centre at a
		// whole-pixel pitch get one shape each and stay centred (round 4 px dots at 24, 2 px dots at 20 and 14).
		pitch, rd := n/4, float64(n)/13
		for py := 0; py < n; py++ {
			for px := 0; px < n; px++ {
				for k := -1; k <= 1; k++ {
					if math.Hypot(float64(px)-cx-float64(k*pitch), float64(py)-cy) <= rd {
						set(c, x+px, y+py, true)
					}
				}
			}
		}
	}
}
