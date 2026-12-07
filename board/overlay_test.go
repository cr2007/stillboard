package board

import (
	"fmt"
	"image"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
)

func inkCount(c *screen.Canvas) int {
	n := 0
	for _, p := range c.Pix {
		n += int(p)
	}
	return n
}

func TestShade(t *testing.T) {
	c := screen.NewSize(8, 8, false)
	Shade(c, 0.40)
	if n := inkCount(c); n != 24 {
		t.Errorf("white 8x8: %d ink pixels, want 24", n)
	}
	c.Fill(c.Bounds(), screen.Black, 0)
	Shade(c, 0.40)
	if n := inkCount(c); n != 64 {
		t.Errorf("black 8x8: %d ink pixels, want 64", n)
	}
}

func TestOverlayGolden(t *testing.T) {
	for _, s := range []image.Point{{800, 480}, {400, 300}, {296, 128}} {
		c := screen.NewSize(s.X, s.Y, false)
		Frame(c, fixture(t), now)
		golden(t, c, fmt.Sprintf("overlay-%dx%d.png", s.X, s.Y))
	}
	for _, tc := range []struct{ name, msg, blockedBy string }{
		{"path", "approve Edit: /work/app/src/routes/settings/members/page.tsx", "approval"},
		{"empty", "", "question"},
	} {
		m := fixture(t)
		a := *m.Overlay
		a.Message, a.BlockedBy = tc.msg, tc.blockedBy
		m.Overlay = &a
		c := screen.NewSize(800, 480, false)
		Frame(c, m, now)
		golden(t, c, "overlay-"+tc.name+"-800x480.png")
	}
}

func TestOverlayHeadStaysInBox(t *testing.T) {
	m := fixture(t)
	// 100x300: box (20,20)-(80,280), head line y 37 to 58; 100x100: one-line box (20,24)-(80,76), line y 41 to 62
	for _, tc := range []struct{ h, top int }{{300, 37}, {100, 41}} {
		c := screen.NewSize(100, tc.h, false)
		Overlay(c, *m.Overlay, m.Label(*m.Overlay), m.MoreNeedYou, now)
		for y := tc.top; y < tc.top+21; y++ {
			for _, x := range []int{18, 19, 80, 81} {
				if c.ColorIndexAt(x, y) == 1 {
					t.Errorf("100x%d: ink outside the box at (%d, %d)", tc.h, x, y)
				}
			}
		}
	}
}

// shows reports whether c shows s, and nothing else, in the line of st from (x, top) to x1.
func shows(c *screen.Canvas, x, top, x1 int, st screen.Style, s string) bool {
	want := screen.NewSize(c.Bounds().Dx(), c.Bounds().Dy(), false)
	drawText(want, x, top, st, s)
	for y := top; y < top+st.LineHeight; y++ {
		for i := x; i < x1; i++ {
			if c.ColorIndexAt(i, y) != want.ColorIndexAt(i, y) {
				return false
			}
		}
	}
	return true
}

func TestOverlayNameFirst(t *testing.T) {
	c := screen.NewSize(400, 300, false)
	Frame(c, fixture(t), now)
	// box (20,20)-(380,280): the head text starts at x 72, top 37, and stops at x 360
	if !shows(c, 72, 37, 360, bold21, "release prep  4m") {
		t.Error("the head does not show the full label and the age")
	}
}

func TestOverlayOneLine(t *testing.T) {
	c := screen.NewSize(296, 128, false)
	Frame(c, fixture(t), now)
	// one-line box (20,38)-(276,90): a 3 px border, paper inside, the text from x 72, top 55
	if c.ColorIndexAt(148, 38) != 1 || c.ColorIndexAt(148, 41) != 0 || c.ColorIndexAt(148, 86) != 0 {
		t.Error("no one-line box in the middle row")
	}
	if !shows(c, 72, 55, 272, bold21, "release prep 4m") {
		t.Error("the one-line box does not show the label and the age")
	}
}
