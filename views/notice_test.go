package views

import (
	"image"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
)

// TestNotice checks that a short notice paints on one line and a wide one on two, inside its box.
func TestNotice(t *testing.T) {
	cases := []struct {
		name  string
		box   image.Rectangle
		text  string
		lines int
	}{
		{"fits", image.Rect(0, 0, 400, 120), "Install the GitHub CLI (gh)", 1},
		{"wraps", image.Rect(10, 20, 170, 120), "Run gh auth login on this machine", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := screen.NewSize(200+tc.box.Max.X, 40+tc.box.Max.Y, false)
			Notice(c, tc.box, tc.text)
			if got := inkLines(c, tc.box); got != tc.lines {
				t.Errorf("ink lines: got %d, want %d", got, tc.lines)
			}
			if outside(c, tc.box) {
				t.Error("ink outside the box")
			}
			if top, bottom := margins(c, tc.box); top-bottom > 6 || bottom-top > 6 {
				t.Errorf("not centred: %d px above the ink, %d px below", top, bottom)
			}
		})
	}
}

// inkLines counts the bands of rows with ink inside box.
func inkLines(c *screen.Canvas, box image.Rectangle) int {
	lines, prev := 0, false
	for y := box.Min.Y; y < box.Max.Y; y++ {
		row := false
		for x := box.Min.X; x < box.Max.X; x++ {
			row = row || c.ColorIndexAt(x, y) == 1
		}
		if row && !prev {
			lines++
		}
		prev = row
	}
	return lines
}

// outside reports whether any pixel outside box has ink.
func outside(c *screen.Canvas, box image.Rectangle) bool {
	b := c.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if !image.Pt(x, y).In(box) && c.ColorIndexAt(x, y) == 1 {
				return true
			}
		}
	}
	return false
}

// margins gives the empty rows above the first and below the last ink row inside box.
func margins(c *screen.Canvas, box image.Rectangle) (top, bottom int) {
	first, last := -1, -1
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if c.ColorIndexAt(x, y) == 1 {
				if first < 0 {
					first = y
				}
				last = y
				break
			}
		}
	}
	return first - box.Min.Y, box.Max.Y - 1 - last
}
