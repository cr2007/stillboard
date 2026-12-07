package icons

import (
	"image"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
)

var words = []agents.Word{agents.NeedsYou, agents.Blocked, agents.Done, agents.Working, agents.Idle}

// draw paints one icon on a fresh 64 x 64 canvas, at (8, 8), and returns the canvas.
func draw(n int, w agents.Word) *screen.Canvas {
	c := screen.NewSize(64, 64, false)
	Draw(c, 8, 8, n, w)
	return c
}

// inkIn counts the ink pixels in r.
func inkIn(c *screen.Canvas, r image.Rectangle) int {
	count := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c.ColorIndexAt(x, y) == 1 {
				count++
			}
		}
	}
	return count
}

func TestDrawStaysInBox(t *testing.T) {
	for _, w := range words {
		for _, n := range []int{16, 20, 24, 32} {
			c := draw(n, w)
			box := image.Rect(8, 8, 8+n, 8+n)
			ink := 0
			for y := 0; y < 64; y++ {
				for x := 0; x < 64; x++ {
					if c.ColorIndexAt(x, y) != 1 {
						continue
					}
					ink++
					if !(image.Point{x, y}.In(box)) {
						t.Errorf("word %d, n %d: ink at (%d, %d) outside %v", w, n, x, y, box)
					}
				}
			}
			if ink == 0 {
				t.Errorf("word %d, n %d: no ink", w, n)
			}
		}
	}
}

func TestNeedsYouIsFilled(t *testing.T) {
	needs := inkIn(draw(24, agents.NeedsYou), image.Rect(8, 8, 32, 32))
	working := inkIn(draw(24, agents.Working), image.Rect(8, 8, 32, 32))
	if needs <= working {
		t.Errorf("NeedsYou ink = %d, Working ink = %d; want NeedsYou > Working", needs, working)
	}
}
