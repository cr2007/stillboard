package board

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"pgregory.net/rapid"
)

// Class: text and parts that do not stay in their box (see docs/bug-classes.md).
// Rule: for any panel size and any agents, a paint depends only on its input (not on the old canvas), keeps its ink
// inside the frame margin, and the NEEDS YOU box keeps all its ink inside the box.

// propTexts are names, folders and messages that broke the board before: long, right-to-left, emoji, CJK, ink-free.
var propTexts = []string{"", " ", "claude", "codex", "\u3164", "\u200b", "\U0001F98A", "\U0001F98A fox", "مرحبا بالعالم",
	"数据库迁移", "a-very-long-folder-name-that-does-not-fit-anywhere-on-a-small-panel", "x", "Ünïcödé",
	"approve Bash: rm -rf /tmp/build", "plan: migrate the orders table first", "Which database?\nrun ./migrate --all",
	"C:\\Users\\someone\\My Project\\main.go", "สวัสดี", "שלום", "\U0001F1E6", "/work/app/src routes/page.tsx", "API_KEY=abc123 make"}

var propStates = []string{"needs_input", "errored", "limit_reached", "done", "working", "idle", ""}

// genAgents draws a tuios agent list near now: any states, texts, times, roots and subagents.
func genAgents(t *rapid.T) []agents.Agent {
	n := rapid.IntRange(0, 14).Draw(t, "n")
	text := rapid.SampledFrom(propTexts)
	list := make([]agents.Agent, n)
	for i := range list {
		a := agents.Agent{
			Window:         fmt.Sprintf("%06x%02d-%d", rapid.Uint32Range(0, 0xffffff).Draw(t, "id"), i, i), // tuios ids: unique short ids
			Name:           text.Draw(t, "name"),
			State:          rapid.SampledFrom(propStates).Draw(t, "state"),
			Cwd:            rapid.SampledFrom([]string{"", "/", "/work/x", "/other/x", "C:\\proj\\y", "/home/u/" + text.Draw(t, "dir")}).Draw(t, "cwd"),
			Message:        text.Draw(t, "msg"),
			BlockedBy:      rapid.SampledFrom([]string{"", "approval", "question"}).Draw(t, "blocked"),
			FinishedUnread: rapid.Bool().Draw(t, "unread"),
			Focused:        rapid.Bool().Draw(t, "focused"),
			LimitResets:    rapid.SampledFrom([]string{"", "2026-12-07T15:00:00Z", "soon (5h)"}).Draw(t, "resets"),
			Subagents:      rapid.IntRange(0, 3).Draw(t, "subs"),
		}
		if rapid.Bool().Draw(t, "known") {
			a.StateAt = now.Add(-time.Duration(rapid.IntRange(0, 3000).Draw(t, "min")) * time.Minute).UnixNano()
		}
		for k := range rapid.IntRange(0, 2).Draw(t, "list") {
			a.SubagentList = append(a.SubagentList, agents.Subagent{ID: fmt.Sprint(k), Description: text.Draw(t, "desc"),
				State: rapid.SampledFrom([]string{"running", "done", "failed"}).Draw(t, "sstate"), StartedAt: a.StateAt})
		}
		if i > 0 && rapid.Bool().Draw(t, "child") {
			a.Root = &agents.Ref{Window: list[rapid.IntRange(0, i-1).Draw(t, "root")].Window}
		}
		list[i] = a
	}
	return list
}

// genModel draws an agent model with any page.
func genModel(t *rapid.T) agents.Model {
	m := agents.Build(genAgents(t), now)
	m.Page = rapid.IntRange(0, 3).Draw(t, "page")
	return m
}

// genCanvas draws a panel size from a strip to a large panel, both orientations.
func genCanvas(t *rapid.T) *screen.Canvas {
	return screen.NewSize(rapid.IntRange(100, 1000).Draw(t, "w"), rapid.IntRange(100, 1000).Draw(t, "h"), false)
}

// inkBox gives the smallest rectangle that holds all ink of c in r.
func inkBox(c *screen.Canvas, r image.Rectangle) image.Rectangle {
	var box image.Rectangle
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c.ColorIndexAt(x, y) == 1 {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return box
}

func TestPaintPropClears(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m, clean := genModel(t), genCanvas(t)
		dirty := screen.NewSize(clean.Bounds().Dx(), clean.Bounds().Dy(), false)
		shade(dirty, 0.5)
		mask, buttons := rapid.Bool().Draw(t, "mask"), rapid.Bool().Draw(t, "buttons")
		Frame(clean, m, now, mask, buttons)
		Frame(dirty, m, now, mask, buttons)
		if string(clean.Pix) != string(dirty.Pix) {
			t.Fatalf("%v: the frame keeps ink of the old canvas", clean.Bounds())
		}
	})
}

func TestPaintPropMargin(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m, c := genModel(t), genCanvas(t)
		Paint(c, m, now)
		margin := screen.Gap
		if Compact(c) {
			margin = 3
		}
		// the top margin may hold an accent over a capital at the top line: it is part of the glyph
		in := c.Bounds().Inset(margin)
		in.Min.Y = c.Bounds().Min.Y
		if box := inkBox(c, c.Bounds()); !box.Empty() && !box.In(in) {
			t.Fatalf("%v: ink at %v, outside the %d px margin", c.Bounds(), box, margin)
		}
	})
}

func TestOverlayPropInBox(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		list, c := genAgents(t), genCanvas(t)
		a := agents.Agent{Window: "w", Name: rapid.SampledFrom(propTexts).Draw(t, "name"), State: "needs_input",
			Message: rapid.SampledFrom(propTexts).Draw(t, "msg"), Cwd: "/work/" + rapid.SampledFrom(propTexts).Draw(t, "dir")}
		if rapid.Bool().Draw(t, "known") {
			a.StateAt = now.Add(-time.Duration(rapid.IntRange(0, 6000).Draw(t, "min")) * time.Minute).UnixNano()
		}
		m := agents.Build(append(list, a), now)
		overlayBox(c, a, labelOf(m, a, bold21), rapid.IntRange(0, 120).Draw(t, "more"), now, rapid.Bool().Draw(t, "mask"), rapid.Bool().Draw(t, "buttons"))
		// the box is centred: ink that leaves it makes the margins differ
		b, box := c.Bounds(), inkBox(c, c.Bounds())
		l, r, top, bottom := box.Min.X-b.Min.X, b.Max.X-box.Max.X, box.Min.Y-b.Min.Y, b.Max.Y-box.Max.Y
		if box.Empty() || l < 1 || r < 1 || top < 1 || bottom < 1 || l-r > 1 || r-l > 1 || top-bottom > 1 || bottom-top > 1 {
			t.Fatalf("%v: overlay ink at %v, not a centred box", b, box)
		}
	})
}
