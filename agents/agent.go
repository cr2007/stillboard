// Package agents holds the tuios agent type and the state words.
package agents

import "time"

// Ref names a window inside a tuios session.
type Ref struct {
	Session string `json:"session"`
	Window  string `json:"window"`
}

// Agent is one tuios window that runs an AI agent.
type Agent struct {
	Window         string `json:"window_id"`
	Name           string `json:"name"`
	State          string `json:"state"`
	StateAt        int64  `json:"agent_state_at"` // Unix nanoseconds
	Cwd            string `json:"cwd"`
	Message        string `json:"message"`
	BlockedBy      string `json:"blocked_by"`
	FinishedUnread bool   `json:"finished_unread"`
	Focused        bool   `json:"focused"`
	LimitResets    string `json:"limit_resets"`
	Subagents      int    `json:"subagents"`
	Root           *Ref   `json:"root"`
}

// Word is the display class of an agent, in sort order.
type Word int

const (
	NeedsYou Word = iota
	Blocked
	Done
	Working
	Idle
)

var words = [...]string{"needs you", "blocked", "done", "working", "idle"}

func (w Word) String() string { return words[w] }

// WordOf maps an agent to its display class.
func WordOf(a Agent) Word {
	switch {
	case a.State == "needs_input", a.State == "errored", a.State == "limit_reached":
		return NeedsYou
	case a.BlockedBy != "":
		return Blocked
	case a.State == "done" && a.FinishedUnread:
		return Done
	case a.State == "working":
		return Working
	}
	return Idle
}

// StateWord gives the short state text for an agent. loc shows limit times.
func StateWord(a Agent, loc *time.Location) string {
	switch a.State {
	case "errored":
		return "error"
	case "limit_reached":
		if a.LimitResets == "" {
			return "limit"
		}
		if t, err := time.Parse(time.RFC3339, a.LimitResets); err == nil {
			return "limit until " + t.In(loc).Format("15:04")
		}
		return "limit until " + a.LimitResets
	}
	return WordOf(a).String()
}
