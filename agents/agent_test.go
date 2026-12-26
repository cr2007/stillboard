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
		if got := StateWord(c.a, time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)); got != c.want {
			t.Errorf("StateWord(%+v) = %q, want %q", c.a, got, c.want)
		}
	}
}

// A reset on another date of the paint zone shows its day, so it does not read as today.
func TestStateWordOtherDay(t *testing.T) {
	now := time.Date(2026, 12, 7, 23, 0, 0, 0, time.FixedZone("", 2*3600))
	for resets, want := range map[string]string{
		"2026-12-07T21:30:00Z": "limit until 23:30",
		"2026-12-07T22:30:00Z": "limit until Tue 00:30", // the same date in UTC
		"2026-12-10T08:00:00Z": "limit until Thu 10:00",
	} {
		if got := StateWord(Agent{State: "limit_reached", LimitResets: resets}, now); got != want {
			t.Errorf("%s: %q, want %q", resets, got, want)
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

// A label is the name, else the folder, else the short id.
func TestLabel(t *testing.T) {
	for want, a := range map[string]Agent{
		"claude":   {Window: "6df48c29-a41b", Name: "claude", Cwd: "/work/x"},
		"x":        {Window: "6df48c29-a41b", Cwd: "/work/x"},
		"6df48c29": {Window: "6df48c29-a41b"},
	} {
		if got := a.Label(); got != want {
			t.Errorf("Label(%+v) = %q, want %q", a, got, want)
		}
	}
}
