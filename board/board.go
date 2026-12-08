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

// Paint draws the agent board on c. now.Location() sets the HH:MM zone.
func Paint(c *screen.Canvas, m agents.Model, now time.Time) {
	if compact(c) {
		paintCompact(c, m, now)
		return
	}
	label, rest := barText(m, now, barRoom(c))
	lay := titleBar(c, label, rest, agents.Working)

	top := lay.Min.Y
	line := topLine(m, lay.Dx())
	if ts := topStyle(line, lay.Dx()); lay.Min.Y+ts.LineHeight <= lay.Max.Y {
		c.Text(lay.Min.X, lay.Min.Y, ts, Fit(ts, line, lay.Dx()))
		top = lay.Min.Y + ts.LineHeight + 16
	}
	if tiles := image.Rect(lay.Min.X, lay.Min.Y+52, lay.Max.X, lay.Min.Y+110); tiles.Max.Y+16+3*36 <= lay.Max.Y { // else the tiles go first: the rows matter more
		cols := screen.Columns(tiles, 3, screen.GapMedium)
		if tilesFit(cols[0].Dx(), m.Counts) { // else the rows alone: their icons give the states
			labels := cols[0].Dx() >= 44+screen.LabelBase.Width("NEEDS YOU")+10+12+screen.ValueSmall.Width(fmt.Sprint(maxCount(m.Counts)))
			for i, r := range cols {
				tile(c, r, agents.Word(i), m.Counts[i], labels)
			}
			top = tiles.Max.Y + 16
		}
	}

	slots := 0
	for y := top; y+30 <= lay.Max.Y; y += 36 {
		slots++
	}
	shown, more := agents.Fit(m.Rows, slots)
	for i, r := range shown {
		row(c, lay, m, r, top+36*i, now, regular)
	}
	if more > 0 {
		c.Text(lay.Min.X+34, top+36*len(shown), screen.TitleBase, moreText(screen.TitleBase, more, lay.Dx()-34))
	}
}

// moreText is the last row for more panes off the board: "N more agents", else "N more", cut to w px.
func moreText(st screen.Style, more, w int) string {
	s := fmt.Sprintf("%d more agents", more)
	if more == 1 {
		s = "1 more agent"
	}
	if st.Width(s) > w {
		s = fmt.Sprintf("%d more", more)
	}
	return Fit(st, s, w)
}

// barRoom is the width for the title bar text: the bar less "Agents", the icon and the margins.
func barRoom(c *screen.Canvas) int {
	return c.Bounds().Inset(screen.Gap).Dx() - 68 - titleBarText.Width("Agents")
}

// titleBar clears c, paints the title bar with the icon of w and the text label and rest, and gives the full-view box.
func titleBar(c *screen.Canvas, label, rest string, w agents.Word) image.Rectangle {
	c.Fill(c.Bounds(), screen.White, 0)
	st := titleBarText
	// FullView paints the bar only with a title or an instance. Its StrokedText has no emoji icons: draw the instance here.
	lay := c.FullView("", " ")
	bar := image.Rect(lay.Min.X, lay.Max.Y+10, lay.Max.X, lay.Max.Y+50)
	barInstance(c, bar, label, rest)
	icons.Draw(c, bar.Min.X+10, bar.Min.Y+10, 20, w)
	c.StrokedText(bar.Min.X+38, bar.Min.Y+13, st, Fit(st, "Agents", bar.Dx()-48))
	return lay
}

// barInstance draws the parts one after the other at the right end of bar as FullView does. Each part is in visual
// order (see shape), with each emoji cluster as an icon on a paper square.
func barInstance(c *screen.Canvas, bar image.Rectangle, parts ...string) {
	st := titleBarText
	x := bar.Max.X - screen.Gap
	for _, p := range parts {
		x -= textWidth(st, p)
	}
	top := bar.Min.Y + (bar.Dy()-st.LineHeight)/2 + 1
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

// tilesFit reports whether a tile w px wide holds its icon and each count.
func tilesFit(w int, counts [3]int) bool {
	return 12+24+6+screen.ValueSmall.Width(fmt.Sprint(maxCount(counts)))+12 <= w
}

func maxCount(counts [3]int) int { return max(counts[0], counts[1], counts[2]) }

// tile paints one count tile. With labels false no tile shows its word, so the three tiles stay alike.
func tile(c *screen.Canvas, r image.Rectangle, w agents.Word, count int, labels bool) {
	c.StrokeRounded(r, 10)
	if w == agents.NeedsYou {
		c.StrokeRounded(r.Inset(1), 9)
		c.StrokeRounded(r.Inset(2), 8)
	}
	icons.Draw(c, r.Min.X+12, r.Min.Y+17, 24, w)
	n := fmt.Sprint(count)
	nx := r.Max.X - 12 - screen.ValueSmall.Width(n)
	c.Text(nx, r.Min.Y+14, screen.ValueSmall, n)
	if label := strings.ToUpper(w.String()); labels && r.Min.X+44+screen.LabelBase.Width(label) <= nx-10 {
		c.Text(r.Min.X+44, r.Min.Y+21, screen.LabelBase, label)
	}
}

func row(c *screen.Canvas, lay image.Rectangle, m agents.Model, r agents.Row, y int, now time.Time, g rowGeom) {
	x0 := lay.Min.X + 4
	if r.Child {
		x0 = lay.Min.X + g.indent
		vx, end := lay.Min.X+g.indent*12/34, x0-6
		if g.indent <= 8 { // a short tick: the names get the room
			vx, end = lay.Min.X+1, x0-2
		}
		c.Fill(image.Rect(vx, y-g.pitch/3, vx+2, y+g.pitch*2/7), screen.Black, 0)
		c.Fill(image.Rect(vx, y+g.pitch*2/7-2, end, y+g.pitch*2/7), screen.Black, 0)
	}
	icons.Draw(c, x0, y+g.iconDy, g.icon, r.Word)
	st := g.text
	if r.Word == agents.NeedsYou {
		st = g.bold
	}
	label := labelOf(m, r.Agent, st)
	stateSt := st
	folderX := lay.Min.X + lay.Dx()*42/100
	stateX := lay.Min.X + lay.Dx()*74/100
	nameEnd := folderX - 10
	if lay.Dx() < 600 {
		stateX = lay.Min.X + lay.Dx()*60/100
		nameEnd = stateX - 10
		stateSt = titleBase
	} else if f := r.Agent.Folder(); f == "" {
		nameEnd = stateX - 10 // no folder: the name takes its space
	} else {
		drawText(c, folderX, y+2, labelBase, Fit(labelBase, f, stateX-10-folderX))
	}

	nx := x0 + g.icon + g.gap
	narrow := lay.Dx() < 320 // no room for a state column: the icon gives the state
	stateEnd := lay.Max.X
	if r.Agent.State != "limit_reached" { // a limit row shows the reset time in place of the age
		if age := ageText(r.Agent, now); age != "" {
			ageX := lay.Max.X - textWidth(g.text, age)
			if !narrow || ageX-g.gap-nx >= g.minName { // on a very narrow board the name comes first
				drawText(c, ageX, y, g.text, age)
				stateEnd = ageX - g.gap
			}
		}
	}
	state := r.State
	if state == "" {
		state = agents.StateWord(r.Agent, now.Location())
	}
	switch {
	case !narrow:
		drawText(c, stateX, y, stateSt, stateWithNote(stateSt, stateText(stateSt, state, stateEnd-stateX), r.Note, stateEnd-stateX))
	case r.Agent.State == "limit_reached" && g.gap < 10 && textWidth(g.text, state) > lay.Dx()/3:
		nameEnd = stateEnd // a tiny board: the name comes before a long reset time
	case r.Agent.State == "limit_reached":
		s := stateText(g.text, state, lay.Dx()/2)
		stateEnd = lay.Max.X - textWidth(g.text, s)
		drawText(c, stateEnd, y, g.text, s)
		nameEnd = stateEnd - 10
	default:
		nameEnd = stateEnd
	}

	drawText(c, nx, y, st, Fit(st, label, nameEnd-nx))
	c.Divider(lay.Min.X, y+g.pitch*29/36, lay.Dx())
}

// labelOf gives the name to show for a (see agents.Model.Label). When no character of it draws (a script that the
// fonts do not have, or only spaces), it gives the folder, then the short id.
// When another row shows the same label, it adds the short id to both. A subagent row shows its name, and takes no part in this.
func labelOf(m agents.Model, a agents.Agent, st screen.Style) string {
	if a.Sub {
		if draws(st, a.Name) {
			return a.Name
		}
		return "subagent"
	}
	l := baseLabel(m, a, st)
	for _, r := range m.Rows {
		if !r.Agent.Sub && r.Agent.Window != a.Window && baseLabel(m, r.Agent, st) == l {
			return l + " " + a.ShortID()
		}
	}
	return l
}

func baseLabel(m agents.Model, a agents.Agent, st screen.Style) string {
	for _, s := range []string{m.Label(a), a.Folder()} {
		if draws(st, s) {
			return s
		}
	}
	return a.ShortID()
}

// ageText is the time since the last state change, or "" when the time is unknown.
func ageText(a agents.Agent, now time.Time) string {
	if a.StateAt == 0 {
		return ""
	}
	return Coarse(now.Sub(time.Unix(0, a.StateAt)))
}

// stateText fits s in w px. When it does not fit, a trailing " (...)" goes first, then "limit " before "until".
func stateText(st screen.Style, s string, w int) string {
	if textWidth(st, s) > w && strings.HasSuffix(s, ")") {
		if i := strings.LastIndex(s, " ("); i > 0 {
			s = s[:i]
		}
	}
	if rest, ok := strings.CutPrefix(s, "limit until "); ok && textWidth(st, s) > w {
		s = "until " + rest
	}
	return Fit(st, s, w)
}

// stateWithNote is s and ", note" when both fit in w px, else s. The note is a subagent count that has no row.
func stateWithNote(st screen.Style, s, note string, w int) string {
	if n := s + ", " + note; note != "" && textWidth(st, n) <= w {
		return n
	}
	return s
}

// topLine is the line above the tiles. When it does not fit in w px, it is shorter: "6 of 11 working", then "6 of 11".
func topLine(m agents.Model, w int) string {
	lines := []string{"No agents working", "No agents"}
	if m.Active > 0 {
		noun := "agents"
		if m.Active == 1 {
			noun = "agent"
		}
		n := fmt.Sprintf("%d of %d", m.Working, m.Active)
		lines = []string{n + " " + noun + " working", n + " working", n}
	}
	for _, s := range lines[:len(lines)-1] {
		if screen.ValueSmall.Width(s) <= w {
			return s
		}
	}
	return lines[len(lines)-1]
}

// topStyle is ValueBase when s fits in w px, else ValueSmall.
func topStyle(s string, w int) screen.Style {
	if screen.ValueBase.Width(s) <= w {
		return screen.ValueBase
	}
	return screen.ValueSmall
}

// barText is the instance when it fits in w px, else the update time alone, cut to w.
func barText(m agents.Model, now time.Time, w int) (label, rest string) {
	if label, rest = instance(m, now); textWidth(titleBarText, label)+textWidth(titleBarText, rest) <= w {
		return label, rest
	}
	return "", Fit(titleBarText, "updated "+now.Format("15:04"), w)
}

// instance is the title bar text in two parts: the label of the last event, and the rest with the paint time.
// They draw apart, so a right-to-left label does not reorder the rest.
func instance(m agents.Model, now time.Time) (label, rest string) {
	updated := "updated " + now.Format("15:04")
	if m.Last == nil {
		return "", updated
	}
	at := time.Unix(0, m.Last.StateAt).In(now.Location()).Format("15:04")
	return labelOf(m, *m.Last, titleBarText), fmt.Sprintf(" %s %s  |  %s", agents.WordOf(*m.Last), at, updated)
}

// rowGeom holds the sizes of a row: the regular board and the compact one.
type rowGeom struct {
	icon, iconDy, pitch, indent, minName, gap int
	text, bold                                screen.Style
}

var (
	regular = rowGeom{20, 0, 36, 34, 70, 10, titleBase, bold21}
	tiny    = rowGeom{14, 1, 20, 8, 40, 5, text16, titleBarText}
	// text16 is the regular TRMNL16 at its design size: the compact row font.
	text16 = withFallback(screen.Style{Font: screen.TRMNL16, Size: 16, LineHeight: 16}, 12, 16)
)

// compact reports whether c is a strip or a tiny panel: under 200 px high or under 320 px wide.
func compact(c *screen.Canvas) bool { return c.Bounds().Dy() < 200 || c.Bounds().Dx() < 320 }

// paintCompact paints the board for a small panel: a short title bar, one short top line and the rows. No tiles.
func paintCompact(c *screen.Canvas, m agents.Model, now time.Time) {
	c.Fill(c.Bounds(), screen.White, 0)
	const margin, barH = 3, 22
	b := c.Bounds().Inset(margin)
	bar := image.Rect(b.Min.X, b.Max.Y-barH, b.Max.X, b.Max.Y)
	c.Fill(bar, screen.Gray70, 8)
	st := titleBarText
	top := bar.Min.Y + (barH-st.LineHeight)/2 + 1
	icons.Draw(c, bar.Min.X+6, bar.Min.Y+4, 14, agents.Working)
	room := bar.Dx() - 24 - 8
	if bar.Dx() >= 200 { // a narrow bar keeps the icon and the time: no room for the word
		c.StrokedText(bar.Min.X+24, top, st, "Agents")
		room -= textWidth(st, "Agents") + 6
	}
	label, rest := barText(m, now, room)
	if textWidth(st, "updated 00:00") > room {
		rest = now.Format("15:04")
	}
	barInstance(c, bar.Inset(-2), label, rest) // barInstance keeps a Gap from the end: move the bar out so the bar text sits 6 px in
	lay := image.Rect(b.Min.X, b.Min.Y, b.Max.X, bar.Min.Y-margin)

	y := lay.Min.Y
	line, slots := compactPlan(lay, len(m.Rows))
	if line {
		drawText(c, lay.Min.X+2, y+1, titleBarText, compactLine(m, lay.Dx()))
		y += 20
	}
	shown, more := agents.Fit(m.Rows, slots)
	for i, r := range shown {
		row(c, lay, m, r, y+tiny.pitch*i, now, tiny)
	}
	if more > 0 {
		c.Text(lay.Min.X+20, y+tiny.pitch*len(shown), titleBarText, moreText(titleBarText, more, lay.Dx()-20))
	}
}

// compactPlan says whether the top line fits, and how many row slots follow. When the line would leave room for
// fewer than 3 agent rows (with "N more agents" in the last slot), the line goes: the rows are the urgent news.
func compactPlan(lay image.Rectangle, rows int) (line bool, slots int) {
	count := func(y int) (n int) {
		for ; y+16 <= lay.Max.Y; y += tiny.pitch {
			n++
		}
		return n
	}
	line = lay.Min.Y+text16.LineHeight <= lay.Max.Y
	if line {
		slots = count(lay.Min.Y + 20)
		if slots < 3 || slots == 3 && rows > 3 {
			line = false
		}
	}
	if !line {
		slots = count(lay.Min.Y)
	}
	return line, slots
}

// compactLine is the one top line of a small board: who needs you first, then the working count, cut to fit w px.
func compactLine(m agents.Model, w int) string {
	var lines []string
	if n := m.Counts[agents.NeedsYou]; n > 0 {
		verb := "need"
		if n == 1 {
			verb = "needs"
		}
		lines = append(lines, fmt.Sprintf("%d %s you, %d of %d working", n, verb, m.Working, m.Active), fmt.Sprintf("%d %s you", n, verb))
	}
	lines = append(lines, topLine(m, w))
	for _, s := range lines {
		if textWidth(titleBarText, s) <= w {
			return s
		}
	}
	return Fit(titleBarText, lines[len(lines)-1], w)
}
