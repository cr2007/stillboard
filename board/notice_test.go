package board

import (
	"fmt"
	"image"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/internal/golden"
)

func TestNoticeGolden(t *testing.T) {
	for _, tc := range []struct {
		s    image.Point
		line string
	}{
		{image.Pt(800, 480), "tuios is not running"},
		{image.Pt(296, 128), "stillboard stopped at 14:32"},
	} {
		c := screen.NewSize(tc.s.X, tc.s.Y, false)
		Notice(c, tc.line, now)
		golden.Check(t, c, fmt.Sprintf("notice-%dx%d.png", tc.s.X, tc.s.Y))
	}
}
