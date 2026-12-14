package loop

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/stillboard/agents"
)

// A new wait inside alerts.gap_min (5 min by default) after a chirp gets no chirp; a new wait after the gap does.
func TestChirpGap(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const m, s = time.Minute, time.Second
		r := newRig(t)
		r.run(t)
		wait := func(win string) { r.tu.add(ag(win, "needs_input", 0)); r.fire() }
		answer := func() {
			r.tu.edit(func(l []agents.Agent) []agents.Agent { return l[:1] })
			r.fire()
		}
		r.at(5 * s)
		wait("x") // chirps
		r.at(60 * s)
		answer()
		r.at(2 * m)
		wait("y") // inside the gap of the chirp for x
		r.at(3 * m)
		answer()
		r.at(7 * m)
		wait("z") // after the gap
		r.at(9 * m)
		var chirps []time.Duration
		for _, sd := range r.sends() {
			if sd.o.Chirp {
				chirps = append(chirps, sd.at)
			}
		}
		if len(chirps) != 2 || chirps[0] >= 60*s || chirps[1] < 7*m {
			t.Fatalf("chirps at %v, want one for x and one for z\nlog:\n%s", chirps, r.log)
		}
	})
}
