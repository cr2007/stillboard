package loop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"pgregory.net/rapid"
)

// A frame waits for a sleeping panel with no failed try, and goes within 1 s of the wake.
func TestSleepFrameWaits(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.asleep = true
		r.hooked()
		r.run(t)
		r.at(10 * time.Minute)
		if s := r.last(t); s.Err != "Waits for the panel to wake." || s.Link != "idle" || s.Busy != "" {
			t.Fatalf("status %+v", s)
		}
		log := r.log.String()
		if strings.Contains(log, "send failed") || strings.Count(log, "send waits for the panel to wake") != 1 {
			t.Fatalf("log:\n%s", log)
		}
		r.at(10*time.Minute + 500*time.Millisecond)
		r.d.setAsleep(false)
		r.at(10*time.Minute + time.Second)
		r.wantTimes(t, 10*time.Minute+time.Second)
		if s := r.last(t); s.Err != "" || s.Link != "connected" {
			t.Fatalf("status after the wake %+v", s)
		}
	})
}

// A sleep and a wake with no change give no send, no try and no new status.
func TestSleepWakeNoChange(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)}
		r.hooked()
		r.run(t)
		r.at(time.Minute)
		statuses := len(r.statuses())
		r.d.setAsleep(true)
		r.at(5 * time.Minute)
		r.d.setAsleep(false)
		r.at(time.Hour)
		if len(r.sends()) != 1 || r.d.refused != 0 || len(r.statuses()) != statuses {
			t.Fatalf("%d sends, %d refused, %d new statuses", len(r.sends()), r.d.refused, len(r.statuses())-statuses)
		}
	})
}

// A full refresh, a forced send of the same frame and a chirp all survive the wait, and only once. A full refresh
// also survives a send command after or before it.
func TestSleepKeepsForce(t *testing.T) {
	t.Parallel()
	for _, do := range [][]string{{"full"}, {"send"}, {"full", "send"}, {"send", "full"}} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)}
			r.hooked()
			r.run(t)
			r.at(time.Minute)
			r.d.setAsleep(true)
			for _, d := range do {
				r.do(Command{Do: d})
			}
			r.at(5 * time.Minute)
			r.d.setAsleep(false)
			r.at(5*time.Minute + 2*time.Second)
			s := r.sends()
			if len(s) != 2 || s[1].o.Full != slices.Contains(do, "full") {
				t.Fatalf("%v: sends %+v", do, s)
			}
			r.d.setAsleep(true)
			r.at(6 * time.Minute)
			r.d.setAsleep(false)
			r.at(time.Hour)
			if len(r.sends()) != 2 {
				t.Fatalf("%v: the force stays after its send: %+v", do, r.sends())
			}
		})
	}
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(time.Minute)
		r.d.setAsleep(true)
		r.tu.add(ag("b", "needs_input", time.Minute))
		r.fire()
		r.at(3 * time.Minute)
		r.d.setAsleep(false)
		r.at(3*time.Minute + time.Second)
		if s := r.sends(); len(s) != 2 || !s[1].o.Chirp {
			t.Fatalf("sends %+v, want the overlay with its chirp", s)
		}
	})
}

// Only the wake runs a pass from the 1 s poll: a frame that waits for a sleeping panel costs no extra list reads.
func TestSleepWaitReadsNoMore(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.d.setAsleep(true)
		r.tu.add(ag("b", "needs_input", time.Minute))
		r.fire()
		r.at(10 * time.Minute)
		r.tu.mu.Lock()
		defer r.tu.mu.Unlock()
		if r.tu.reads > 20 { // one each 60 s, and the start, the event and the hold
			t.Fatalf("%d list reads in 10 min", r.tu.reads)
		}
	})
}

// A spent retry round with a panel that is awake costs no list reads each second, and a wake does not start it again.
func TestSleepSpentRound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.err = errors.New("the link is lost")
		r.run(t)
		r.at(2 * time.Minute)
		r.d.setAsleep(true)
		r.at(3 * time.Minute)
		r.d.setAsleep(false)
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 10*time.Second, 20*time.Second)
		r.tu.mu.Lock()
		defer r.tu.mu.Unlock()
		if r.tu.reads > 10 { // one each 60 s, the start and the retries
			t.Fatalf("%d list reads in 4 min", r.tu.reads)
		}
	})
}

// A chirp command on a sleeping panel says so, and does not change the link state.
func TestSleepCommand(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.hooked()
		r.run(t)
		r.d.setAsleep(true)
		from := len(r.statuses())
		r.do(Command{Do: "chirp"})
		for _, s := range r.statuses()[from:] {
			if s.Link != "connected" {
				t.Fatalf("link %q", s.Link)
			}
		}
		if s := r.last(t); s.Err != waitsForWake || s.Detail != "" || s.Busy != "" {
			t.Fatalf("status %+v", s)
		}
		idle := newRig(t)
		idle.d.asleep = true
		idle.hooked()
		idle.run(t)
		idle.do(Command{Do: "chirp"})
		if s := idle.last(t); s.Link != "idle" {
			t.Fatalf("link %q, want idle: no try ran", s.Link)
		}
	})
}

// A failed try before the sleep keeps its count: the sleep adds no try.
func TestSleepCountsNoTry(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.err = errors.New("the link is lost")
		r.run(t)
		r.d.setAsleep(true)
		r.at(4 * time.Minute)
		r.d.mu.Lock()
		r.d.asleep, r.d.err = false, nil
		r.d.mu.Unlock()
		r.at(4*time.Minute + time.Second)
		r.wantTimes(t, 0, 4*time.Minute+time.Second)
		if log := r.log.String(); strings.Count(log, "send failed") != 1 {
			t.Fatalf("log:\n%s", log)
		}
	})
}

// A quit while the panel sleeps sends no stop frame, logs it and returns at once with no error.
func TestSleepQuit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.d.setAsleep(true)
		from := time.Now()
		if err := r.stop(); err != nil || time.Since(from) != 0 {
			t.Fatalf("stop = %v after %v", err, time.Since(from))
		}
		if len(r.sends()) != 1 || r.d.refused != 1 || r.d.closed != 1 {
			t.Fatalf("%d sends, %d refused, %d closes", len(r.sends()), r.d.refused, r.d.closed)
		}
		if log := r.log.String(); !strings.Contains(log, "panel asleep: stop frame not sent") || strings.Contains(log, "stop frame failed") {
			t.Fatalf("log:\n%s", log)
		}
	})
}

// The crash watchdog gets the sleep error, so it tries no more.
func TestSendStopAsleep(t *testing.T) {
	t.Parallel()
	d := &fakeDisplay{t0: time.Now(), size: display.DefaultSize, asleep: true}
	var b bytes.Buffer
	err := SendStop(context.Background(), d, config.Default(), time.Now(), log.New(&b, "", 0))
	if !errors.Is(err, display.ErrAsleep) || b.String() != "panel asleep: stop frame not sent\n" {
		t.Fatalf("SendStop = %v, log %q", err, b.String())
	}
}

// Held mode with a sleeping panel gets one warning; per_update and a panel that does not sleep get none.
func TestSleepHeldWarning(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		mode  string
		sleep time.Duration
		want  int
	}{{"held", time.Minute, 1}, {"held", 0, 0}, {"per_update", time.Minute, 0}} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.writeCfg(t, `{"display":{"mode":"`+c.mode+`"}}`)
			r.d.sleep = c.sleep
			r.run(t)
			r.at(20 * time.Minute)
			if got := strings.Count(r.log.String(), "held mode keeps the panel awake"); got != c.want {
				t.Errorf("%s, sleep %v: %d warnings, want %d", c.mode, c.sleep, got, c.want)
			}
		})
	}
}

// The held warning also comes when the first connect of a run finds that the panel sleeps.
func TestSleepHeldWarningLater(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.writeCfg(t, `{"display":{"mode":"held"}}`)
		r.run(t)
		r.d.mu.Lock()
		r.d.sleep = time.Minute
		r.d.mu.Unlock()
		r.at(20 * time.Minute)
		if got := strings.Count(r.log.String(), "held mode keeps the panel awake"); got != 1 {
			t.Fatalf("%d warnings, want 1", got)
		}
	})
}

// A try that fails and then succeeds ends as a first try that succeeds: the same frame and status, and the next
// urgent change goes with no more wait.
func TestRetrySuccessIsFirstTrySuccess(t *testing.T) {
	t.Parallel()
	var states [2]Status
	for i, fail := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)}
			if fail {
				r.d.err = errors.New("the link is lost")
			}
			r.hooked()
			r.run(t)
			r.d.mu.Lock()
			r.d.err = nil
			r.d.mu.Unlock()
			r.at(time.Minute)
			states[i] = r.last(t)
			r.tu.add(ag("b", "needs_input", time.Minute))
			r.fire()
			if s := r.sends(); s[len(s)-1].at != time.Minute {
				t.Errorf("fail %v: the next urgent change went at %v", fail, s[len(s)-1].at)
			}
		})
	}
	a, b := states[0], states[1]
	if a.Link != b.Link || a.Err != b.Err || a.Busy != b.Busy || !bytes.Equal(a.Frame.Pix, b.Frame.Pix) {
		t.Errorf("status %+v and %+v", a, b)
	}
}

// sleepOp is one step of a random run with a sleeping panel.
type sleepOp struct {
	do, state string
	secs      int
}

// Over random sleeps, wakes, agent changes and full commands: a sleeping panel costs no try, a full command is not
// lost, and after a wake the panel shows the last change. rapid draws the script, a synctest bubble runs it.
func TestSleepProp(t *testing.T) {
	t.Parallel()
	runs, class := 0, map[string]int{}
	cfg := t.TempDir() + "/config.json"
	ops := rapid.Custom(func(rt *rapid.T) sleepOp {
		return sleepOp{do: rapid.SampledFrom([]string{"sleep", "sleep", "wake", "wake", "change", "change", "full", "wait"}).Draw(rt, "do"),
			state: rapid.SampledFrom([]string{"idle", "done", "working", "needs_input"}).Draw(rt, "state"),
			secs:  rapid.IntRange(1, 90).Draw(rt, "secs")}
	})
	rapid.Check(t, func(rt *rapid.T) {
		script := rapid.SliceOfN(ops, 12, 30).Draw(rt, "script")
		seen, fault := map[string]bool{}, ""
		synctest.Test(t, func(t *testing.T) { fault = sleepRun(t, cfg, script, seen) })
		if fault != "" {
			rt.Fatal(fault)
		}
		runs++
		for k := range seen {
			class[k]++
		}
	})
	for _, k := range []string{"wake with a waiting frame", "full while asleep"} {
		if class[k] < runs/5 {
			t.Errorf("class %q in %d of %d runs, want 1 of 5", k, class[k], runs)
		}
	}
	t.Logf("%d runs, classes %v", runs, class)
}

// sleepRun does script on a new loop and gives the first broken rule, or "". It puts the classes of the run in seen.
func sleepRun(t *testing.T, cfg string, script []sleepOp, seen map[string]bool) string {
	r := &rig{d: &fakeDisplay{t0: time.Now(), size: walkSizes[1]},
		tu: &fakeTuios{list: []agents.Agent{ag("a", "idle", time.Minute)}}, trig: make(chan struct{}, 1),
		log: &logBuf{}, cfg: &config.File{Path: cfg}}
	r.hooked()
	r.run(t)
	defer r.stop()
	asked, fault := -1, "" // asked: the sends before the first full command that no send followed yet
	asleep := false
	full := func() {
		if s := r.sends(); asked >= 0 && len(s) > asked {
			if !s[asked].o.Full {
				fault = fmt.Sprintf("the full refresh is lost: %+v after %d", s, asked)
			}
			asked = -1
		}
	}
	for _, op := range script {
		switch op.do {
		case "sleep":
			r.d.setAsleep(true)
			asleep = true
		case "wake":
			r.d.setAsleep(false)
			asleep = false
			before := len(r.sends())
			time.Sleep(time.Second)
			synctest.Wait()
			if len(r.sends()) > before {
				seen["wake with a waiting frame"] = true
			}
		case "change":
			r.tu.edit(func([]agents.Agent) []agents.Agent { return []agents.Agent{ag("a", op.state, time.Minute)} })
			r.fire()
		case "full":
			full()
			if asked < 0 {
				asked = len(r.sends())
			}
			if asleep {
				seen["full while asleep"] = true
			}
			r.do(Command{Do: "full"})
		case "wait":
			time.Sleep(time.Duration(op.secs) * time.Second)
			synctest.Wait()
		}
		full()
	}
	r.d.setAsleep(false)
	time.Sleep(2 * time.Minute)
	synctest.Wait()
	full()
	before := len(r.sends())
	r.fire() // a pass: the panel must show the current board already
	switch log := r.log.String(); {
	case fault != "":
		return fault
	case asked >= 0:
		return "a full command gave no send"
	case strings.Contains(log, "send failed"):
		return "a sleeping panel cost a try:\n" + log
	case len(r.sends()) != before:
		return "the last change was not on the panel"
	}
	return ""
}

// A sleeping panel that stays silent shows "not_found", also when no try ran yet; a wake clears it.
func TestSleepSilentStatus(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.asleep = true
		r.hooked()
		d := &silentDisplay{fakeDisplay: r.d}
		r.start(t, nil, d)
		r.at(time.Minute)
		d.silent.Store(true)
		r.at(time.Minute + 2*time.Second)
		if s := r.last(t); s.Link != "not_found" {
			t.Fatalf("status %+v", s)
		}
		from := len(r.statuses())
		r.do(Command{Do: "chirp"}) // the panel sleeps: the not found message stays
		r.do(Command{Do: "send"})
		for _, s := range r.statuses()[from:] {
			if s.Link != "not_found" || s.Err != display.Plain(ble.ErrNotFound) || s.Detail != ble.ErrNotFound.Error() {
				t.Fatalf("status %+v", s)
			}
		}
		d.silent.Store(false)
		r.d.setAsleep(false)
		r.at(time.Minute + 4*time.Second)
		if s := r.last(t); s.Link != "connected" || s.Err != "" {
			t.Fatalf("status after the wake %+v", s)
		}
	})
}

// A command on a silent sleeping panel is no try: the panel is still connected once its adverts are back.
func TestSleepSilentChirp(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.hooked()
		d := &silentDisplay{fakeDisplay: r.d}
		r.start(t, nil, d)
		r.d.setAsleep(true)
		d.silent.Store(true)
		r.at(2 * time.Second)
		r.do(Command{Do: "chirp"})
		d.silent.Store(false)
		r.d.setAsleep(false)
		r.at(4 * time.Second)
		if s := r.last(t); s.Link != "connected" || s.Err != "" {
			t.Fatalf("status after the wake %+v", s)
		}
	})
}

// silentDisplay is a fakeDisplay whose Poll gives ErrNotFound while silent.
type silentDisplay struct {
	*fakeDisplay
	silent atomic.Bool
}

func (d *silentDisplay) Poll() error {
	if d.silent.Load() {
		return ble.ErrNotFound
	}
	return nil
}

// The panel can fall asleep between an ErrSize and the resend. The frame waits with no failed try and goes in full,
// also when the board went back to the last sent frame and the new size paints the same canvas.
func TestSleepAfterErrSize(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)}
		before := r.tu.list[0]
		r.run(t)
		r.at(time.Minute)
		r.d.mu.Lock()
		turned := r.d.size
		turned.Rotation = 180
		r.d.nap = &turned
		r.d.mu.Unlock()
		r.tu.edit(func([]agents.Agent) []agents.Agent { return []agents.Agent{ag("a", "done", 0)} })
		r.fire()
		r.tu.edit(func([]agents.Agent) []agents.Agent { return []agents.Agent{before} })
		r.fire()
		r.at(5 * time.Minute)
		r.d.setAsleep(false)
		r.at(5*time.Minute + 2*time.Second)
		if s := r.sends(); len(s) != 2 || !s[1].o.Full {
			t.Fatalf("sends %+v, want the frame at the new size in full", s)
		}
		if log := r.log.String(); strings.Contains(log, "send failed") {
			t.Fatalf("log:\n%s", log)
		}
	})
}
