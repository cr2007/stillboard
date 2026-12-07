package icons

import (
	"math"

	"github.com/cr2007/go-opendisplay/screen"
)

// Emoji paints an n x n smiling face, with its top-left at (x, y). It stands for any emoji.
func Emoji(c *screen.Canvas, x, y, n int) {
	r := float64(n) / 2
	cx, cy := r-0.5, r-0.5
	ring := 2.0
	if n < 13 {
		ring = 1
	}
	for py := 0; py < n; py++ {
		for px := 0; px < n; px++ {
			if d := math.Hypot(float64(px)-cx, float64(py)-cy); d <= r-0.3 && d >= r-0.3-ring {
				set(c, x+px, y+py, true)
			}
		}
	}
	w := 1
	if n >= 16 {
		w = 2
	}
	line(c, x, y, n, 0.36, 0.32, 0.36, 0.32, w, true)
	line(c, x, y, n, 0.64, 0.32, 0.64, 0.32, w, true)
	// smile: the lower part of a small circle, with a gap above the ring
	for i := 0; i <= 2*n; i++ {
		a := math.Pi * (0.15 + 0.7*float64(i)/float64(2*n))
		fx, fy := 0.5+0.24*math.Cos(a), 0.42+0.24*math.Sin(a)
		line(c, x, y, n, fx, fy, fx, fy, w, true)
	}
}
