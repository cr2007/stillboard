package views

import (
	"image"
	"strings"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/board"
)

// Bold21 and Text16 are the data text styles of the repos and stocks views.
var (
	Bold21 = screen.Style{Font: screen.TRMNL21Bold, Size: 21, LineHeight: 21}
	Text16 = screen.Style{Font: screen.TRMNL16, Size: 16, LineHeight: 16}
)

// Notice paints s in the center of box, on two lines when it is too wide. Both gh views use it.
func Notice(c *screen.Canvas, box image.Rectangle, s string) {
	st := screen.TitleBase
	lines := []string{s}
	if st.Width(s) > box.Dx()-4 {
		w := strings.Fields(s)
		best := len(w) / 2
		lines = []string{strings.Join(w[:best], " "), strings.Join(w[best:], " ")}
		st = screen.TitleBarText
	}
	y := box.Min.Y + (box.Dy()-len(lines)*(st.LineHeight+4))/2
	for _, l := range lines {
		l = board.Fit(st, l, box.Dx()-4)
		c.Text(box.Min.X+(box.Dx()-st.Width(l))/2, y, st, l)
		y += st.LineHeight + 4
	}
}
