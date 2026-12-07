package board

import (
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/icons"
)

// Frame paints the board, then the NEEDS YOU overlay over a 40% shadow when m has one.
func Frame(c *screen.Canvas, m agents.Model, now time.Time) {
	Paint(c, m, now)
	if m.Overlay != nil {
		Shade(c, 0.40)
		Overlay(c, *m.Overlay, m.MoreNeedYou, now)
	}
}

var bayer = [4][4]float64{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}

// Shade turns about share of the paper pixels to ink with an ordered 4x4 Bayer pattern. Ink stays ink.
func Shade(c *screen.Canvas, share float64) {
	b := c.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if (bayer[y%4][x%4]+0.5)/16 < share {
				c.SetColorIndex(x, y, 1)
			}
		}
	}
}

// Overlay paints the NEEDS YOU box for a in the centre of c. more is the count of other agents that need you.
func Overlay(c *screen.Canvas, a agents.Agent, more int, now time.Time) {
	b := c.Bounds()
	w, h := min(620, b.Dx()-40), min(260, b.Dy()-40)
	r := image.Rect(0, 0, w, h).Add(b.Min.Add(image.Pt((b.Dx()-w)/2, (b.Dy()-h)/2)))
	x := r.Min.X + 20
	cut := r.Dx() - 40

	// low is the bottom of the last part shown. A part shows only when it is below low and above r.Max.Y-8.
	low := r.Min.Y
	show := func(top, bottom int) bool {
		if top < low || bottom > r.Max.Y-8 {
			return false
		}
		low = bottom
		return true
	}

	c.Fill(r, screen.White, 12)
	for i := range 3 {
		c.StrokeRounded(r.Inset(i), 12-i)
	}

	if show(r.Min.Y, r.Min.Y+52) {
		icons.Draw(c, r.Min.X+18, r.Min.Y+14, 24, agents.NeedsYou)
		head := r.Min.X + 52 + c.Text(r.Min.X+52, r.Min.Y+17, bold21, Fit(bold21, "NEEDS YOU", r.Max.X-20-(r.Min.X+52))) + 20
		age := "  " + Coarse(now.Sub(time.Unix(0, a.StateAt)))
		s := Fit(bold21, a.Name, r.Max.X-20-head-bold21.Width(age)) + age
		c.Text(r.Max.X-20-bold21.Width(s), r.Min.Y+17, bold21, s)
		c.Fill(image.Rect(r.Min.X+3, r.Min.Y+50, r.Max.X-3, r.Min.Y+52), screen.Black, 0)
	}

	question, command := splitMessage(Mask(a.Message))
	if show(r.Min.Y+66, r.Min.Y+66+screen.ValueSmall.LineHeight) {
		c.Text(x, r.Min.Y+66, screen.ValueSmall, Fit(screen.ValueSmall, question, cut))
	}

	folder := "in " + Folder(a.Cwd)
	if command == "" {
		if show(r.Min.Y+120, r.Min.Y+120+screen.LabelBase.LineHeight) {
			c.Text(x, r.Min.Y+120, screen.LabelBase, Fit(screen.LabelBase, folder, cut))
		}
	} else if show(r.Min.Y+110, r.Min.Y+170) {
		c.StrokeRounded(image.Rect(x, r.Min.Y+110, r.Max.X-20, r.Min.Y+170), 8)
		c.Text(x+12, r.Min.Y+120, bold21, Fit(bold21, command, cut-24))
		c.Text(x+12, r.Min.Y+146, screen.LabelBase, Fit(screen.LabelBase, folder, cut-24))
	}

	if more > 0 && show(r.Min.Y+180, r.Min.Y+180+screen.LabelBase.LineHeight) {
		s := fmt.Sprintf("+%d more need you", more)
		c.Text(x, r.Min.Y+180, screen.LabelBase, Fit(screen.LabelBase, s, cut))
	}

	// Phase 5 (buttons) adds "Button 2: go to the pane."
	if show(r.Max.Y-40, r.Max.Y-40+screen.LabelBase.LineHeight) {
		c.Text(x, r.Max.Y-40, screen.LabelBase, Fit(screen.LabelBase, "Review it on the machine.", cut))
	}
}

// splitMessage gives the first non-empty line as the question,
// and the other non-empty lines, joined with a space, as the command.
func splitMessage(s string) (question, command string) {
	var rest []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if question == "" {
			question = l
		} else {
			rest = append(rest, l)
		}
	}
	return question, strings.Join(rest, " ")
}
