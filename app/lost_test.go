package app

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/loop"
)

// TestLostAlarm checks that the service shows one notification for each loss of the display, and closes it when the
// display is found again. It sets lostAfter, so it cannot run in parallel.
func TestLostAlarm(t *testing.T) {
	old := lostAfter
	lostAfter = 20 * time.Millisecond
	t.Cleanup(func() { lostAfter = old })
	var shown, closed atomic.Int32
	s := newService("", nil, display.DefaultSize)
	s.lost = &lostAlarm{show: func() { shown.Add(1) }, close: func() { closed.Add(1) }}
	links := func(states ...string) {
		for _, l := range states {
			s.update(loop.Status{Link: l, BatteryPct: -1})
		}
	}
	waitFor := func(want int32) {
		t.Helper()
		for end := time.Now().Add(2 * time.Second); shown.Load() != want && time.Now().Before(end); {
			time.Sleep(5 * time.Millisecond)
		}
		if got := shown.Load(); got != want {
			t.Fatalf("shown %d times, want %d", got, want)
		}
	}

	// Step 1: the tries of one loss give one notification, and only after lostAfter.
	links("connected", "not_found")
	if shown.Load() != 0 {
		t.Fatal("the notification came before lostAfter")
	}
	links("connecting", "not_found", "failed", "not_found")
	waitFor(1)
	time.Sleep(5 * lostAfter)
	waitFor(1)

	// Step 2: the display is found again: the notification closes once.
	links("connected", "connected")
	if got := closed.Load(); got != 1 {
		t.Fatalf("closed %d times, want 1", got)
	}

	// Step 3: a short loss gives no notification; a new long loss gives a new one.
	links("not_found", "connected")
	time.Sleep(5 * lostAfter)
	waitFor(1)
	links("not_found")
	waitFor(2)
}
