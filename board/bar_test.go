package board

import (
	"fmt"
	"image"
	"slices"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
)

// inkIn counts the ink pixels of c in r.
func inkIn(c *screen.Canvas, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c.ColorIndexAt(x, y) == 1 {
				n++
			}
		}
	}
	return n
}

// The data views get the bar of the agent board: 40 px under a full view, 22 px on a small panel.
func TestLayout(t *testing.T) {
	for _, tc := range []struct {
		w, h     int
		box, bar image.Rectangle
	}{
		{800, 480, image.Rect(10, 10, 790, 420), image.Rect(10, 430, 790, 470)},
		{480, 800, image.Rect(10, 10, 470, 740), image.Rect(10, 750, 470, 790)},
		{296, 128, image.Rect(3, 3, 293, 100), image.Rect(3, 103, 293, 125)},
		{128, 296, image.Rect(3, 3, 125, 268), image.Rect(3, 271, 125, 293)},
	} {
		c := screen.NewSize(tc.w, tc.h, false)
		c.Fill(c.Bounds(), screen.Black, 0) // Layout clears the canvas
		if box := Layout(c, "Repositories", "offline, data 14:05"); box != tc.box {
			t.Errorf("%dx%d: box %v, want %v", tc.w, tc.h, box, tc.box)
		}
		if n := inkIn(c, tc.box); n != 0 {
			t.Errorf("%dx%d: %d ink pixels in the box", tc.w, tc.h, n)
		}
		if inkIn(c, tc.bar) == 0 {
			t.Errorf("%dx%d: no bar", tc.w, tc.h)
		}
		golden(t, c, fmt.Sprintf("bar-%dx%d.png", tc.w, tc.h))
	}
}

// When the title and the instance do not fit, the title is cut first: the instance keeps the data time or the error.
// An instance that does not fit alone takes the whole bar, cut.
func TestBarCutsTitleFirst(t *testing.T) {
	same := func(a, b *screen.Canvas) bool {
		for i := range a.Pix {
			if a.Pix[i] != b.Pix[i] {
				return false
			}
		}
		return true
	}
	r := image.Rect(0, 0, 220, 60) // a mashup quadrant on a tall panel
	inst := "offline, data 14:05"
	room := 220 - 6 - compactBar.pad - compactBar.right
	got, want := screen.NewSize(220, 60, false), screen.NewSize(220, 60, false)
	Cell(got, r, "Contributions", inst)
	Cell(want, r, Fit(titleBarText, "Contributions", room-compactBar.instGap-textWidth(titleBarText, inst)), inst)
	if !same(got, want) || textWidth(titleBarText, "Contributions")+compactBar.instGap+textWidth(titleBarText, inst) <= room {
		t.Fatal("the title is not cut first")
	}
	Cell(got, r, "Contributions", "updated 14:05")
	Cell(want, r, "Contributions", "14:05")
	if !same(got, want) {
		t.Fatal("\"updated\" does not go before the title is cut")
	}
	long := "rate limit, data Mon 7 Dec 2026, close Fri 4 Dec 2026"
	Cell(got, r, "Stocks", long)
	Cell(want, r, "", Fit(titleBarText, long, room))
	if !same(got, want) {
		t.Fatal("a long instance does not take the whole bar")
	}
}

// An instance in parts ("pushed in 30 days  |  updated 14:05") keeps only its last part when it does not fit next to
// the title.
func TestBarShortInstance(t *testing.T) {
	for _, tc := range []struct {
		w     int
		short bool
	}{{800, false}, {296, true}} {
		r := image.Rect(0, 0, tc.w, 60)
		long, short := screen.NewSize(tc.w, 60, false), screen.NewSize(tc.w, 60, false)
		Cell(long, r, "Repositories", "pushed in 30 days  |  updated 14:05")
		Cell(short, r, "Repositories", "updated 14:05")
		if slices.Equal(long.Pix, short.Pix) != tc.short {
			t.Errorf("%d px: want the short instance %v", tc.w, tc.short)
		}
	}
}

// Cell paints the compact bar at the bottom of a part of the canvas, as on a small panel.
func TestCell(t *testing.T) {
	c := screen.NewSize(800, 480, false)
	c.Fill(c.Bounds(), screen.Black, 0)
	r := image.Rect(400, 240, 800, 480)
	if box := Cell(c, r, "Stocks", "close Mon 7 Dec"); box != image.Rect(403, 243, 797, 452) {
		t.Fatalf("box %v", box)
	}
	if n := inkIn(c, image.Rect(0, 0, 800, 240)); n != 800*240 {
		t.Fatalf("Cell painted outside r: %d of %d ink pixels left", n, 800*240)
	}
	small := screen.NewSize(400, 199, false)
	Layout(small, "Stocks", "close Mon 7 Dec")
	for y := 0; y < 22; y++ {
		for x := 0; x < 394; x++ {
			if c.ColorIndexAt(403+x, 455+y) != small.ColorIndexAt(3+x, 174+y) {
				t.Fatalf("the cell bar differs from the small panel bar at (%d, %d)", x, y)
			}
		}
	}
}

// A compact row in a box of 320 to 599 px (a mashup quadrant) draws its state in the 16 px row font.
func TestRowsStateFont(t *testing.T) {
	c := screen.NewSize(400, 170, false)
	m := agents.Build([]agents.Agent{{Window: "w1", Name: "api tests", State: "working", StateAt: now.Add(-time.Minute).UnixNano()}}, now)
	PaintRows(c, c.Bounds(), m, now)
	if !shows(c, 240, 20, 240+textWidth(text16, "working"), text16, "working") {
		t.Fatal("the state is not in the row font")
	}
}
