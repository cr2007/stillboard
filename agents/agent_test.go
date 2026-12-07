package agents

import (
	"testing"
	"time"
)

func TestWordOf(t *testing.T) {
	cases := []struct {
		a    Agent
		want Word
	}{
		{Agent{State: "needs_input"}, NeedsYou},
		{Agent{State: "errored"}, NeedsYou},
		{Agent{State: "limit_reached"}, NeedsYou},
		{Agent{State: "needs_input", BlockedBy: "w1"}, NeedsYou},
		{Agent{State: "working", BlockedBy: "w1"}, Blocked},
		{Agent{State: "done", FinishedUnread: true}, Done},
		{Agent{State: "done"}, Idle},
		{Agent{State: "working"}, Working},
		{Agent{State: "idle"}, Idle},
		{Agent{State: "none"}, Idle},
		{Agent{State: "unknown"}, Idle},
		{Agent{State: "a-new-state"}, Idle},
	}
	for _, c := range cases {
		if got := WordOf(c.a); got != c.want {
			t.Errorf("WordOf(%+v) = %v, want %v", c.a, got, c.want)
		}
	}
}

func TestStateWord(t *testing.T) {
	cases := map[string]Agent{
		"needs you":         {State: "needs_input"},
		"error":             {State: "errored"},
		"limit until 15:00": {State: "limit_reached", LimitResets: "2026-12-07T15:00:00Z"},
		"limit until in 2h": {State: "limit_reached", LimitResets: "in 2h"},
		"limit":             {State: "limit_reached"},
		"blocked":           {State: "working", BlockedBy: "w1"},
		"done":              {State: "done", FinishedUnread: true},
		"idle":              {State: "none"},
	}
	for want, a := range cases {
		if got := StateWord(a, time.UTC); got != want {
			t.Errorf("StateWord(%+v) = %q, want %q", a, got, want)
		}
	}
}
