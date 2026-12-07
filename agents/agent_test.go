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
		"done":              {State: "done", FinishedUnread: true},
		"idle":              {State: "none"},
	}
	for want, a := range cases {
		if got := StateWord(a, time.UTC); got != want {
			t.Errorf("StateWord(%+v) = %q, want %q", a, got, want)
		}
	}
}

func TestWordOfIgnoresBlockedBy(t *testing.T) {
	if got := WordOf(Agent{State: "working", BlockedBy: "approval"}); got != Working {
		t.Fatalf("got %v", got)
	}
}

func TestStateWordNeedsInput(t *testing.T) {
	for by, want := range map[string]string{"approval": "approval", "question": "question", "": "needs you"} {
		if got := StateWord(Agent{State: "needs_input", BlockedBy: by}, time.UTC); got != want {
			t.Errorf("blocked_by %q: got %q, want %q", by, got, want)
		}
	}
}

func TestFolderAndShortID(t *testing.T) {
	if got := (Agent{Cwd: "/work/x/"}).Folder(); got != "x" {
		t.Errorf("Folder = %q", got)
	}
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
