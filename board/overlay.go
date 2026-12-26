package board

import (
	"fmt"
	"image"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/icons"
)

// Frame paints the board with [Paint], then the NEEDS YOU overlay when m has one (see [PaintOverlay]). mask masks
// secrets in the overlay text; buttons names the green button in its last line.
func Frame(c *screen.Canvas, m agents.Model, now time.Time, mask, buttons bool) {
	Paint(c, m, now)
	PaintOverlay(c, m, now, mask, buttons)
}

// PaintOverlay paints the NEEDS YOU overlay over a 40% shadow when m has one, over any view. mask true masks secrets
// in the overlay text. buttons true tells that the green button goes to the pane (see [overlayBox]).
func PaintOverlay(c *screen.Canvas, m agents.Model, now time.Time, mask, buttons bool) {
	if m.Overlay != nil {
		shade(c, 0.40)
		overlayBox(c, *m.Overlay, labelOf(m, *m.Overlay, bold21), m.MoreNeedYou, now, mask, buttons)
	}
}

// bayer is the 4x4 ordered dither matrix that shade uses.
var bayer = [4][4]float64{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}

// shade turns about share of the paper pixels to ink with an ordered 4x4 Bayer pattern. Ink stays ink.
func shade(c *screen.Canvas, share float64) {
	b := c.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if (bayer[y%4][x%4]+0.5)/16 < share {
				c.SetColorIndex(x, y, 1)
			}
		}
	}
}

// overlayBox paints the NEEDS YOU box for a in the centre of c. label is the name to show for a. more is the count
// of other agents that need you. buttons true puts the green button in the last line: it goes to the pane of a (buttons.GreenTarget).
// When the box would be under 150 px high, it paints a one-line box.
func overlayBox(c *screen.Canvas, a agents.Agent, label string, more int, now time.Time, mask, buttons bool) {
	// Step 1: the box size and place.
	b := c.Bounds()
	w, h := min(620, b.Dx()-min(40, b.Dx()/6)), min(260, b.Dy()-40)
	small := h < 150
	if small {
		h = 52
	}
	p := 20 // the inner padding: less in a narrow box, so the text keeps its room
	if w < 240 {
		p = 10
	}
	r := image.Rect(0, 0, w, h).Add(b.Min.Add(image.Pt((b.Dx()-w)/2, (b.Dy()-h)/2)))
	x := r.Min.X + p
	cut := r.Dx() - 2*p
	hx := r.Min.X + p + 32 // the head text, right of the icon

	// Step 2: the box, the icon and the head line.
	c.Fill(r, screen.White, 12)
	for i := range 3 {
		c.StrokeRounded(r.Inset(i), 12-i)
	}
	icons.Draw(c, r.Min.X+p-2, r.Min.Y+14, 24, agents.NeedsYou)
	age := ageText(a, now)
	room := r.Max.X - p - hx
	// Step 2.1: a small box has one line. The label and the text after it draw apart: a right-to-left label must
	// not reorder the age and the words.
	if small {
		name, rest := lineText(label, age, room)
		x := hx + drawText(c, hx, r.Min.Y+17, bold21, name)
		drawText(c, x, r.Min.Y+17, bold21, rest)
		return
	}

	words, name, rest := headText(label, age, room)
	nx := r.Max.X - p - textWidth(bold21, name) - ageWidth(rest) // the age has one place: a new minute moves no name
	if words == "" {
		nx = hx
	}
	c.Text(hx, r.Min.Y+17, bold21, words)
	nx += drawText(c, nx, r.Min.Y+17, bold21, name)
	drawText(c, nx, r.Min.Y+17, bold21, rest)
	c.Fill(image.Rect(r.Min.X+3, r.Min.Y+50, r.Max.X-3, r.Min.Y+52), screen.Black, 0)

	// Step 3: the parts under the head, each only when it fits under the one before it.
	// low is the bottom of the last part shown. A part shows only when it is below low and above r.Max.Y-8.
	low := r.Min.Y + 52
	show := func(top, bottom int) bool {
		if top < low || bottom > r.Max.Y-8 {
			return false
		}
		low = bottom
		return true
	}
	// Step 3.1: the first question line. With no command, the question can take two lines.
	msg := a.Message
	if mask {
		msg = agents.Mask(msg)
	}
	question, command, path := parseMessage(msg, a.BlockedBy)
	if question != "" && !draws(valueSmall, question) { // a script that the fonts do not have
		question = "Open the pane to read it."
	}
	q1, q2 := Fit(valueSmall, question, cut), ""
	if command == "" {
		q1, q2 = wrap2(valueSmall, question, cut)
	}
	if show(r.Min.Y+66, r.Min.Y+66+screen.ValueSmall.LineHeight) {
		drawText(c, x, r.Min.Y+66, valueSmall, q1)
	}
	// Step 3.2: the second question line and the folder, or the command box with the folder in it.
	folder := ""
	if f := a.Folder(); f != "" {
		folder = "in " + f
	}
	if command == "" {
		folderTop := r.Min.Y + 140
		if q2 != "" {
			if show(r.Min.Y+98, r.Min.Y+98+screen.ValueSmall.LineHeight) {
				drawText(c, x, r.Min.Y+98, valueSmall, q2)
			}
		} else {
			folderTop = r.Min.Y + 98 // no second question line: close the gap
		}
		if folder != "" && show(folderTop, folderTop+screen.LabelBase.LineHeight) {
			drawText(c, x, folderTop, labelBase, Fit(labelBase, folder, cut))
		}
	} else if show(r.Min.Y+110, r.Min.Y+170) {
		fit := Fit
		if path { // the file name is at the end
			fit = fitMiddle
		}
		c.StrokeRounded(image.Rect(x, r.Min.Y+110, r.Max.X-p, r.Min.Y+170), 8)
		drawText(c, x+p*6/10, r.Min.Y+120, bold21, fit(bold21, command, cut-p*12/10))
		if folder != "" {
			drawText(c, x+p*6/10, r.Min.Y+146, labelBase, Fit(labelBase, folder, cut-p*12/10))
		}
	}
	// Step 3.3: the other agents that need you, and the last line.
	if more > 0 && show(r.Min.Y+180, r.Min.Y+180+screen.LabelBase.LineHeight) {
		c.Text(x, r.Min.Y+180, screen.LabelBase, moreNeedText(more, cut))
	}
	if show(r.Max.Y-40, r.Max.Y-40+screen.LabelBase.LineHeight) {
		c.Text(x, r.Max.Y-40, screen.LabelBase, actText(buttons, cut))
	}
}

// actText is the last line of the overlay: what the person can do, cut to w px. With buttons it names the green
// button, in the longest form that fits.
func actText(buttons bool, w int) string {
	forms := []string{"Review it on the machine."}
	if buttons {
		forms = []string{"Press green to go to the pane, or review it on the machine.", "Press green to go to the pane.",
			"Green: go to the pane."}
	}
	return firstFit(screen.LabelBase, w, forms...)
}

// ageWidth is the place for the age in the overlay head: every age up to [widestAge] takes the same width.
func ageWidth(age string) int {
	if age == "" {
		return 0
	}
	return max(textWidth(bold21, age), textWidth(bold21, "  "+widestAge))
}

// headText gives the head text right of the icon in room px: the words "NEEDS YOU", the label, and the age after it.
// When the full label and the age do not fit next to the words, it drops the words and gives the label their room.
func headText(label, age string, room int) (words, name, rest string) {
	if age != "" {
		age = "  " + age
	}
	words = "NEEDS YOU"
	if w := bold21.Width(words) + 20; w+textWidth(bold21, label)+ageWidth(age) <= room {
		room -= w
	} else {
		words = ""
	}
	name, rest = cutName(label, age, room)
	return words, name, rest
}

// lineText gives the label and the rest of "<label> needs you <age>" in room px. When that does not fit, it drops
// "needs you" (the icon says it) and cuts the label.
func lineText(label, age string, room int) (name, rest string) {
	if age != "" {
		age = " " + age
	}
	if rest = " needs you" + age; textWidth(bold21, label)+textWidth(bold21, rest) <= room {
		return label, rest
	}
	return cutName(label, age, room)
}

// cutName gives the label and then rest in room px. It cuts the label first, then rest. When no part of the label
// fits next to rest, rest goes: the name tells who needs you. A bare "..." names nobody.
func cutName(label, rest string, room int) (string, string) {
	l := Fit(bold21, label, room-textWidth(bold21, rest))
	if namesSomeone := l != "" && l != "..."; namesSomeone || label == "" {
		return l, Fit(bold21, rest, room-textWidth(bold21, l))
	}
	return Fit(bold21, label, room), ""
}

// moreNeedText is the overlay line for other agents that need you: "N more agents need you" ("1 more agent needs
// you"), else "N more need you", else "N more", cut to w px.
func moreNeedText(more, w int) string {
	full := fmt.Sprintf("%d more agents need you", more)
	if more == 1 {
		full = "1 more agent needs you"
	}
	return firstFit(screen.LabelBase, w, full, fmt.Sprintf("%d more need you", more), fmt.Sprintf("%d more", more))
}
