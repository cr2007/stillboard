package board

import (
	"fmt"
	"image"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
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
		golden(t, c, fmt.Sprintf("notice-%dx%d.png", tc.s.X, tc.s.Y))
	}
}

func TestOverlayUnmasked(t *testing.T) {
	m := fixture(t)
	a := *m.Overlay
	a.Message, a.BlockedBy = "approve Bash: deploy --token=ghp_a1B2c3D4e5F6g7H8i9J0", "approval"
	masked := screen.NewSize(800, 480, false)
	Overlay(masked, a, m.Label(a), 0, now, true)
	plain := screen.NewSize(800, 480, false)
	Overlay(plain, a, m.Label(a), 0, now, false)
	if inkCount(masked) == inkCount(plain) {
		t.Error("the mask switch changes no ink")
	}
}
