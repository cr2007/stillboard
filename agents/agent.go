// Package agents reads and watches the tuios agents and builds the board [Model], with secrets masked.
package agents

import (
	"strings"
	"time"
)

// Ref names a window inside a tuios session.
type Ref struct {
	Window string `json:"window"`
}

// Agent is one tuios window that runs an AI agent.
type Agent struct {
	Session        string     `json:"session"`
	Window         string     `json:"window_id"`
	Name           string     `json:"name"`
	State          string     `json:"state"`          // needs_input, errored, limit_reached, done, working, idle or none
	StateAt        int64      `json:"agent_state_at"` // Unix nanoseconds
	Cwd            string     `json:"cwd"`
	Message        string     `json:"message"`         // needs_input: the question, or the tool call to approve
	BlockedBy      string     `json:"blocked_by"`      // needs_input: approval or question
	FinishedUnread bool       `json:"finished_unread"` // done, and the person has not looked at the pane since
	Focused        bool       `json:"focused"`
	LimitResets    string     `json:"limit_resets"` // limit_reached: the reset time, RFC3339 or free text
	Quiet          bool       `json:"quiet"`        // the lead marked the pane quiet: tuios opens no question for it
	Subagents      int        `json:"subagents"`    // running in-process subagents
	SubagentList   []Subagent `json:"subagent_list"`
	Root           *Ref       `json:"root"` // the lead pane of a child pane; nil or the pane itself for a lead
	Sub            bool       `json:"-"`    // a synthetic row (a subagent, "N subagents", "N more panes"): display only
}

// Subagent is one in-process subagent of an agent pane. The board never shows its tool fields (now, last).
type Subagent struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	State       string `json:"state"`      // running, done, failed or stopped
	StartedAt   int64  `json:"started_at"` // Unix nanoseconds
}

// Word is the display class of an agent, in sort order.
type Word int

// The display classes, most urgent first.
const (
	NeedsYou Word = iota
	Done
	Working
	Unknown // a tuios state that stillboard does not know: it counts as active, but opens no overlay
	Idle
)

var words = [...]string{"needs you", "done", "working", "unknown", "idle"}

// String gives the board text of w, for example "needs you".
func (w Word) String() string { return words[w] }

// WordOf maps an agent to its display class.
func WordOf(a Agent) Word {
	switch {
	case a.State == "needs_input", a.State == "errored", a.State == "limit_reached":
		return NeedsYou
	case a.State == "done" && a.FinishedUnread:
		return Done
	case a.State == "working":
		return Working
	case a.State == "" || a.State == "none" || a.State == "idle" || a.State == "done":
		return Idle
	}
	return Unknown
}

// StateWord gives the short state text for an agent at paint time now. A limit time shows in the zone of now,
// with its day when that is not the date of now.
func StateWord(a Agent, now time.Time) string {
	switch a.State {
	case "needs_input":
		if a.BlockedBy == "approval" || a.BlockedBy == "question" {
			return a.BlockedBy
		}
	case "errored":
		return "error"
	case "limit_reached":
		if a.LimitResets == "" {
			return "limit"
		}
		if t, err := time.Parse(time.RFC3339, a.LimitResets); err == nil {
			t = t.In(now.Location())
			layout := "15:04"
			if t.Format(time.DateOnly) != now.Format(time.DateOnly) {
				layout = "Mon 15:04"
			}
			return "limit until " + t.Format(layout)
		}
		return "limit until " + a.LimitResets
	}
	return WordOf(a).String()
}

// Label is the masked name, else the folder, else the short id. The board adds the short id when two rows share it.
func (a Agent) Label() string {
	switch {
	case a.Name != "":
		return Mask(a.Name)
	case a.Folder() != "":
		return a.Folder()
	}
	return a.ShortID()
}

// Folder gives the last part of the working folder.
func (a Agent) Folder() string {
	cwd := strings.TrimRight(a.Cwd, `/\`)
	return cwd[strings.LastIndexAny(cwd, `/\`)+1:]
}

// ShortID gives the first 8 characters of the window id, as tuios shows pane ids.
func (a Agent) ShortID() string {
	r := []rune(a.Window)
	if len(r) > 8 {
		r = r[:8]
	}
	return string(r)
}
