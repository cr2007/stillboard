package app

import (
	"embed"

	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/loop"
)

// trayIcons has the picture of each tray state: tray/STATE.png, black on clear.
//
//go:embed tray/*.png
var trayIcons embed.FS

// trayTips gives the text of each tray state, for the tooltip and the first menu item.
var trayTips = map[string]string{
	"needs":     "stillboard: an AI agent needs you",
	"nodisplay": "stillboard: no display",
	"working":   "stillboard: AI agents work",
	"done":      "stillboard",
}

// trayState chooses the state that the tray shows. Only the loop goroutine uses it.
type trayState struct {
	set   func(state string) // shows a state of [trayTips]
	shown string
	lost  bool // no display: from "not_found" or "failed" to the next "connected", so a try changes nothing
}

// update takes a status of the loop and calls set when the state changes. "needs" comes before "nodisplay": with no
// display, only the tray can call the person.
func (t *trayState) update(ls loop.Status) {
	switch ls.Link {
	case "not_found", "failed":
		t.lost = true
	case "connected":
		t.lost = false
	}
	state := "done"
	switch {
	case ls.Counts[agents.NeedsYou] > 0:
		state = "needs"
	case t.lost:
		state = "nodisplay"
	case ls.Counts[agents.Working] > 0:
		state = "working"
	}
	if state != t.shown {
		t.shown = state
		t.set(state)
	}
}
