package alert

import (
	"testing"
	"time"

	"github.com/cr2007/stillboard/agents"
	"pgregory.net/rapid"
)

// Class: a chirp that is missed or comes twice (see docs/bug-classes.md).
// Rule: each wait of a pane is decided once, when it first shows in the overlay: it chirps when the rule is on and the
// gap since the last chirp passed. A wait keeps its identity while its start time goes from unknown to known, while the
// pane is focused, and while another pane has the overlay. A new wait after an answer chirps again.

// pane is one tuios pane in the model.
type pane struct {
	waits   bool
	focused bool
	at      int64 // the start of the wait; 0 is unknown
	wait    int   // the id of the wait
	unknown bool  // the wait started with an unknown start
}

func TestChirpProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		names := []string{"X", "Y", "Z"}
		panes := map[string]*pane{"X": {}, "Y": {}, "Z": {}}
		var c Chirps
		decided := map[int]bool{} // the waits that were in the overlay
		ids, stamp := 0, int64(100)
		now, last := t0, time.Time{}
		gap := time.Duration(rapid.SampledFrom([]int{1, 5, 10}).Draw(t, "gap")) * time.Minute
		newWait := func(p *pane, known bool) {
			ids++
			p.waits, p.wait, p.at, p.unknown = true, ids, 0, !known
			if known {
				stamp++
				p.at = stamp
			}
		}
		for range rapid.IntRange(1, 40).Draw(t, "steps") {
			// Step 1: change the panes.
			for _, n := range names {
				p := panes[n]
				switch ev := rapid.IntRange(0, 5).Draw(t, n); {
				case ev == 1 && p.waits: // answered
					p.waits = false
				case ev == 1 && !p.waits:
					newWait(p, rapid.Bool().Draw(t, "known"))
				case ev == 2 && p.waits && p.at == 0: // the same wait, now with a known start
					stamp++
					p.at = stamp
				case ev == 3 && p.waits && !p.unknown:
					// answered and asked again between two frames: only a new start tells. After an unknown start
					// Decide cannot tell it from the known start of the same wait, so that wait ends with a frame.
					newWait(p, true)
				case ev == 4:
					p.focused = !p.focused
				}
			}
			// Step 2: the frame: the open waits and the overlay, one of the panes that wait and are not focused.
			open := map[string]bool{}
			var cand []string
			for _, n := range names {
				if p := panes[n]; p.waits {
					open[n] = true
					if !p.focused {
						cand = append(cand, n)
					}
				}
			}
			var overlay *agents.Agent
			want := false
			r := Rule{On: rapid.IntRange(0, 9).Draw(t, "on") > 0, Gap: gap}
			now = now.Add(time.Duration(rapid.IntRange(0, 12).Draw(t, "min")) * time.Minute)
			if len(cand) > 0 {
				n := rapid.SampledFrom(cand).Draw(t, "overlay")
				p := panes[n]
				overlay = &agents.Agent{Window: n, State: "needs_input", StateAt: p.at}
				if !decided[p.wait] {
					decided[p.wait] = true
					want = r.On && (last.IsZero() || now.Sub(last) >= gap)
				}
			}
			if want {
				last = now
			}
			if got := c.Decide(r, overlay, open, now); got != want {
				t.Fatalf("Decide(%+v, open %v, on %v) at %v = %v, want %v", overlay, open, r.On, now.Sub(t0), got, want)
			}
		}
	})
}
