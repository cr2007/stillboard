package board

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/icons"
)

// Paint draws page m.Page of the agent board on c and gives the page count. now.Location() sets the HH:MM zone.
// A [Compact] panel gets the rows of [PaintRows] under a short title bar, and no tiles.
func Paint(c *screen.Canvas, m agents.Model, now time.Time) int {
	if Compact(c) {
		return paintCompact(c, m, now)
	}
	// Step 1: clear c and paint the top line.
	bar, lay := fullFrame(c)
	top := lay.Min.Y
	line := topLine(m, lay.Dx())
	if ts := topStyle(line, lay.Dx()); lay.Min.Y+ts.LineHeight <= lay.Max.Y {
		c.Text(lay.Min.X, lay.Min.Y, ts, Fit(ts, line, lay.Dx()))
		top = lay.Min.Y + ts.LineHeight + 16
	}
	// Step 2: the count tiles, when they and 3 rows fit.
	if bottom, shown := paintTiles(c, lay, m.Counts); shown {
		top = bottom
	}

	// Step 3: the rows of this page, and "N more agents" in the last slot.
	slots := 0
	for y := top; y+30 <= lay.Max.Y; y += regular.pitch {
		slots++
	}
	pages := paintList(c, lay, m, top, slots, now, regular)
	// Step 4: the title bar.
	title := pageTitle(m.Page, pages)
	label, rest := barText(m, now, fullBar.room(bar, title, agents.Working))
	drawBar(c, bar, fullBar, title, agents.Working, label, rest)
	return pages
}

// pageTitle is the title of the board: "Agents", and "Agents, page K of N" on page 2 and later.
func pageTitle(page, pages int) string {
	if k := page % pages; k > 0 {
		return fmt.Sprintf("Agents, page %d of %d", k+1, pages)
	}
	return "Agents"
}

// moreText is the last row for more panes off the board: "N more agents", else "N more", cut to w px.
func moreText(st screen.Style, more, w int) string {
	s := fmt.Sprintf("%d more agents", more)
	if more == 1 {
		s = "1 more agent"
	}
	return firstFit(st, w, s, fmt.Sprintf("%d more", more))
}

// paintTiles paints the three count tiles under the top line of lay and gives the top of the rows under them. It
// paints nothing when 3 rows do not fit under the tiles, or when a tile cannot hold its icon and count.
func paintTiles(c *screen.Canvas, lay image.Rectangle, counts [3]int) (bottom int, shown bool) {
	tiles := image.Rect(lay.Min.X, lay.Min.Y+52, lay.Max.X, lay.Min.Y+110)
	if tiles.Max.Y+16+3*regular.pitch > lay.Max.Y { // the rows matter more
		return 0, false
	}
	cols := screen.Columns(tiles, 3, screen.GapMedium)
	w, countW := cols[0].Dx(), screen.ValueSmall.Width(fmt.Sprint(slices.Max(counts[:])))
	if 12+24+6+countW+12 > w { // the rows alone: their icons give the states
		return 0, false
	}
	labelsFit := w >= 44+screen.LabelBase.Width("NEEDS YOU")+10+12+countW
	for i, r := range cols {
		tile(c, r, agents.Word(i), counts[i], labelsFit)
	}
	return tiles.Max.Y + 16, true
}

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

// row paints agent row r at line top y in lay, with the sizes of g: a tick for a child row, the icon, the name, the
// folder (on a wide board), the state and the age.
func row(c *screen.Canvas, lay image.Rectangle, m agents.Model, r agents.Row, y int, now time.Time, g rowGeom) {
	// Step 1: the tick of a child row and the icon.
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
	// Step 2: the columns, and the folder on a wide board.
	label := labelOf(m, r.Agent, st)
	wide := lay.Dx() >= 600
	stateSt := st
	folderX := lay.Min.X + lay.Dx()*42/100
	stateX := lay.Min.X + lay.Dx()*74/100
	nameEnd := folderX - 10
	if !wide {
		stateX = lay.Min.X + lay.Dx()*60/100
		nameEnd = stateX - 10
		stateSt = g.text // a narrow board draws the state in the plain style, also for NEEDS YOU
	} else if f := r.Agent.Folder(); f == "" {
		nameEnd = stateX - 10 // no folder: the name takes its space
	} else {
		drawText(c, folderX, y+2, labelBase, Fit(labelBase, f, stateX-10-folderX))
	}

	// Step 3: the age at the right end.
	nx := x0 + g.icon + g.gap
	narrow := lay.Dx() < 320 // no room for a state column: the icon gives the state
	stateEnd := lay.Max.X
	limited := r.Agent.State == "limit_reached"
	if !limited { // a limit row shows the reset time in place of the age
		if age := ageText(r.Agent, now); age != "" {
			ageX := lay.Max.X - textWidth(g.text, age)
			if !narrow || ageX-g.gap-nx >= g.minName { // on a very narrow board the name comes first
				drawText(c, ageX, y, g.text, age)
				stateEnd = ageX - g.gap
				if narrow { // the name ends here: give each age the same place, so the cut does not move
					stateEnd = min(stateEnd, lay.Max.X-textWidth(g.text, widestAge)-g.gap)
				}
			}
		}
	}
	// Step 4: the state. On a narrow board only a limit row shows it, at the right end.
	state := r.State
	if state == "" {
		state = agents.StateWord(r.Agent, now)
	}
	// a tiny board: the name comes before a long reset time
	nameFirst := limited && g.gap < 10 && textWidth(g.text, state) > lay.Dx()/3
	switch {
	case !narrow:
		drawText(c, stateX, y, stateSt, stateWithNote(stateSt, stateText(stateSt, state, stateEnd-stateX), r.Note, stateEnd-stateX))
	case limited && !nameFirst:
		s := stateText(g.text, state, lay.Dx()/2)
		stateEnd = lay.Max.X - textWidth(g.text, s)
		drawText(c, stateEnd, y, g.text, s)
		nameEnd = stateEnd - 10
	default:
		nameEnd = stateEnd
	}

	// Step 5: the name in the room that is left, and the divider.
	drawText(c, nx, y, st, Fit(st, label, nameEnd-nx))
	c.Divider(lay.Min.X, y+g.pitch*29/36, lay.Dx())
}

// labelOf gives the name to show for a (see [agents.Agent.Label]). When no character of it draws (a script that the
// fonts do not have, or only spaces), it gives the folder, then the short id.
// When another row shows the same label, it adds the short id to both. A subagent row shows its name, and takes no part in this.
func labelOf(m agents.Model, a agents.Agent, st screen.Style) string {
	if a.Sub {
		if draws(st, a.Name) {
			return a.Name
		}
		return "subagent"
	}
	l := baseLabel(a, st)
	for _, r := range m.Rows {
		if !r.Agent.Sub && r.Agent.Window != a.Window && baseLabel(r.Agent, st) == l {
			return l + " " + a.ShortID()
		}
	}
	return l
}

// baseLabel is the first of the label, the folder and the short id of a that shows ink in st.
func baseLabel(a agents.Agent, st screen.Style) string {
	for _, s := range []string{a.Label(), a.Folder()} {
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
	return coarse(now.Sub(time.Unix(0, a.StateAt)))
}

// stateText fits s in w px. When it does not fit, a trailing " (...)" goes first, then "limit ", then "until ".
func stateText(st screen.Style, s string, w int) string {
	if textWidth(st, s) > w && strings.HasSuffix(s, ")") {
		if i := strings.LastIndex(s, " ("); i > 0 {
			s = s[:i]
		}
	}
	if rest, ok := strings.CutPrefix(s, "limit until "); ok && textWidth(st, s) > w {
		return firstFit(st, w, "until "+rest, rest)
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
		n := fmt.Sprintf("%d of %d", m.Counts[agents.Working], m.Active)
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
	if label, rest = instance(m, now); barWidth(label, rest) <= w {
		return label, rest
	}
	return "", Fit(titleBarText, Updated(now), w)
}

// Updated gives the "updated" text of the agent title bar: always with the weekday, so a board that stays on the panel
// after a sleep shows its age.
func Updated(now time.Time) string { return "updated " + now.Format("Mon 15:04") }

// eventTime gives the time of the last event: "15:04" on the day of now, "Mon 15:04" in the last 6 days, else "2 Jan".
func eventTime(at, now time.Time) string {
	at = at.In(now.Location())
	switch y, m, d := at.Date(); {
	case y == now.Year() && m == now.Month() && d == now.Day():
		return at.Format("15:04")
	case now.Sub(at) < 6*24*time.Hour:
		return at.Format("Mon 15:04")
	}
	return at.Format("2 Jan")
}

// instance is the title bar text in two parts: the label of the last event, and the rest with the paint time.
// They draw apart, so a right-to-left label does not reorder the rest.
func instance(m agents.Model, now time.Time) (label, rest string) {
	updated := Updated(now)
	if m.Last == nil {
		return "", updated
	}
	at := eventTime(time.Unix(0, m.Last.StateAt), now)
	return labelOf(m, *m.Last, titleBarText), fmt.Sprintf(" %s %s  |  %s", agents.BoardWord(*m.Last), at, updated)
}

// rowGeom holds the sizes of a row: the regular board and the compact one. moreX and moreSt place the "N more
// agents" line.
type rowGeom struct {
	icon, iconDy, pitch, indent, minName, gap, moreX int
	text, bold, moreSt                               screen.Style
}

// The row sizes: regular for the full board, tiny for the compact board.
var (
	regular = rowGeom{20, 0, 36, 34, 70, 10, 34, titleBase, bold21, screen.TitleBase}
	tiny    = rowGeom{14, 1, 20, 8, 40, 5, 20, text16, titleBarText, titleBarText}
	// text16 is the regular TRMNL16 at its design size: the compact row font.
	text16 = withFallback(screen.Style{Font: screen.TRMNL16, Size: 16, LineHeight: 16}, 12, 16)
)

// Compact reports whether c is a strip or a tiny panel, which gets the compact layout: under 200 px high or under
// 320 px wide.
func Compact(c *screen.Canvas) bool { return c.Bounds().Dy() < 200 || c.Bounds().Dx() < 320 }

// paintCompact paints the board for a small panel: a short title bar, one short top line and the rows. No tiles.
// It gives the page count.
func paintCompact(c *screen.Canvas, m agents.Model, now time.Time) int {
	c.Fill(c.Bounds(), screen.White, 0)
	bar, lay := cell(c.Bounds())
	pages := PaintRows(c, lay, m, now)
	title := pageTitle(m.Page, pages)
	room := compactBar.room(bar, title, agents.Working)
	label, rest := barText(m, now, room)
	if barWidth("updated Mon 00:00") > room { // drop the word, then the day
		rest = now.Format("Mon 15:04")
		if barWidth(rest) > room {
			rest = now.Format("15:04")
		}
	}
	drawBar(c, bar, compactBar, title, agents.Working, label, rest)
	return pages
}

// PaintRows paints page m.Page of the compact board in lay with no title bar: one short top line and the agent
// rows. It gives the page count. A mashup quadrant uses it.
func PaintRows(c *screen.Canvas, lay image.Rectangle, m agents.Model, now time.Time) int {
	y := lay.Min.Y
	line, slots := compactPlan(lay, len(m.Rows))
	if line {
		drawText(c, lay.Min.X+2, y+1, titleBarText, compactLine(m, lay.Dx()-2))
		y += 20
	}
	return paintList(c, lay, m, y, slots, now, tiny)
}

// paintList paints the rows of page m.Page in slots row slots from line top y, with "N more agents" in the last
// slot. It gives the page count.
func paintList(c *screen.Canvas, lay image.Rectangle, m agents.Model, y, slots int, now time.Time, g rowGeom) int {
	shown, more, pages := agents.Page(m.Rows, slots, m.Page)
	for i, r := range shown {
		row(c, lay, m, r, y+g.pitch*i, now, g)
	}
	if more > 0 {
		c.Text(lay.Min.X+g.moreX, y+g.pitch*len(shown), g.moreSt, moreText(g.moreSt, more, lay.Dx()-g.moreX))
	}
	return pages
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
		lines = append(lines, fmt.Sprintf("%d %s you, %d of %d working", n, verb, m.Counts[agents.Working], m.Active), fmt.Sprintf("%d %s you", n, verb))
	}
	return firstFit(titleBarText, w, append(lines, topLine(m, w))...)
}
