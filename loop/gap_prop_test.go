package loop

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/display"
	"pgregory.net/rapid"
)

// Class: sends that come too close or not at all (see docs/bug-classes.md).
// Rule: for any timeline of agent changes, focus-only triggers and link losses, a retry in a round of 3 tries comes at
// least 10 s after the failed try, any other try at least 30 s after the try before it, and a change on a working
// link reaches the display within 45 s.

// tryRec is one send try: when it started and ended, and its error.
type tryRec struct {
	start, end time.Time
	err        error
}

// recDisplay is the fake display that records each send try.
type recDisplay struct {
	*fakeDisplay
	mu    *sync.Mutex
	tries *[]tryRec
}

func (d recDisplay) Send(ctx context.Context, f display.Frame, o display.SendOptions) (display.Sent, error) {
	start := time.Now()
	s, err := d.fakeDisplay.Send(ctx, f, o)
	d.mu.Lock()
	*d.tries = append(*d.tries, tryRec{start, time.Now(), err})
	d.mu.Unlock()
	return s, err
}

// gapEvent is one step of a timeline: a wait, then an event.
type gapEvent struct {
	after time.Duration
	kind  string // add, focus, lose or work
}

func TestSendGapProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		// rapid draws outside the bubble: synctest refuses its deadline check
		var evs []gapEvent
		for range rapid.IntRange(1, 15).Draw(rt, "events") {
			evs = append(evs, gapEvent{time.Duration(rapid.IntRange(1, 40).Draw(rt, "after s")) * time.Second,
				rapid.SampledFrom([]string{"add", "focus", "lose", "work"}).Draw(rt, "event")})
		}
		var bad string
		synctest.Test(t, func(t *testing.T) { bad = gapRun(t, evs) })
		if bad != "" {
			rt.Fatal(bad)
		}
	})
}

// gapRun plays evs on Run with a recording display and gives the first broken rule, or "".
func gapRun(t *testing.T, evs []gapEvent) string {
	// Step 1: start Run with the recording display.
	r := newRig(t)
	r.d.size = display.Size{Width: 296, Height: 128} // a small panel paints fast; the rule does not depend on the size
	var mu sync.Mutex
	var tries []tryRec
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, r.cfg, r.tu.List, nil, r.trig, recDisplay{r.d, &mu, &tries}, log.New(r.log, "", 0), nil)
	}()
	defer func() { cancel(); <-done }()
	synctest.Wait()
	setErr := func(err error) { r.d.mu.Lock(); r.d.err = err; r.d.mu.Unlock() }
	// Step 2: the timeline.
	elapsed := time.Duration(0)
	for i, e := range evs {
		elapsed += e.after
		r.at(elapsed)
		switch e.kind {
		case "add":
			r.tu.add(ag(fmt.Sprintf("n%d", i), "working", 0))
		case "focus":
			r.tu.edit(func(l []agents.Agent) []agents.Agent { l[0].Focused = !l[0].Focused; return l })
		case "lose":
			setErr(errors.New("the link is lost"))
		case "work":
			setErr(nil)
		}
		r.fire()
	}
	// Step 3: a last change on a working link.
	setErr(nil)
	elapsed += 30 * time.Second
	r.at(elapsed)
	r.tu.add(ag("last", "working", 0))
	r.fire()
	last := time.Now()
	r.at(elapsed + 45*time.Second)
	mu.Lock()
	defer mu.Unlock()
	// Step 4: check the gaps and the last change.
	fails := 0 // failed tries in the round of the try before
	for k, tr := range tries {
		if k > 0 {
			p := tries[k-1]
			want := 30 * time.Second
			if p.err != nil && fails < 3 {
				want = 10 * time.Second
			}
			if gap := tr.start.Sub(p.end); gap < want {
				return fmt.Sprintf("try %d at %v: %v after the try before (error %v), want %v", k, tr.start.Sub(r.d.t0), gap, p.err, want)
			}
		}
		if fails = fails%3 + 1; tr.err == nil {
			fails = 0
		}
	}
	if n := len(tries); n == 0 || tries[n-1].err != nil || tries[n-1].start.Before(last) {
		return fmt.Sprintf("the last change at %v did not reach the display: %d tries", last.Sub(r.d.t0), n)
	}
	return ""
}
