package icons

import (
	"image"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
)

func TestEmojiIcon(t *testing.T) {
	for _, n := range []int{8, 9, 12, 13, 16, 17, 20, 21} {
		c := screen.NewSize(64, 64, false)
		Emoji(c, 8, 8, n)
		box := image.Rect(8, 8, 8+n, 8+n)
		all, in := inkIn(c, c.Bounds()), inkIn(c, box)
		if all == 0 || all != in {
			t.Errorf("n %d: ink %d, ink in the %d x %d box %d", n, all, n, n, in)
		}
		// the centre column, without the ring rows at its top and bottom
		if inkIn(c, image.Rect(8+n/2, 10, 9+n/2, 6+n)) == 0 {
			t.Errorf("n %d: no smile inside the ring", n)
		}
	}
}
