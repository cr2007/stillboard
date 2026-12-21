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
		{Agent{State: "needs_input", BlockedBy: "approval"}, NeedsYou},
		{Agent{State: "working", BlockedBy: "approval"}, Working},
		{Agent{State: "done", FinishedUnread: true}, Done},
		{Agent{State: "done"}, Idle},
		{Agent{State: "working"}, Working},
		{Agent{State: "idle"}, Idle},
		{Agent{State: "none"}, Idle},
		{Agent{State: "unknown"}, Unknown},
		{Agent{State: "a-new-state"}, Unknown},
	}
	for _, c := range cases {
		if got := WordOf(c.a); got != c.want {
			t.Errorf("WordOf(%+v) = %v, want %v", c.a, got, c.want)
		}
	}
}

func TestStateWord(t *testing.T) {
	cases := []struct {
		a    Agent
		want string
	}{
		{Agent{State: "needs_input"}, "needs you"},
		{Agent{State: "needs_input", BlockedBy: "approval"}, "approval"},
		{Agent{State: "needs_input", BlockedBy: "question"}, "question"},
		{Agent{State: "needs_input", BlockedBy: "other"}, "needs you"},
		{Agent{State: "errored"}, "error"},
		{Agent{State: "limit_reached", LimitResets: "2026-12-07T15:00:00Z"}, "limit until 15:00"},
		{Agent{State: "limit_reached", LimitResets: "in 2h"}, "limit until in 2h"},
		{Agent{State: "limit_reached"}, "limit"},
		{Agent{State: "done", FinishedUnread: true}, "done"},
		{Agent{State: "none"}, "idle"},
		{Agent{State: "unknown"}, "unknown"},
		{Agent{State: "a-new-state"}, "unknown"},
	}
	for _, c := range cases {
		if got := StateWord(c.a, time.UTC); got != c.want {
			t.Errorf("StateWord(%+v) = %q, want %q", c.a, got, c.want)
		}
	}
}

func TestShortID(t *testing.T) {
	if got := (Agent{Window: "6df48c29-a41b-46ad-b4bc-d2025cc1d431"}).ShortID(); got != "6df48c29" {
		t.Errorf("ShortID = %q", got)
	}
	if got := (Agent{Window: "w1"}).ShortID(); got != "w1" {
		t.Errorf("short window: %q", got)
	}
}

func TestFolder(t *testing.T) {
	cases := map[string]string{
		"/work/webshop": "webshop", "/work/webshop/": "webshop", `C:\work\shop`: "shop", `C:\work\shop\`: "shop", "": "", "/": "",
	}
	for in, want := range cases {
		if got := (Agent{Cwd: in}).Folder(); got != want {
			t.Errorf("Folder(%q) = %q, want %q", in, got, want)
		}
	}
}
