package alert

import (
	"testing"
	"time"

	"github.com/cr2007/stillboard/agents"
)

var t0 = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

func ag(w string, at int64) *agents.Agent { return &agents.Agent{Window: w, StateAt: at} }

func check(t *testing.T, c *Chirps, r Rule, a *agents.Agent, now time.Time, want bool) {
	t.Helper()
	checkOpen(t, c, r, a, nil, now, want)
}

func checkOpen(t *testing.T, c *Chirps, r Rule, a *agents.Agent, open map[string]bool, now time.Time, want bool) {
	t.Helper()
	if got := c.Decide(r, a, open, now); got != want {
		t.Fatalf("Decide(%v, %v, %v) = %v, want %v", a, open, now, got, want)
	}
}

var on = Rule{On: true, Gap: 5 * time.Minute}

func TestChirpOnce(t *testing.T) {
	var c Chirps
	check(t, &c, on, ag("X", 1), t0, true)
	check(t, &c, on, ag("X", 1), t0.Add(time.Minute), false)
}

func TestChirpGap(t *testing.T) {
	var c Chirps
	check(t, &c, on, ag("X", 1), t0, true)
	check(t, &c, on, ag("Y", 1), t0.Add(2*time.Minute), false)
	check(t, &c, on, ag("Y", 1), t0.Add(6*time.Minute), false)
	check(t, &c, on, ag("Z", 1), t0.Add(6*time.Minute), true)
}

func TestChirpComesBack(t *testing.T) {
	var c Chirps
	check(t, &c, on, ag("X", 1), t0, true)
	check(t, &c, on, ag("X", 2), t0.Add(6*time.Minute), true)
}

func TestChirpOff(t *testing.T) {
	var c Chirps
	check(t, &c, Rule{On: false, Gap: 5 * time.Minute}, ag("X", 1), t0, false)
	check(t, &c, on, ag("X", 1), t0.Add(time.Minute), false)
}

func TestChirpNoOverlay(t *testing.T) {
	var c Chirps
	check(t, &c, on, nil, t0, false)
}

func TestChirpUnknownStart(t *testing.T) {
	var c Chirps
	check(t, &c, on, ag("X", 0), t0, true)
	check(t, &c, on, ag("X", 0), t0.Add(time.Minute), false)
}

func TestChirpUnknownThenKnown(t *testing.T) {
	var c Chirps
	check(t, &c, on, ag("X", 0), t0, true)
	check(t, &c, on, ag("X", 5), t0.Add(6*time.Minute), false)
	check(t, &c, on, ag("X", 5), t0.Add(12*time.Minute), false)
	check(t, &c, on, ag("X", 6), t0.Add(18*time.Minute), true)
}

func TestChirpUnknownAnsweredNewWait(t *testing.T) {
	var c Chirps
	check(t, &c, on, ag("X", 0), t0, true)
	check(t, &c, on, nil, t0.Add(time.Minute), false)
	check(t, &c, on, ag("X", 9), t0.Add(6*time.Minute), true)
}

func TestChirpUnknownThenOtherWindow(t *testing.T) {
	var c Chirps
	check(t, &c, on, ag("X", 0), t0, true)
	check(t, &c, on, ag("Y", 3), t0.Add(6*time.Minute), true)
	check(t, &c, on, ag("X", 9), t0.Add(12*time.Minute), true)
}

func TestChirpKnownAnsweredNewWait(t *testing.T) {
	var c Chirps
	check(t, &c, on, ag("X", 5), t0, true)
	check(t, &c, on, nil, t0.Add(time.Minute), false)
	check(t, &c, on, ag("X", 9), t0.Add(6*time.Minute), true)
}

// A focused pane gives no overlay, but its wait is still open: the same wait does not chirp again.
func TestChirpUnknownFocusedThenLeft(t *testing.T) {
	var c Chirps
	open := map[string]bool{"X": true}
	checkOpen(t, &c, on, ag("X", 0), open, t0, true)
	checkOpen(t, &c, on, nil, open, t0.Add(time.Minute), false)
	checkOpen(t, &c, on, ag("X", 0), open, t0.Add(6*time.Minute), false)
	// the wait is answered, so a new wait chirps
	checkOpen(t, &c, on, nil, nil, t0.Add(7*time.Minute), false)
	checkOpen(t, &c, on, ag("X", 0), open, t0.Add(13*time.Minute), true)
}
