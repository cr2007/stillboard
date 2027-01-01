package display

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/go-opendisplay/transport/ble"
	"pgregory.net/rapid"
)

// A seeded fake radio (lost, late, cached and fresh adverts, failed connects) against the rules of a sleeping panel:
// a connect only within 5 s of a fresh advert, and ErrNotFound only after max(3 min, 2 x 120 s + 1 min) of silence.
// rapid draws the script and prints the seed of a failure; -rapid.seed replays it. A synctest bubble runs it.
func TestSleepRadioProp(t *testing.T) {
	runs, class := 0, map[string]int{}
	rapid.Check(t, func(rt *rapid.T) {
		script := rapid.SliceOfN(rapid.SampledFrom([]radioOp{
			{do: "fresh"}, {do: "fresh"}, {do: "cached"}, {do: "send"}, {do: "send"}, {do: "send", fail: true}, {do: "poll"},
			{do: "wait", secs: 1}, {do: "wait", secs: 4}, {do: "wait", secs: 5}, {do: "wait", secs: 60}, {do: "wait", secs: 299},
			{do: "wait", secs: 301},
		}), 20, 60).Draw(rt, "script")
		seen, fault := map[string]bool{}, ""
		synctest.Test(t, func(t *testing.T) { fault = radioRun(t, script, seen) })
		if fault != "" {
			rt.Fatal(fault)
		}
		runs++
		for k := range seen {
			class[k]++
		}
	})
	for _, k := range []string{"cached", "refused", "failed connect", "sent", "silent"} {
		if class[k] < runs/5 {
			t.Errorf("class %q in %d of %d runs, want 1 of 5", k, class[k], runs)
		}
	}
	t.Logf("%d runs, classes %v", runs, class)
}

// radioOp is one step of the fake radio.
type radioOp struct {
	do   string
	secs int
	fail bool
}

// radioRun does script on a new link and gives the first broken rule, or "". It puts the classes of the run in seen.
func radioRun(t *testing.T, script []radioOp, seen map[string]bool) string {
	l, d, lockPath := linkNew(t)
	d.cfg, d.found.Address = sleepConfig(t, 1, 120), linkAddr
	fail := false
	dial := l.dial
	l.dial = func(ctx context.Context, f ble.Found) (device, error) {
		if fail {
			d.dials++
			return nil, errors.New("connect failed")
		}
		return dial(ctx, f)
	}
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		return err.Error()
	}
	synctest.Wait()
	heard, fresh := time.Now(), time.Now().Add(-time.Hour)
	for i, op := range script {
		switch op.do {
		case "fresh":
			advertise(d, false)
			heard, fresh = time.Now(), time.Now()
		case "cached":
			advertise(d, true)
			seen["cached"] = true
		case "wait":
			time.Sleep(time.Duration(op.secs) * time.Second)
			synctest.Wait()
		case "send":
			fail = op.fail
			awake, before := time.Since(fresh) < 5*time.Second, d.dials
			_, err := l.Send(t.Context(), linkFrame(), linkPer)
			synctest.Wait()
			switch {
			case !awake:
				seen["refused"] = true
				if !errors.Is(err, ErrAsleep) || d.dials != before {
					return fmt.Sprintf("step %d, asleep: %v, %d dials", i, err, d.dials-before)
				}
			case fail:
				seen["failed connect"] = true
				if err == nil || errors.Is(err, ErrAsleep) {
					return fmt.Sprintf("step %d, failed connect: %v", i, err)
				}
			default:
				seen["sent"] = true
				if err != nil || d.dials != before+1 {
					return fmt.Sprintf("step %d, awake: %v, %d dials", i, err, d.dials-before)
				}
				heard = time.Now()
			}
			linkLockFree(t, lockPath)
		case "poll":
			err := l.Poll()
			synctest.Wait()
			silent := time.Since(heard) > 5*time.Minute
			if silent {
				seen["silent"] = true
			}
			if errors.Is(err, ble.ErrNotFound) != silent || !silent && err != nil {
				return fmt.Sprintf("step %d, Poll after %v of silence = %v", i, time.Since(heard), err)
			}
		}
	}
	return ""
}
