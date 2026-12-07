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

var bold21 = screen.Style{Font: screen.TRMNL21Bold, Size: 21, LineHeight: 21}

// Paint draws the agent board on c. now.Location() sets the HH:MM zone.
func Paint(c *screen.Canvas, m agents.Model, now time.Time) {
	c.Fill(c.Bounds(), screen.White, 0)
	st := screen.TitleBarText
	// the instance starts 10 px right of "Agents" (at 38) and ends 10 px before the bar edge
	inst := barText(m, now, c.Bounds().Inset(screen.Gap).Dx()-58-st.Width("Agents"))
	if inst == "" {
		inst = " " // FullView paints the title bar only with a title or an instance
	}
	lay := c.FullView("", inst)
	bar := image.Rect(lay.Min.X, lay.Max.Y+10, lay.Max.X, lay.Max.Y+50)
	icons.Draw(c, bar.Min.X+10, bar.Min.Y+10, 20, agents.Working)
	c.StrokedText(bar.Min.X+38, bar.Min.Y+13, st, Fit(st, "Agents", bar.Dx()-48))

	top := lay.Min.Y
	line := topLine(m)
	if ts := topStyle(line, lay.Dx()); lay.Min.Y+ts.LineHeight <= lay.Max.Y {
		c.Text(lay.Min.X, lay.Min.Y, ts, Fit(ts, line, lay.Dx()))
		top = lay.Min.Y + ts.LineHeight + 16
	}
	if tiles := image.Rect(lay.Min.X, lay.Min.Y+52, lay.Max.X, lay.Min.Y+110); tiles.Max.Y <= lay.Max.Y {
		for i, r := range screen.Columns(tiles, 4, screen.GapMedium) {
			tile(c, r, agents.Word(i), m.Counts[i])
		}
		top = tiles.Max.Y + 16
	}

	slots := 0
	for y := top; y+30 <= lay.Max.Y; y += 36 {
		slots++
	}
	shown, more := fitRows(m.Rows, slots)
	for i, r := range shown {
		row(c, lay, r, top+36*i, now)
	}
	if more > 0 {
		c.Text(lay.Min.X+34, top+36*len(shown), screen.TitleBase, Fit(screen.TitleBase, fmt.Sprintf("+%d more", more), lay.Dx()-34))
	}
}

func tile(c *screen.Canvas, r image.Rectangle, w agents.Word, count int) {
	c.StrokeRounded(r, 10)
	if w == agents.NeedsYou {
		c.StrokeRounded(r.Inset(1), 9)
		c.StrokeRounded(r.Inset(2), 8)
	}
	icons.Draw(c, r.Min.X+12, r.Min.Y+17, 24, w)
	n := fmt.Sprint(count)
	nx := r.Max.X - 12 - screen.ValueSmall.Width(n)
	c.Text(nx, r.Min.Y+14, screen.ValueSmall, n)
	if label := strings.ToUpper(w.String()); r.Min.X+44+screen.LabelBase.Width(label) <= nx-10 {
		c.Text(r.Min.X+44, r.Min.Y+21, screen.LabelBase, label)
	}
}

func row(c *screen.Canvas, lay image.Rectangle, r agents.Row, y int, now time.Time) {
	x0 := lay.Min.X + 4
	if r.Child {
		x0 = lay.Min.X + 34
		c.Fill(image.Rect(lay.Min.X+12, y-12, lay.Min.X+14, y+10), screen.Black, 0)
		c.Fill(image.Rect(lay.Min.X+12, y+8, lay.Min.X+28, y+10), screen.Black, 0)
	}
	icons.Draw(c, x0, y, 20, r.Word)
	st := screen.TitleBase
	if r.Word == agents.NeedsYou {
		st = bold21
	}
	stateSt := st
	folderX := lay.Min.X + lay.Dx()*42/100
	stateX := lay.Min.X + lay.Dx()*74/100
	nameEnd := folderX - 10
	if lay.Dx() < 600 {
		stateX = lay.Min.X + lay.Dx()*60/100
		nameEnd = stateX - 10
		stateSt = screen.TitleBase
	} else {
		c.Text(folderX, y+2, screen.LabelBase, Fit(screen.LabelBase, Folder(r.Agent.Cwd), stateX-10-folderX))
	}

	stateEnd := lay.Max.X
	if r.Agent.State != "limit_reached" { // a limit row shows the reset time in place of the age
		age := Coarse(now.Sub(time.Unix(0, r.Agent.StateAt)))
		ageX := lay.Max.X - screen.TitleBase.Width(age)
		c.Text(ageX, y, screen.TitleBase, age)
		stateEnd = ageX - 10
	}
	c.Text(stateX, y, stateSt, Fit(stateSt, agents.StateWord(r.Agent, now.Location()), stateEnd-stateX))

	n := r.More
	if !r.Child {
		n = r.Agent.Subagents
	}
	nx := x0 + 30
	if n > 0 {
		plus := fmt.Sprintf("+%d", n)
		nameEnd -= 10 + screen.LabelBase.Width(plus)
		w := c.Text(nx, y, st, Fit(st, r.Agent.Name, nameEnd-nx))
		c.Text(nx+w+10, y, screen.LabelBase, plus)
	} else {
		c.Text(nx, y, st, Fit(st, r.Agent.Name, nameEnd-nx))
	}
	c.Divider(lay.Min.X, y+29, lay.Dx())
}

// topLine is the line above the tiles.
func topLine(m agents.Model) string {
	if m.Active == 0 {
		return "No agents working"
	}
	noun := "agents"
	if m.Active == 1 {
		noun = "agent"
	}
	return fmt.Sprintf("%d of %d %s working", m.Working, m.Active, noun)
}

// topStyle is ValueBase when s fits in w px, else ValueSmall.
func topStyle(s string, w int) screen.Style {
	if screen.ValueBase.Width(s) <= w {
		return screen.ValueBase
	}
	return screen.ValueSmall
}

// barText is the instance when it fits in w px, else the update time alone, cut to w.
func barText(m agents.Model, now time.Time, w int) string {
	if s := instance(m, now); screen.TitleBarText.Width(s) <= w {
		return s
	}
	return Fit(screen.TitleBarText, "updated "+now.Format("15:04"), w)
}

// instance is the title bar text: the last event, then the paint time.
func instance(m agents.Model, now time.Time) string {
	updated := "updated " + now.Format("15:04")
	if m.Last == nil {
		return updated
	}
	at := time.Unix(0, m.Last.StateAt).In(now.Location()).Format("15:04")
	return fmt.Sprintf("%s %s %s  |  %s", m.Last.Name, agents.WordOf(*m.Last), at, updated)
}

// fitRows picks the rows for slots. When they do not all fit, the last slot is for "+N more".
func fitRows(rows []agents.Row, slots int) (shown []agents.Row, more int) {
	if len(rows) <= slots {
		return rows, 0
	}
	if slots < 1 {
		return nil, 0
	}
	for _, r := range rows[slots-1:] {
		more += 1 + r.More
	}
	return rows[:slots-1], more
}
