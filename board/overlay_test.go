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

func TestSplitMessage(t *testing.T) {
	for _, tc := range []struct{ in, q, cmd string }{
		{"Allow Bash?\ngit push", "Allow Bash?", "git push"},
		{"Just one line", "Just one line", ""},
		{"", "", ""},
		{"\n\nQ\nC1\nC2", "Q", "C1 C2"},
	} {
		if q, cmd := splitMessage(tc.in); q != tc.q || cmd != tc.cmd {
			t.Errorf("%q: (%q, %q), want (%q, %q)", tc.in, q, cmd, tc.q, tc.cmd)
		}
	}
}

func TestOverlayGolden(t *testing.T) {
	for _, s := range []image.Point{{800, 480}, {400, 300}} {
		c := screen.NewSize(s.X, s.Y, false)
		Frame(c, fixture(t), now)
		golden(t, c, fmt.Sprintf("overlay-%dx%d.png", s.X, s.Y))
	}
}

func TestOverlaySmall(t *testing.T) {
	Frame(screen.NewSize(296, 128, false), fixture(t), now)
}

func TestOverlayHeadStaysInBox(t *testing.T) {
	c := screen.NewSize(100, 100, false)
	m := fixture(t)
	Overlay(c, *m.Overlay, m.MoreNeedYou, now)
	// box is 60x60 at (20,20); head line is y 37 to 58
	for y := 37; y < 58; y++ {
		for _, x := range []int{18, 19, 80, 81} {
			if c.ColorIndexAt(x, y) == 1 {
				t.Errorf("ink outside the box at (%d, %d)", x, y)
			}
		}
	}
}
