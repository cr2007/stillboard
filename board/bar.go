package board

import (
	"image"
	"strings"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/icons"
)

// The title bar of a view. The agent board and the data views (package views) draw the same bar: the full 40 px
// bar under a full view, the compact 22 px bar on a small panel and in a mashup quadrant.

// noIcon is the icon of a bar with no icon: a data view has none.
const noIcon agents.Word = -1

// barSize is the geometry of a bar: height, corner radius, icon size, the padding before the icon, the gap after
// it, the padding at the right end, and the gap between the title and the instance.
type barSize struct{ h, radius, icon, pad, titleGap, right, instGap int }

var (
	fullBar    = barSize{h: 40, radius: 10, icon: 20, pad: 10, titleGap: 8, right: screen.Gap, instGap: 20}
	compactBar = barSize{h: 22, radius: 8, icon: 14, pad: 6, titleGap: 4, right: 8, instGap: 6}
)

// Layout clears c and paints the title bar of a view with title and instance: the full 40 px bar, or the compact
// 22 px bar on a small panel (under 200 px high or under 320 px wide). It gives the layout box above the bar.
func Layout(c *screen.Canvas, title, instance string) image.Rectangle {
	if Compact(c) {
		return Cell(c, c.Bounds(), title, instance)
	}
	bar, lay := fullFrame(c)
	drawBar(c, bar, fullBar, title, noIcon, shortInstance(bar, fullBar, title, instance))
	return lay
}

// Cell clears r and paints the compact title bar at its bottom, as on a small panel. It gives the box above the bar.
func Cell(c *screen.Canvas, r image.Rectangle, title, instance string) image.Rectangle {
	c.Fill(r, screen.White, 0)
	bar, box := cell(r)
	drawBar(c, bar, compactBar, title, noIcon, shortInstance(bar, compactBar, title, instance))
	return box
}

// instSep splits the parts of an instance. The last part is the one to keep.
const instSep = "  |  "

// shortInstance gives instance, or its last part when the whole does not fit next to the title in bar r. When that
// still does not fit, "updated HH:MM" drops its word, so the title stays whole. The agent board does the same.
func shortInstance(r image.Rectangle, s barSize, title, instance string) string {
	room := s.room(r, title, noIcon)
	if i := strings.LastIndex(instance, instSep); i >= 0 && barWidth(instance) > room {
		instance = instance[i+len(instSep):]
	}
	if t, ok := strings.CutPrefix(instance, "updated "); ok && barWidth(instance) > room {
		return t
	}
	return instance
}

// fullFrame clears c and gives the full bar at the bottom and the layout box above it.
func fullFrame(c *screen.Canvas) (bar, lay image.Rectangle) {
	c.Fill(c.Bounds(), screen.White, 0)
	lay = c.Bounds().Inset(screen.Gap)
	bar = image.Rect(lay.Min.X, lay.Max.Y-fullBar.h, lay.Max.X, lay.Max.Y)
	lay.Max.Y = bar.Min.Y - screen.Gap
	return bar, lay
}

// cell gives the compact bar at the bottom of r and the box above it, each with a 3 px margin.
func cell(r image.Rectangle) (bar, box image.Rectangle) {
	const margin = 3
	b := r.Inset(margin)
	bar = image.Rect(b.Min.X, b.Max.Y-compactBar.h, b.Max.X, b.Max.Y)
	return bar, image.Rectangle{b.Min, image.Pt(b.Max.X, max(b.Min.Y, bar.Min.Y-margin))} // empty, not turned, when r is tiny
}

// titleX gives the x of the title in bar r.
func (s barSize) titleX(r image.Rectangle, icon agents.Word) int {
	if icon == noIcon {
		return r.Min.X + s.pad
	}
	return r.Min.X + s.pad + s.icon + s.titleGap
}

// title gives the title to draw in bar r, cut to fit. A compact bar under 200 px wide has no title: its room goes
// to the instance.
func (s barSize) title(r image.Rectangle, title string, icon agents.Word) string {
	if s == compactBar && r.Dx() < 200 {
		return ""
	}
	return Fit(titleBarText, title, r.Max.X-s.right-s.titleX(r, icon))
}

// room gives the width for the instance in bar r.
func (s barSize) room(r image.Rectangle, title string, icon agents.Word) int {
	w := r.Max.X - s.right - s.titleX(r, icon)
	if t := s.title(r, title, icon); t != "" {
		w -= textWidth(titleBarText, t) + s.instGap
	}
	return w
}

// drawBar paints bar r in size s: the icon (none for noIcon), the title, and the instance parts at the right end.
// When they do not fit, the title is cut first. When the parts still do not fit, it draws the last part alone, cut.
func drawBar(c *screen.Canvas, r image.Rectangle, s barSize, title string, icon agents.Word, parts ...string) {
	// Step 1: the bar and the icon.
	c.Fill(r, screen.Gray70, s.radius)
	st := titleBarText
	if icon != noIcon {
		icons.Draw(c, r.Min.X+s.pad, r.Min.Y+(r.Dy()-s.icon)/2, s.icon, icon)
	}
	// Step 2: the title, cut to leave room for the instance.
	top := r.Min.Y + (r.Dy()-st.LineHeight)/2 + 1
	w := barWidth(parts...)
	t, x := s.title(r, title, icon), s.titleX(r, icon)
	room := r.Max.X - s.right - x
	if t != "" && textWidth(st, t)+s.instGap+w > room { // the instance has the data time or the error: the title is cut first
		t = Fit(st, t, room-s.instGap-w)
	}
	if t != "" {
		c.StrokedText(x, top, st, t)
		room -= textWidth(st, t) + s.instGap
	}
	// Step 3: the instance at the right end.
	if w > room && len(parts) > 0 {
		last := parts[len(parts)-1]
		slot := clockWidth(st, last) - textWidth(st, last) // the room the widest times take beyond these
		parts = []string{Fit(st, last, room-slot)}
	}
	barInstance(c, r.Max.X-s.right, top, parts...)
}

// barWidth is the width that the instance parts take. The last part ends with the times, so it takes its
// [clockWidth]: the parts before it stay in place when a time changes.
func barWidth(parts ...string) int {
	w := 0
	for i, p := range parts {
		if i < len(parts)-1 {
			w += textWidth(titleBarText, p)
		} else {
			w += clockWidth(titleBarText, p)
		}
	}
	return w
}

// barInstance draws the parts one after the other in [barWidth] px that end at x1, with the line box top at top. Each part is in visual
// order (see shape), with each emoji cluster as an icon on a paper square.
func barInstance(c *screen.Canvas, x1, top int, parts ...string) {
	st := titleBarText
	x := x1 - barWidth(parts...)
	for _, p := range parts {
		runs(shape(p), func(part string, emoji bool) {
			if !emoji {
				x += c.StrokedText(x, top, st, part)
				return
			}
			n := emojiSize(st)
			y := top + (st.LineHeight-n)/2
			c.Fill(image.Rect(x, y-1, x+n+2, y+n+1), screen.White, 0)
			icons.Emoji(c, x+1, y, n)
			x += n + 2
		})
	}
}
