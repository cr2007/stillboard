package loop

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/stillboard/agents"
)

// polls gives a Warm for due at each poll from first to last. The polls run at each full second since t0.
func polls(first, last, due time.Duration) (w []fakeWarm) {
	for at := first; at <= last; at += time.Second {
		w = append(w, fakeWarm{at, due})
	}
	return w
}

// wantWarms fails the test when the calls of Warm are not want.
func (r *rig) wantWarms(t *testing.T, want ...[]fakeWarm) {
	t.Helper()
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	if w := slices.Concat(want...); !slices.Equal(r.d.warms, w) {
		t.Fatalf("early connects at %v, want %v\nlog:\n%s", r.d.warms, w, r.log)
	}
}

// A frame that waits for the refresh gap gets an early connect at each poll in the 10 s before it goes, also when more
// changes join it: Warm can find a link that closes before the frame.
func TestWarmBeforeGapEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		for i, at := range []time.Duration{5, 15, 25} {
			r.at(at * time.Second)
			r.tu.add(ag(string(rune('b'+i)), "working", 0))
			r.fire()
		}
		r.at(time.Minute)
		r.wantTimes(t, 0, 30*time.Second)
		first := polls(20*time.Second, 29*time.Second, 30*time.Second)
		r.wantWarms(t, first)
		// the next frame has a new due time
		r.tu.add(ag("x", "working", 0))
		r.fire()
		r.tu.add(ag("y", "working", 0))
		r.fire()
		r.at(2 * time.Minute)
		r.wantTimes(t, 0, 30*time.Second, time.Minute, 90*time.Second)
		r.wantWarms(t, first, polls(80*time.Second, 89*time.Second, 90*time.Second))
	})
}

// An agent that starts to wait gives a frame at once and an early connect in the 10 s before its overlay. A second agent that
// waits while the overlay is open moves nothing at its hold end, so it gets none.
func TestWarmBeforeHoldEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(time.Minute)
		r.tu.add(ag("b", "needs_input", 0))
		r.fire()
		r.at(2 * time.Minute)
		r.wantTimes(t, 0, time.Minute, 80*time.Second)
		overlay := polls(70*time.Second, 79*time.Second, 80*time.Second)
		r.wantWarms(t, overlay)
		r.tu.add(ag("c", "needs_input", 0))
		r.fire()
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, time.Minute, 80*time.Second, 2*time.Minute)
		r.wantWarms(t, overlay)
	})
}

// The overlay opens on a data view too, so its hold end gets the early connect there.
func TestWarmOnDataView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "contributions")
		r.run(t)
		r.at(5 * time.Second)
		r.tu.add(ag("x", "needs_input", 0))
		r.fire()
		r.at(time.Minute)
		r.wantTimes(t, 0, 25*time.Second)
		r.wantWarms(t, polls(15*time.Second, 24*time.Second, 25*time.Second))
	})
}

// The earlier of the two due times counts: the hold ends in the refresh gap, then the frame of the gap end is gone. With
// a gap of 15 s the frame goes first, and the hold is next.
func TestWarmHoldInGap(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(time.Minute)
		r.tu.add(ag("b", "needs_input", 0)) // its frame starts a gap up to 90 s; its hold ends at 80 s
		r.fire()
		r.at(65 * time.Second)
		r.tu.add(ag("c", "working", 0))
		r.fire()
		r.at(3 * time.Minute)
		r.wantTimes(t, 0, time.Minute, 80*time.Second)
		r.wantWarms(t, polls(70*time.Second, 79*time.Second, 80*time.Second))
	})
	synctest.Test(t, func(t *testing.T) {
		const half = 500 * time.Millisecond // no due time comes together with a poll
		r := newRig(t)
		r.writeCfg(t, `{"display":{"refresh_gap_s":15}}`)
		r.run(t)
		r.at(time.Minute + half)
		r.tu.add(ag("b", "needs_input", 0))
		r.fire()
		r.at(65 * time.Second)
		r.tu.add(ag("c", "working", 0))
		r.fire()
		r.at(3 * time.Minute)
		r.wantTimes(t, 0, 60*time.Second+half, 75*time.Second+half, 80*time.Second+half)
		r.wantWarms(t, polls(66*time.Second, 75*time.Second, 75*time.Second+half),
			polls(76*time.Second, 80*time.Second, 80*time.Second+half))
	})
}

// A failed early connect gives one log line and no second try for that due time. It costs no try, changes no status, and the frame goes at its time.
func TestWarmFailure(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.warmErr = errors.New("the display did not answer")
		r.hooked()
		r.run(t)
		r.at(5 * time.Second)
		r.tu.add(ag("b", "working", 0))
		r.fire()
		before := len(r.statuses())
		r.at(29 * time.Second)
		if n := len(r.statuses()) - before; n != 0 {
			t.Fatalf("%d new statuses, the last %+v", n, r.last(t))
		}
		r.fail(errors.New("the link is lost"))
		r.at(time.Minute)
		r.wantTimes(t, 0, 30*time.Second, 40*time.Second, 50*time.Second) // the full round of 3 tries
		r.wantWarms(t, polls(20*time.Second, 20*time.Second, 30*time.Second))
		if r.sends()[1].o.Full {
			t.Error("the frame after a failed early connect goes in full, but the panel still shows the last one")
		}
		if n := strings.Count(r.log.String(), "early connect failed: the display did not answer\n"); n != 1 {
			t.Fatalf("%d log lines, want 1\nlog:\n%s", n, r.log)
		}
	})
}

// No early connect in held mode, after a failed try up to the next good send, or with no frame that waits.
func TestNoWarm(t *testing.T) {
	t.Parallel()
	add := func(r *rig, at time.Duration, state string) {
		r.at(at)
		r.tu.add(ag(at.String(), state, 0))
		r.fire()
	}
	synctest.Test(t, func(t *testing.T) { // held
		r := newRig(t)
		r.writeCfg(t, `{"display":{"mode":"held"}}`)
		r.run(t)
		add(r, 5*time.Second, "working")
		add(r, time.Minute, "needs_input")
		r.at(3 * time.Minute)
		r.wantTimes(t, 0, 30*time.Second, time.Minute, 80*time.Second)
		r.wantWarms(t)
	})
	synctest.Test(t, func(t *testing.T) { // after a failed try
		r := newRig(t)
		r.run(t)
		r.at(time.Minute)
		r.fail(errors.New("the link is lost"))
		add(r, time.Minute, "working")    // the tries at 60, 70 and 80 s fail
		add(r, 90*time.Second, "working") // a new round after the gap, at 110 s
		add(r, 95*time.Second, "needs_input")
		r.at(3 * time.Minute)
		r.wantWarms(t)
		r.fail(nil)
		add(r, 4*time.Minute, "working")
		add(r, 4*time.Minute+5*time.Second, "working")
		r.at(5 * time.Minute)
		r.wantWarms(t, polls(260*time.Second, 269*time.Second, 270*time.Second))
	})
	synctest.Test(t, func(t *testing.T) { // no frame waits: a change that goes back in the gap, then a quiet board
		r := newRig(t)
		r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)}
		r.run(t)
		add(r, 5*time.Second, "working")
		r.at(10 * time.Second)
		r.tu.edit(func(l []agents.Agent) []agents.Agent { return l[:1] })
		r.fire()
		r.at(time.Hour)
		r.wantTimes(t, 0)
		r.wantWarms(t)
	})
}

// polled records the order of the calls of Warm and Poll.
type polled struct {
	*fakeDisplay
	calls []string
}

func (d *polled) Warm(context.Context, time.Time) error {
	d.calls = append(d.calls, "warm")
	return nil
}
func (d *polled) Poll() error { d.calls = append(d.calls, "poll"); return nil }

// With a gap of 10 s, the first poll after a picture comes in the time of the early connect. Warm runs before that Poll,
// which else closes the link that the next frame needs.
func TestWarmBeforePoll(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r, d := newRig(t), &polled{}
		r.writeCfg(t, `{"display":{"refresh_gap_s":10}}`)
		d.fakeDisplay = r.d
		r.start(t, nil, d)
		r.tu.add(ag("b", "working", 0))
		r.fire()
		r.at(2 * time.Second)
		r.stop()
		if want := []string{"warm", "poll", "warm", "poll"}; !slices.Equal(d.calls, want) {
			t.Fatalf("calls %v, want %v", d.calls, want)
		}
	})
}

// pollTimes records the time of each Poll.
type pollTimes struct {
	*fakeDisplay
	at []time.Duration
}

func (d *pollTimes) Poll() error { d.at = append(d.at, time.Since(d.t0)); return nil }

// After an early connect or a send that blocks the loop, the next two polls stay 1 s apart. Two reads of the buttons
// inside [buttons.Debounce] make a real press look like a bounce: the first one can show a press of some seconds ago.
func TestPollsApart(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r, d := newRig(t), &pollTimes{}
		d.fakeDisplay = r.d
		r.d.warmTime, r.d.block = 4950*time.Millisecond, 3950*time.Millisecond
		r.start(t, nil, d)
		r.at(5 * time.Second)
		r.tu.add(ag("b", "working", 0))
		r.fire()
		r.at(time.Minute)
		r.stop()
		if len(r.d.warms) == 0 {
			t.Fatal("no early connect")
		}
		for i := 1; i < len(d.at); i++ {
			if gap := d.at[i] - d.at[i-1]; gap < time.Second {
				t.Errorf("polls at %v and %v, want 1 s or more between them", d.at[i-1], d.at[i])
			}
		}
	})
}

// An urgent change in the gap goes at once, also over the link of an early connect, and at the end of one that runs. An
// early connect that takes longer than the lead delays the frame only up to its end.
func TestWarmUrgent(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name               string
		took, urgent, sent time.Duration
	}{
		{"before it", 0, 15 * time.Second, 15 * time.Second},
		{"after it", 0, 25 * time.Second, 25 * time.Second},
		{"in it", 4 * time.Second, 22 * time.Second, 24 * time.Second},
		{"slow connect", 13 * time.Second, 0, 33 * time.Second},
	} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.d.warmTime = c.took
			r.run(t)
			r.at(5 * time.Second)
			r.tu.add(ag("b", "working", 0))
			r.fire()
			if c.urgent > 0 {
				time.Sleep(time.Until(r.d.t0.Add(c.urgent)))
				r.tu.add(ag("c", "needs_input", time.Minute))
				r.fire()
			}
			r.at(40 * time.Second)
			if got := r.sends(); len(got) != 2 || got[1].at != c.sent {
				t.Fatalf("%s: sends %+v, want the second at %v", c.name, got, c.sent)
			}
		})
	}
}
