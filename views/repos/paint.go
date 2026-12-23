package repos

import (
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/board"
	"github.com/cr2007/stillboard/icons"
	"github.com/cr2007/stillboard/views"
)

// bold21 is the name style of a failing row; text16 is the row style of the compact layout.
var (
	bold21 = screen.Style{Font: screen.TRMNL21Bold, Size: 21, LineHeight: 21}
	text16 = screen.Style{Font: screen.TRMNL16, Size: 16, LineHeight: 16}
)

// word gives the agent state whose icon shows the CI state.
func (c ci) word() agents.Word {
	switch c {
	case ciFail:
		return agents.NeedsYou
	case ciPass:
		return agents.Done
	case ciRun:
		return agents.Working
	}
	return agents.Idle
}

// String gives the CI word of the wide layout.
func (c ci) String() string {
	return [...]string{"no CI", "passing", "running", "failing"}[c]
}

// age gives whole calendar days: "today", "2d", "3w", "2mo".
func age(pushed, now time.Time) string {
	y, m, d := now.Date()
	py, pm, pd := pushed.In(now.Location()).Date()
	days := int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Sub(time.Date(py, pm, pd, 0, 0, 0, 0, time.UTC)) / (24 * time.Hour))
	switch {
	case days <= 0:
		return "today"
	case days < 14:
		return fmt.Sprintf("%dd", days)
	case days < 63:
		return fmt.Sprintf("%dw", days/7)
	}
	return fmt.Sprintf("%dmo", days/30)
}

// plural gives n with the word one or many: "1 repo", "2 repos".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// count is one icon with its number.
type count struct {
	g icons.Glyph
	n int
}

// counts gives the icons of r with their numbers: the open PRs, then the issues (not on a compact row).
func counts(r repo, short bool) []count {
	var cs []count
	if r.prs > 0 {
		cs = append(cs, count{icons.PullRequest, r.prs})
	}
	if r.issues > 0 && !short {
		cs = append(cs, count{icons.Issue, r.issues})
	}
	return cs
}

// countsWidth gives the width of cs with icons of isz px: icon, 4 px, number, 10 px before the next one.
func countsWidth(st screen.Style, isz int, cs []count) (w int) {
	for i, k := range cs {
		if i > 0 {
			w += 10
		}
		w += isz + 4 + st.Width(fmt.Sprint(k.n))
	}
	return w
}

// drawCounts paints cs from x, with the icons centered on the line of st at y.
func drawCounts(c *screen.Canvas, x, y int, st screen.Style, isz int, cs []count) {
	for i, k := range cs {
		if i > 0 {
			x += 10
		}
		icons.DrawGlyph(c, x, y+(st.LineHeight-isz)/2, isz, k.g)
		n := fmt.Sprint(k.n)
		c.Text(x+isz+4, y, st, n)
		x += isz + 4 + st.Width(n)
	}
}

// topLine gives the summary line (failures first, then runs; capped: the query hid older active repos, so no claim of all) and the sums of the open PRs, issues and stars.
func topLine(rs []repo, capped bool) (line string, prs, issues, stars int) {
	failing, running := 0, 0
	for _, r := range rs {
		switch r.ci {
		case ciFail:
			failing++
		case ciRun:
			running++
		}
		prs += r.prs
		issues += r.issues
		stars += r.stars
	}
	switch {
	case failing > 0:
		line = plural(failing, "repo failing", "repos failing")
	case capped:
		line = fmt.Sprintf("No failures in newest %d", pageSize)
	case len(rs) == 0:
		line = "No active repos"
	default:
		line = "No CI failures"
	}
	if running > 0 && len(rs) > 0 {
		line += ", " + fmt.Sprintf("%d running", running)
	}
	return
}

// Paint draws the view in box: the full layout, or the compact one when [views.Compact] says so.
func (v *View) Paint(c *screen.Canvas, box image.Rectangle, now time.Time) {
	v.mu.Lock()
	rs, have, st, capped := append([]repo(nil), v.repos...), v.have, v.st, v.capped
	v.mu.Unlock()
	switch {
	case st == views.GHMissing:
		notice(c, box, "Install the GitHub CLI (gh)")
	case st == views.GHNoLogin:
		notice(c, box, "Run gh auth login on this machine")
	case have:
		if views.Compact(box) {
			compact(c, box, rs, capped, now)
		} else {
			full(c, box, rs, capped, now)
		}
	}
}

// notice paints one centered line, on two lines when it is too wide.
func notice(c *screen.Canvas, box image.Rectangle, s string) {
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

// compact paints the summary on one line, then a short row per repository: icon, name, open PRs, age.
func compact(c *screen.Canvas, box image.Rectangle, rs []repo, capped bool, now time.Time) {
	// Step 1: paint the summary. The last parts go first when the line is too wide.
	line, prs, _, _ := topLine(rs, capped)
	parts := strings.Split(line, ", ")
	if prs > 0 {
		parts = append(parts, plural(prs, "open PR", "open PRs"))
	}
	for len(parts) > 1 && screen.TitleBarText.Width(strings.Join(parts, ", ")) > box.Dx()-4 {
		parts = parts[:len(parts)-1]
	}
	line = strings.Join(parts, ", ")
	c.Text(box.Min.X+2, box.Min.Y+1, screen.TitleBarText, board.Fit(screen.TitleBarText, line, box.Dx()-4))
	// Step 2: paint the rows that fit.
	y := box.Min.Y + 20
	for _, r := range rs {
		if y+16 > box.Max.Y {
			break
		}
		icons.Draw(c, box.Min.X, y+1, 14, r.ci.word())
		st := text16
		if r.ci == ciFail {
			st = screen.TitleBarText
		}
		a := age(r.pushed, now)
		ax := box.Max.X - st.Width(a)
		c.Text(ax, y, st, a)
		end := ax - 6
		cs := counts(r, true)
		ow := countsWidth(st, 14, cs)
		if ow > 0 && st.Width(r.name) > ax-ow-12-6-box.Min.X-19 { // a whole name matters more than the PR count
			cs, ow = nil, 0
		}
		if ow > 0 {
			ox := ax - 12 - ow
			drawCounts(c, ox, y, st, 14, cs)
			end = ox - 6
		}
		c.Text(box.Min.X+19, y, st, board.Fit(st, r.name, end-box.Min.X-19))
		y += 20
	}
}

// full paints the summary line, three count tiles, and a row per repository.
func full(c *screen.Canvas, box image.Rectangle, rs []repo, capped bool, now time.Time) {
	// Step 1: paint the summary line.
	line, prs, issues, stars := topLine(rs, capped)
	y := box.Min.Y
	vs := screen.ValueBase
	if vs.Width(line) > box.Dx() {
		vs = screen.ValueSmall
	}
	c.Text(box.Min.X, y, vs, line)
	y += vs.LineHeight + 10
	// Step 2: paint the tiles of the open PRs, issues and stars.
	tiles := screen.Columns(image.Rect(box.Min.X, y, box.Max.X, y+58), 3, screen.GapMedium)
	sums := []struct {
		l string
		n int
		g icons.Glyph
	}{{"OPEN PRS", prs, icons.PullRequest}, {"ISSUES", issues, icons.Issue}, {"STARS", stars, icons.Star}}
	if tiles[0].Dx() < 150 {
		sums[0].l = "PRS"
	}
	// A tile is: pad, icon, gap, word ... number, pad. No tile shows its word when one word would meet its number,
	// so the three tiles stay alike.
	const pad, icon, gap = 12, 18, 6
	labels := true
	for i, t := range sums {
		labels = labels && pad+icon+gap+screen.LabelBase.Width(t.l)+8 <= tiles[i].Dx()-pad-screen.ValueSmall.Width(fmt.Sprint(t.n))
	}
	for i, t := range sums {
		r := tiles[i]
		c.StrokeRounded(r, 10)
		n := fmt.Sprint(t.n)
		c.Text(r.Max.X-pad-screen.ValueSmall.Width(n), r.Min.Y+14, screen.ValueSmall, n)
		icons.DrawGlyph(c, r.Min.X+pad, r.Min.Y+(r.Dy()-icon)/2, icon, t.g)
		if labels {
			c.Text(r.Min.X+pad+icon+gap, r.Min.Y+21, screen.LabelBase, t.l)
		}
	}
	// Step 3: paint the rows that fit.
	y += 58 + 16
	narrow := box.Dx() < 600
	// wide: name, language, open, stars, CI word, age. Narrow: name, open, age (the icon shows the CI state).
	langX, openX, starX, ciX := box.Min.X+box.Dx()*37/100, box.Min.X+box.Dx()*50/100, box.Min.X+box.Dx()*69/100, box.Min.X+box.Dx()*80/100
	if narrow {
		openX = box.Min.X + box.Dx()*48/100
	}
	for _, r := range rs {
		if y+30 > box.Max.Y {
			break
		}
		icons.Draw(c, box.Min.X+4, y, 20, r.ci.word())
		st, ls := screen.TitleBase, screen.LabelBase
		if r.ci == ciFail {
			st, ls = bold21, screen.TitleBarText
		}
		a := age(r.pushed, now)
		ax := box.Max.X - st.Width(a)
		c.Text(ax, y, st, a)
		nameEnd, end := openX-10, ax-10
		if narrow && len(counts(r, false)) == 0 {
			nameEnd = end // nothing open: the name takes that room
		}
		if !narrow {
			nameEnd = langX - 10
			c.Text(langX, y+2, screen.LabelBase, board.Fit(screen.LabelBase, r.lang, openX-10-langX))
			if r.stars > 0 {
				drawCounts(c, starX, y+2, screen.LabelBase, 16, []count{{icons.Star, r.stars}})
			}
			c.Text(ciX, y+2, ls, r.ci.String())
			end = starX - 10
		}
		if cs := counts(r, false); countsWidth(st, 18, cs) > end-openX {
			cs = cs[:1] // the PRs go first
			if countsWidth(st, 18, cs) <= end-openX {
				drawCounts(c, openX, y, st, 18, cs)
			}
		} else {
			drawCounts(c, openX, y, st, 18, cs)
		}
		c.Text(box.Min.X+34, y, st, board.Fit(st, r.name, nameEnd-box.Min.X-34))
		c.Divider(box.Min.X, y+29, box.Dx())
		y += 36
	}
}
