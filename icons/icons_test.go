package icons

import (
	"image"
	"math"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
)

var words = []agents.Word{agents.NeedsYou, agents.Done, agents.Working, agents.Idle, agents.Unknown}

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
			if all, in := inkIn(c, c.Bounds()), inkIn(c, box); all == 0 || all != in {
				t.Errorf("word %d, n %d: ink %d, ink in %v %d", w, n, all, box, in)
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

// An unknown state must not look like a working one.
func TestUnknownDiffersFromWorking(t *testing.T) {
	for _, n := range []int{14, 20, 24} {
		if string(draw(n, agents.Unknown).Paletted.Pix) == string(draw(n, agents.Working).Paletted.Pix) {
			t.Errorf("n %d: Unknown looks like Working", n)
		}
	}
}

var glyphs = []Glyph{PullRequest, Issue, Star}

// Each count icon has ink, stays in its box and differs from the others, at every size the views use.
func TestGlyphSizes(t *testing.T) {
	for _, n := range []int{12, 14, 16, 18, 20} {
		seen := map[string]Glyph{}
		for _, g := range glyphs {
			c := screen.NewSize(64, 64, false)
			DrawGlyph(c, 8, 8, n, g)
			box := image.Rect(8, 8, 8+n, 8+n)
			if got := inkIn(c, box); got < n {
				t.Errorf("glyph %d, n %d: ink %d, want at least %d", g, n, got, n)
			}
			if inkIn(c, c.Bounds()) != inkIn(c, box) {
				t.Errorf("glyph %d, n %d: ink outside %v", g, n, box)
			}
			key := string(c.Paletted.Pix)
			if o, dup := seen[key]; dup {
				t.Errorf("n %d: glyph %d looks like glyph %d", n, g, o)
			}
			seen[key] = g
		}
	}
}

// TestMarksCentred checks the mark inside the ring of each state: its box centre and its ink centre are both
// within half a pixel of the icon centre, the closest whole pixels allow. The "!" is measured as the paper it cuts.
func TestMarksCentred(t *testing.T) {
	for _, n := range []int{24, 20, 14} {
		for _, w := range []agents.Word{agents.NeedsYou, agents.Done, agents.Working, agents.Unknown} {
			c := screen.NewSize(n, n, false)
			Draw(c, 0, 0, n, w)
			mid, in := float64(n-1)/2, float64(n)/2-2.3 // inside the ring
			var sx, sy, k float64
			l, top, r, b := n, n, -1, -1
			for y := 0; y < n; y++ {
				for x := 0; x < n; x++ {
					ink := c.ColorIndexAt(x, y) == 1
					if math.Hypot(float64(x)-mid, float64(y)-mid) >= in || ink == (w == agents.NeedsYou) {
						continue
					}
					sx, sy, k = sx+float64(x), sy+float64(y), k+1
					l, top, r, b = min(l, x), min(top, y), max(r, x), max(b, y)
				}
			}
			for _, d := range []float64{float64(l+r)/2 - mid, float64(top+b)/2 - mid, sx/k - mid, sy/k - mid} {
				if math.Abs(d) > 0.5 {
					t.Errorf("%s at %d px: box %d,%d..%d,%d, ink centre %+.2f,%+.2f off the centre", w, n, l, top, r, b, sx/k-mid, sy/k-mid)
					break
				}
			}
		}
	}
}
