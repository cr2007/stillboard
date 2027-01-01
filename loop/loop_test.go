package loop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
)

// fakeSend is one call of fakeDisplay.Send.
type fakeSend struct {
	at   time.Duration // since t0
	o    display.SendOptions
	size image.Point // the Idx bounds
}

// fakeWarm is one call of fakeDisplay.Warm, since t0.
type fakeWarm struct{ at, due time.Duration }

// fakeDisplay records each Send. It can fail every Send, block the first one, or answer the first one with ErrSize.
type fakeDisplay struct {
	mu     sync.Mutex
	t0     time.Time
	size   display.Size
	sends  []fakeSend
	closed int
	err    error         // every Send fails with err
	block  time.Duration // the first Send takes this long
	resize *display.Size // the first Send changes the size to this and returns ErrSize
	chirps int
	deaf   bool // a chirp with a frame fails
	volume []int
	actErr error // Chirp and SetVolume fail with actErr
	chem   int   // the battery chemistry of each good Send

	asleep  bool          // Send, Chirp and SetVolume give ErrAsleep
	nap     *display.Size // the next Send changes the size to this, returns ErrSize and falls asleep
	sleep   time.Duration // SleepTime
	refused int           // Sends that found the panel asleep
	gate    []bool        // each SetSleepGate

	warms    []fakeWarm
	warmTime time.Duration // how long a Warm with no open link takes
	linked   bool          // Warm opened a link, and no Send used it
	rebooted bool          // Rebooted, until a good Send
	warmErr  error         // each Warm fails with it
}

func (d *fakeDisplay) Warm(_ context.Context, due time.Time) error {
	d.mu.Lock()
	d.warms = append(d.warms, fakeWarm{time.Since(d.t0), due.Sub(d.t0)})
	took, err := d.warmTime, d.warmErr
	if d.linked {
		took = 0
	}
	d.linked = err == nil
	d.mu.Unlock()
	time.Sleep(took)
	return err
}

func (d *fakeDisplay) Rebooted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rebooted
}

func (d *fakeDisplay) SetSleepGate(on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gate = append(d.gate, on)
}

func (d *fakeDisplay) Awake() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.asleep
}

func (d *fakeDisplay) SleepTime() time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.sleep
}

// setAsleep puts the panel to sleep or wakes it.
func (d *fakeDisplay) setAsleep(v bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asleep = v
}

func (d *fakeDisplay) Name() string    { return "Board1A2B" }
func (d *fakeDisplay) Address() string { return "AA:BB:CC:DD:EE:FF" }

func (d *fakeDisplay) Chirp(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.asleep {
		return display.ErrAsleep
	}
	d.chirps++
	return d.actErr
}

func (d *fakeDisplay) SetVolume(_ context.Context, v int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.volume = append(d.volume, v)
	return d.actErr
}

func (d *fakeDisplay) Size() display.Size {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.size
}

func (d *fakeDisplay) Send(ctx context.Context, f display.Frame, o display.SendOptions) (display.Sent, error) {
	d.mu.Lock()
	if d.asleep {
		d.refused++
		d.mu.Unlock()
		return display.Sent{}, display.ErrAsleep
	}
	if d.nap != nil {
		d.size, d.nap, d.asleep = *d.nap, nil, true
		d.mu.Unlock()
		return display.Sent{}, display.ErrSize
	}
	first := len(d.sends) == 0
	d.linked = false
	d.sends = append(d.sends, fakeSend{time.Since(d.t0), o, f.Idx.Bounds().Size()})
	block, err, chem := d.block, d.err, d.chem
	if first && d.resize != nil {
		d.size, err = *d.resize, display.ErrSize
	}
	d.mu.Unlock()
	if first {
		time.Sleep(block)
	}
	if err = cmp.Or(ctx.Err(), err); err != nil {
		return display.Sent{}, err
	}
	d.mu.Lock()
	d.rebooted = false
	d.mu.Unlock()
	sent := display.Sent{MV: 3730, Seen: time.Now(), Chemistry: chem}
	if d.deaf && o.Chirp {
		sent.ChirpErr = errors.New("no response in time")
	}
	return sent, nil
}

func (d *fakeDisplay) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed++
	return nil
}

// fakeTuios is the list function. The test changes the list.
type fakeTuios struct {
	mu    sync.Mutex
	list  []agents.Agent
	err   error
	reads int // List calls
}

func (f *fakeTuios) List(context.Context) ([]agents.Agent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return slices.Clone(f.list), f.err
}

func (f *fakeTuios) edit(fn func(list []agents.Agent) []agents.Agent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.list, f.err = fn(f.list), nil
}

// fail makes each later List fail with err.
func (f *fakeTuios) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeTuios) add(a agents.Agent) {
	f.edit(func(l []agents.Agent) []agents.Agent { return append(l, a) })
}

// logBuf is a log output that the test can read while Run writes.
type logBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// ag gives an agent that changed to state age ago.
func ag(win, state string, age time.Duration) agents.Agent {
	return agents.Agent{Window: win, Name: win, State: state, StateAt: time.Now().Add(-age).UnixNano()}
}

type rig struct {
	d      *fakeDisplay
	tu     *fakeTuios
	trig   chan struct{}
	log    *logBuf
	cfg    *config.File
	stop   func() error // cancels Run and gives its error
	cancel func()       // cancels Run only

	hook *Hook // nil unless the test calls hooked
	cmds chan Command
	mu   sync.Mutex
	st   []Status // every status the hook got
}

// newRig gives an 800 x 480 display, one working agent and no config file. Call it at t0.
func newRig(t *testing.T) *rig {
	return &rig{
		d:    &fakeDisplay{t0: time.Now(), size: display.DefaultSize},
		tu:   &fakeTuios{list: []agents.Agent{ag("a", "working", time.Minute)}},
		trig: make(chan struct{}, 1),
		log:  &logBuf{},
		cfg:  &config.File{Path: filepath.Join(t.TempDir(), "config.json")},
	}
}

// run starts Run and lets its first pass end. Run stops at the end of the test.
func (r *rig) run(t *testing.T) { r.start(t, nil, r.d) }

// start starts Run with the focus function focus and the display d, and lets its first pass end. Run stops at the
// end of the test.
func (r *rig) start(t *testing.T, focus func(context.Context, agents.Agent) error, d Display) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, r.cfg, r.tu.List, focus, r.trig, d, log.New(r.log, "", 0), r.hook) }()
	r.stop = sync.OnceValue(func() error { cancel(); return <-done })
	r.cancel = cancel
	t.Cleanup(func() { r.stop() })
	synctest.Wait()
}

// at waits until t0+d and until Run blocks.
func (r *rig) at(d time.Duration) {
	time.Sleep(time.Until(r.d.t0.Add(d)))
	synctest.Wait()
}

// fire sends a trigger as agents.Triggers does and waits until Run blocks.
func (r *rig) fire() {
	select {
	case r.trig <- struct{}{}:
	default:
	}
	synctest.Wait()
}

// writeCfg writes the config file with a fixed mod time, so a same-size write is a test case.
func (r *rig) writeCfg(t *testing.T, s string) {
	t.Helper()
	if err := os.WriteFile(r.cfg.Path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(r.cfg.Path, time.Time{}, time.Unix(1e9, 0)); err != nil {
		t.Fatal(err)
	}
}

// hooked gives Run a hook that records every status. Call it before run.
func (r *rig) hooked() {
	r.cmds = make(chan Command, 4)
	r.hook = &Hook{Commands: r.cmds, Status: func(s Status) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.st = append(r.st, s)
	}}
}

// do gives Run a command and waits until Run blocks.
func (r *rig) do(c Command) {
	r.cmds <- c
	synctest.Wait()
}

func (r *rig) statuses() []Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.st)
}

// last gives the last status.
func (r *rig) last(t *testing.T) Status {
	t.Helper()
	st := r.statuses()
	if len(st) == 0 {
		t.Fatal("no status")
	}
	return st[len(st)-1]
}

// sawBusy reports whether a status had Busy b.
func (r *rig) sawBusy(b string) bool {
	return slices.ContainsFunc(r.statuses(), func(s Status) bool { return s.Busy == b })
}

// fail makes each later Send fail with err; nil: the display works.
func (r *rig) fail(err error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	r.d.err = err
}

func (r *rig) sends() []fakeSend {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	return slices.Clone(r.d.sends)
}

func (r *rig) wantTimes(t *testing.T, want ...time.Duration) {
	t.Helper()
	var got []time.Duration
	for _, s := range r.sends() {
		got = append(got, s.at)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("sends at %v, want %v\nlog:\n%s", got, want, r.log)
	}
}

func (r *rig) sendAt(t *testing.T, at time.Duration) fakeSend {
	t.Helper()
	for _, s := range r.sends() {
		if s.at == at {
			return s
		}
	}
	t.Fatalf("no send at %v; sends %v", at, r.sends())
	return fakeSend{}
}

func noChirp(t *testing.T, r *rig, after time.Duration) {
	t.Helper()
	for _, s := range r.sends() {
		if s.at > after && s.o.Chirp {
			t.Fatalf("chirp at %v", s.at)
		}
	}
}

func TestStartSendsFull(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(4 * time.Minute)
		r.wantTimes(t, 0)
		if s := r.sends()[0]; !s.o.Full || s.o.Mode != "per_update" || s.o.FullAfter != 5 || s.size != image.Pt(800, 480) {
			t.Fatalf("send %+v", s)
		}
		if !strings.Contains(r.log.String(), "sent full frame in 0.0 s") {
			t.Fatalf("log:\n%s", r.log)
		}
	})
}

func TestGapJoins(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(10 * time.Second)
		r.tu.add(ag("b", "working", 0))
		r.fire()
		r.at(20 * time.Second)
		r.tu.add(ag("c", "working", 0))
		r.fire()
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 30*time.Second)
	})
}

func TestNeedsYouSkipsGap(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(5 * time.Second)
		r.tu.add(ag("x", "needs_input", 0))
		r.fire()
		r.at(60 * time.Second)
		r.tu.add(ag("y", "needs_input", 0))
		r.fire()
		r.at(4 * time.Minute)
		if s := r.sendAt(t, 5*time.Second); s.o.Chirp {
			t.Fatalf("chirp at 5s: %+v", s)
		}
		if s := r.sendAt(t, 25*time.Second); !s.o.Full || !s.o.Chirp {
			t.Fatalf("hold wake send %+v, want Full and Chirp", s)
		}
		noChirp(t, r, 25*time.Second)
	})
}

// A chirp that fails with a good frame goes with the next frame, once, and not when the person answered.
func TestFailedChirpGoesAgain(t *testing.T) {
	t.Parallel()
	const m = time.Minute
	for _, answer := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.d.deaf = true
			r.run(t)
			r.at(m)
			r.tu.add(ag("x", "needs_input", m))
			r.fire()
			want := []time.Duration{m, 5 * m} // the agent tick sends the next frame
			if answer {
				r.at(2 * m)
				r.tu.edit(func(l []agents.Agent) []agents.Agent { return l[:1] })
				r.fire()
				want = want[:1]
			}
			r.at(21 * m)
			var got []time.Duration
			for _, s := range r.sends() {
				if s.o.Chirp {
					got = append(got, s.at)
				}
			}
			if !slices.Equal(got, want) || len(r.sends()) < 5 {
				t.Fatalf("answer %v: chirps at %v of %d sends, want %v", answer, got, len(r.sends()), want)
			}
		})
	}
}

func TestAnswerInHold(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(5 * time.Second)
		r.tu.add(ag("x", "needs_input", 0))
		r.fire()
		r.at(15 * time.Second)
		r.tu.edit(func(l []agents.Agent) []agents.Agent { return []agents.Agent{l[0], ag("x", "working", 0)} })
		r.fire()
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 5*time.Second, 35*time.Second)
		noChirp(t, r, -1)
	})
}

func TestAnswerAfterFailedChirp(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(5 * time.Second)
		r.tu.add(ag("x", "needs_input", 0))
		r.fire()
		r.fail(errors.New("the link is lost")) // the overlay frame at the hold wake fails
		r.at(30 * time.Second)
		r.tu.edit(func(l []agents.Agent) []agents.Agent { return []agents.Agent{l[0], ag("x", "working", 0)} })
		r.fail(nil)
		r.fire()
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 5*time.Second, 25*time.Second, 35*time.Second)
		if s := r.sendAt(t, 25*time.Second); !s.o.Chirp {
			t.Fatalf("hold wake send %+v, want Chirp", s)
		}
		noChirp(t, r, 25*time.Second)
	})
}

// An unknown-start wait is answered; a new real wait of the same pane after the chirp gap chirps once.
func TestUnknownStartThenNewWait(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const m, s = time.Minute, time.Second
		r := newRig(t)
		r.run(t)
		r.at(5 * s)
		r.tu.add(agents.Agent{Window: "x", Name: "x", State: "needs_input"}) // StateAt 0, as after a tuios restore
		r.fire()
		r.at(60 * s)
		r.tu.edit(func(l []agents.Agent) []agents.Agent { return []agents.Agent{l[0], ag("x", "working", 0)} })
		r.fire()
		r.at(6 * m)
		r.tu.edit(func(l []agents.Agent) []agents.Agent { return []agents.Agent{l[0], ag("x", "needs_input", 0)} })
		r.fire()
		r.at(7 * m)
		if s := r.sendAt(t, 5*s); !s.o.Chirp {
			t.Fatalf("overlay of the unknown-start wait %+v, want Chirp", s)
		}
		if s := r.sendAt(t, 6*m+20*s); !s.o.Chirp {
			t.Fatalf("overlay of the new wait %+v, want Chirp", s)
		}
	})
}

// An unknown-start wait is chirped, then its pane is focused and left with the wait still open: no second chirp.
func TestUnknownStartFocusedThenLeft(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const m, s = time.Minute, time.Second
		r := newRig(t)
		r.run(t)
		r.at(5 * s)
		x := agents.Agent{Window: "x", Name: "x", State: "needs_input"} // StateAt 0, as after a tuios restore
		r.tu.add(x)
		r.fire()
		r.at(60 * s)
		x.Focused = true
		r.tu.edit(func(l []agents.Agent) []agents.Agent { return []agents.Agent{l[0], x} })
		r.fire()
		r.at(6 * m)
		x.Focused = false
		r.tu.edit(func(l []agents.Agent) []agents.Agent { return []agents.Agent{l[0], x} })
		r.fire()
		r.at(7 * m)
		if s := r.sendAt(t, 5*s); !s.o.Chirp {
			t.Fatalf("overlay of the unknown-start wait %+v, want Chirp", s)
		}
		r.sendAt(t, 6*m) // the overlay comes back
		noChirp(t, r, 5*s)
	})
}

func TestFocusedNoOverlay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(5 * time.Second)
		x := ag("x", "needs_input", 0)
		x.Focused = true
		r.tu.add(x)
		r.fire()
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 5*time.Second)
		noChirp(t, r, -1)
	})
}

func TestRevertInGap(t *testing.T) {
	t.Parallel()
	// the age of a turns from 4m to 5m (or 59m to 1h) between t0 and t0+8s; the frame must wait for the tick
	for _, age := range []time.Duration{4*time.Minute + 55*time.Second, 59*time.Minute + 55*time.Second} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.tu.list = []agents.Agent{ag("a", "working", age)}
			r.run(t)
			r.at(3 * time.Second)
			r.tu.add(ag("b", "working", 0))
			r.fire()
			r.at(8 * time.Second)
			r.tu.edit(func(l []agents.Agent) []agents.Agent { return l[:1] })
			r.fire()
			r.at(4 * time.Minute)
			r.wantTimes(t, 0)
		})
	}
}

func TestTickInGap(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(4*time.Minute + 50*time.Second)
		r.tu.add(ag("b", "working", 0))
		r.fire()
		r.at(6 * time.Minute) // the tick at 5m waits for the gap: no later pass drops it
		r.wantTimes(t, 0, 4*time.Minute+50*time.Second, 5*time.Minute+20*time.Second)
	})
}

func TestTickWaitSurvivesRevert(t *testing.T) {
	t.Parallel()
	const m, s = time.Minute, time.Second
	for _, tc := range []struct {
		name         string
		b, c, revert time.Duration // when b is added, when c is added, when c goes
		tick         time.Duration // the third send
	}{
		// the tick at 5m waits for the gap; then a change and its revert
		{"change and revert", 4*m + 50*s, 5*m + 5*s, 5*m + 10*s, 5*m + 20*s},
		// c waits for the gap, the tick at 5m comes in that wait, then c goes
		{"tick in the wait", 4*m + 40*s, 4*m + 50*s, 5*m + 5*s, 5*m + 10*s},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				r.run(t)
				r.at(tc.b)
				r.tu.add(ag("b", "working", 0))
				r.fire()
				r.at(tc.c)
				r.tu.add(ag("c", "working", 0))
				r.fire()
				r.at(tc.revert)
				r.tu.edit(func(l []agents.Agent) []agents.Agent { return l[:2] })
				r.fire()
				r.at(6 * m)
				r.wantTimes(t, 0, tc.b, tc.tick)
			})
		})
	}
}

func TestTickWaitClearsOnSend(t *testing.T) {
	t.Parallel()
	// b crosses 2m at 5m35s; after the tick send, a change and its revert in the next gap send nothing
	for _, revert := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			const m, s = time.Minute, time.Second
			r := newRig(t)
			r.run(t)
			r.at(4*m + 50*s)
			r.tu.add(ag("b", "working", m+15*s))
			r.fire()
			r.at(5*m + 30*s)
			r.tu.add(ag("c", "working", 0))
			r.fire()
			want := []time.Duration{0, 4*m + 50*s, 5*m + 20*s, 5*m + 50*s}
			if revert {
				r.at(5*m + 35*s)
				r.tu.edit(func(l []agents.Agent) []agents.Agent { return l[:2] })
				r.fire()
				want = want[:3]
			}
			r.at(9 * m)
			r.wantTimes(t, want...)
		})
	}
}

func TestTick(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.hooked()
		r.run(t)
		r.at(6 * time.Minute)
		r.wantTimes(t, 0, 5*time.Minute)
		// each new connect logs the battery; the shown value keeps the 1 h rule
		if n := strings.Count(r.log.String(), "battery 3730 mV"); n != 2 {
			t.Fatalf("%d battery lines, want 2\nlog:\n%s", n, r.log)
		}
		if at := r.last(t).Battery.At; !at.Equal(r.d.t0) {
			t.Fatalf("shown battery reading of %v, want the first one", at.Sub(r.d.t0))
		}
	})
}

// The log tells when the overlay opens and closes, when the chirp plays and when the stop frame goes. It never
// names the display, and it masks a secret in the pane name.
func TestEventLog(t *testing.T) {
	t.Parallel()
	const secret = "ghp0123456789abcdefghijkl"
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(5 * time.Second)
		r.tu.add(ag(secret, "needs_input", 0))
		r.fire()
		r.at(time.Minute)
		r.tu.edit(func(l []agents.Agent) []agents.Agent { return l[:1] })
		r.fire()
		r.at(2 * time.Minute)
		if err := r.stop(); err != nil {
			t.Fatal(err)
		}
		l := r.log.String()
		for _, want := range []string{"overlay open ***\n", "chirp played\n", "overlay closed\n", "stop frame sent\n"} {
			if n := strings.Count(l, want); n != 1 {
				t.Errorf("%d lines %q, want 1", n, want)
			}
		}
		if strings.Contains(l, r.d.Name()) || strings.Contains(l, r.d.Address()) {
			t.Error("the log names the display")
		}
		if strings.Contains(l, secret) {
			t.Error("the log names the secret")
		}
		if t.Failed() {
			t.Logf("log:\n%s", l)
		}
	})
}

func TestNoTickWhenIdle(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)}
		r.run(t)
		r.at(7 * time.Minute) // a focus change with every agent idle is not a tick pass
		r.tu.edit(func(l []agents.Agent) []agents.Agent { l[0].Focused = true; return l })
		r.fire()
		r.at(11 * time.Minute)
		r.wantTimes(t, 0)
		r.tu.edit(func([]agents.Agent) []agents.Agent { return []agents.Agent{ag("a", "working", 0)} })
		r.fire()
		r.at(16 * time.Minute)
		r.wantTimes(t, 0, 11*time.Minute, 15*time.Minute)
	})
}

func TestRetry(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.err = errors.New("the link is lost")
		r.run(t)
		r.at(6 * time.Minute)
		s := time.Second
		r.wantTimes(t, 0, 10*s, 20*s, 5*time.Minute, 5*time.Minute+10*s, 5*time.Minute+20*s)
		if !strings.Contains(r.log.String(), "send failed (try 3 of 3): the link is lost") {
			t.Fatalf("log:\n%s", r.log)
		}
	})
}

// A new round of tries after a failed round waits the 30 s gap from the last try; its retries stay 10 s apart.
func TestFailedTriesKeepGap(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const s = time.Second
		r := newRig(t)
		r.d.err = errors.New("the link is lost")
		r.run(t)
		for i := 1; i <= 8; i++ { // a focus-only trigger every 15 s
			r.at(time.Duration(i) * 15 * s)
			r.tu.edit(func(l []agents.Agent) []agents.Agent { l[0].Focused = i%2 == 0; return l })
			r.fire()
		}
		r.at(125 * s)
		r.wantTimes(t, 0, 10*s, 20*s, 50*s, 60*s, 70*s, 100*s, 110*s, 120*s)
	})
}

// After a failed round a NEEDS YOU frame waits 30 s from the last try, not a long refresh gap. Another change waits it.
func TestUrgentAfterFailedRound(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]time.Duration{"needs_input": 11*time.Minute + 50*time.Second, "working": 21*time.Minute + 20*time.Second} {
		synctest.Test(t, func(t *testing.T) {
			const m, s = time.Minute, time.Second
			r := newRig(t)
			r.writeCfg(t, `{"display":{"refresh_gap_s":600}}`)
			r.tu.list = []agents.Agent{ag("a", "idle", m)}
			r.run(t)
			r.at(11 * m)
			r.fail(errors.New("the link is lost"))
			r.tu.add(ag("b", "done", 0))
			r.fire()
			r.at(11*m + 25*s)
			r.fail(nil)
			r.tu.add(ag("x", state, m))
			r.fire()
			r.at(want)
			r.wantTimes(t, 0, 11*m, 11*m+10*s, 11*m+20*s, want)
		})
	}
}

func TestRetryAfterSlowSend(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.err = errors.New("the link is lost")
		r.d.block = 40 * time.Second // the first try fails at t0+40s
		r.run(t)
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 50*time.Second, 60*time.Second)
	})
}

func TestTuiosDown(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.err = errors.New("tuios is not running")
		r.run(t)
		r.at(5*time.Minute - time.Second)
		r.wantTimes(t)
		r.at(10 * time.Minute)
		r.wantTimes(t, 5*time.Minute)
		r.at(11 * time.Minute)
		r.tu.edit(func([]agents.Agent) []agents.Agent { return []agents.Agent{ag("a", "working", 0)} })
		r.fire()
		r.at(14 * time.Minute)
		r.wantTimes(t, 5*time.Minute, 11*time.Minute)
		if l := r.log.String(); strings.Count(l, "tuios is not running") != 1 || !strings.Contains(l, "tuios is back") {
			t.Fatalf("log:\n%s", l)
		}
	})
}

func TestQuit(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(time.Minute)
		if err := r.stop(); err != nil {
			t.Fatalf("Run = %v", err)
		}
		r.wantTimes(t, 0, time.Minute)
		if s := r.sends()[1]; !s.o.Full || s.o.Chirp {
			t.Fatalf("stop frame %+v, want Full and no Chirp", s)
		}
		r.d.mu.Lock()
		defer r.d.mu.Unlock()
		if r.d.closed != 1 {
			t.Fatalf("Close called %d times", r.d.closed)
		}
	})
}

// The quit tries the stop frame again each 3 s, for example while another program has the display. With no good try
// in stopTries, Run gives the error.
func TestQuitTriesAgain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		busy  time.Duration // how long each send fails after the quit
		sends int           // the tries of the stop frame
	}{{5 * time.Second, 3}, {time.Hour, 14}} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.run(t)
			r.at(time.Minute)
			busy := errors.New("the display is in use by another program")
			r.fail(busy)
			time.AfterFunc(tc.busy, func() { r.fail(nil) })
			err := r.stop()
			if n := len(r.sends()) - 1; n != tc.sends || (tc.sends == 14) != errors.Is(err, busy) {
				t.Fatalf("busy for %v: %d tries, Run = %v, want %d tries\nlog:\n%s", tc.busy, n, err, tc.sends, r.log)
			}
			time.Sleep(tc.busy)
		})
	}
}

// The quit tries the stop frame once when a new try cannot help: no frame went out in this run (a CI runner has no
// display), the panel was not found, or this computer has no Bluetooth (off, blocked, no adapter, no permission). The
// verify scripts want an exit 15 s after SIGTERM.
func TestQuitTriesOnce(t *testing.T) {
	t.Parallel()
	noBlueZ := errors.New("The name org.bluez was not provided by any .service files")
	for name, tc := range map[string]struct{ first, later error }{ // the error of each send from t0, and from 1 min
		"never reached": {noBlueZ, noBlueZ},
		"not found":     {nil, ble.ErrNotFound},
		"Bluetooth off": {nil, errors.New("org.bluez.Error.NotReady: Resource Not Ready")},
		"blocked":       {nil, errors.New("org.bluez.Error.Blocked: Blocked through rfkill")},
		"no adapter":    {nil, errors.New("No default controller available")},
		"no permission": {nil, errors.New("bluetooth: unauthorized")},
		"off, scrubbed": {nil, ble.Redact(errors.New("bluetooth adapter is powered off"), ble.Found{Name: "Powered"})},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				r.fail(tc.first)
				r.run(t)
				r.at(time.Minute)
				r.fail(tc.later)
				r.tu.add(ag("b", "working", 0))
				r.fire() // a failed send sets the link state that the quit reads
				before, quit := len(r.sends()), time.Now()
				err := r.stop()
				if n := len(r.sends()) - before; n != 1 || time.Since(quit) >= stopEvery || !errors.Is(err, tc.later) {
					t.Fatalf("%d tries in %v, Run = %v, want 1 try at once\nlog:\n%s", n, time.Since(quit), err, r.log)
				}
			})
		})
	}
}

func TestQuitSizeChange(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.err = errors.New("tuios is not running") // no frame before the stop frame
		r.d.resize = &display.Size{Width: 400, Height: 300}
		r.run(t)
		r.at(time.Minute)
		if err := r.stop(); err != nil {
			t.Fatalf("Run = %v", err)
		}
		r.wantTimes(t, time.Minute, time.Minute)
		if s := r.sends(); s[0].size != image.Pt(800, 480) || s[1].size != image.Pt(400, 300) || !s[1].o.Full || s[1].o.Chirp {
			t.Fatalf("sends %+v", s)
		}
		if strings.Contains(r.log.String(), "stop frame failed") {
			t.Fatalf("log:\n%s", r.log)
		}
	})
}

func TestBurst(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.block = 40 * time.Second
		r.run(t)
		for i := range 10 {
			r.at(time.Duration(i+1) * time.Second)
			r.tu.add(ag(string(rune('b'+i)), "working", 0))
			r.fire()
		}
		r.at(100*time.Second - 1)
		r.wantTimes(t, 0, 70*time.Second)
	})
}

func TestSizeChange(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.resize = &display.Size{Width: 400, Height: 300}
		r.run(t)
		r.at(time.Second)
		r.wantTimes(t, 0, 0)
		if s := r.sends(); s[0].size != image.Pt(800, 480) || s[1].size != image.Pt(400, 300) || !s[1].o.Full {
			t.Fatalf("sends %+v", s)
		}
		if strings.Contains(r.log.String(), "send failed") {
			t.Fatalf("log:\n%s", r.log)
		}
	})
}

func TestConfigInvalid(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		if err := os.WriteFile(r.cfg.Path, []byte(`{"display":{"mode":"held"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		r.run(t)
		r.at(10 * time.Second)
		if err := os.WriteFile(r.cfg.Path, []byte(`{bad`), 0o600); err != nil {
			t.Fatal(err)
		}
		r.fire()
		if l := r.log.String(); !strings.Contains(l, "config: ") || !strings.Contains(l, "the last good config stays") {
			t.Fatalf("log:\n%s", l)
		}
		r.at(5*time.Minute + time.Second)
		r.wantTimes(t, 0, 5*time.Minute)
		if s := r.sends()[1]; s.o.Mode != "held" {
			t.Fatalf("mode %q, want held", s.o.Mode)
		}
	})
}

// The display becomes a colour display in a run: the paint at the new size ends Run with the reason.
func TestNotMonoInRun(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.resize = &display.Size{Width: 800, Height: 480, Scheme: 3}
		r.run(t)
		if r.d.closed != 1 {
			t.Fatal("Run did not end at once")
		}
		if err := r.stop(); !errors.Is(err, display.ErrNotMono) {
			t.Fatalf("Run = %v, want ErrNotMono", err)
		}
		r.wantTimes(t, 0)
	})
}

func TestHookStatus(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.hooked()
		r.run(t)
		st := r.statuses()
		if len(st) < 2 || st[0].Link != "connecting" || st[0].Mode != "per_update" || st[0].Size != display.DefaultSize {
			t.Fatalf("statuses %+v, want connecting first", st)
		}
		s := r.last(t)
		if s.Link != "connected" || s.Err != "" || s.Busy != "" || s.Frame == nil || s.Frame.Bounds() != image.Rect(0, 0, 800, 480) ||
			s.Refresh != "full" || s.FrameAt.IsZero() || s.Battery.MV != 3730 || s.BatteryPct != -1 ||
			s.Name != "Board1A2B" || s.Address != "AA:BB:CC:DD:EE:FF" {
			t.Fatalf("status %+v", s)
		}
		n := len(r.statuses())
		r.at(10 * time.Second)
		r.fire() // no change: no send and no status
		if got := len(r.statuses()); got != n {
			t.Fatalf("%d statuses after a pass with no change, want %d", got, n)
		}
	})
}

// One failed read of tuios must not turn "needs you" off in the tray: the counts stay as long as the rows of the board.
func TestHookCountsWhileTuiosDown(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.add(ag("b", "needs_input", 0))
		r.hooked()
		r.run(t)
		want := [3]int{agents.NeedsYou: 1, agents.Working: 1}
		r.at(time.Minute)
		r.tu.fail(errors.New("tuios is down"))
		r.fire()
		for _, at := range []time.Duration{time.Minute, 5 * time.Minute} {
			r.at(at)
			if got := r.last(t).Counts; got != want {
				t.Fatalf("counts %v at %v, want %v", got, at, want)
			}
		}
		r.at(7 * time.Minute) // the board shows its notice
		if got := r.last(t).Counts; got != [3]int{} {
			t.Fatalf("counts %v after the notice, want none", got)
		}
	})
}

// The tray needs the agents most when the display cannot show them: a change of the agents alone gives a status.
func TestHookCountsWithNoDisplay(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(*rig){
		"not found": func(r *rig) { r.fail(ble.ErrNotFound) },
		"asleep":    func(r *rig) { r.d.setAsleep(true) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				lose(r)
				r.hooked()
				r.run(t)
				r.at(time.Minute)
				before := r.last(t)
				if before.Counts != [3]int{agents.Working: 1} {
					t.Fatalf("counts %v, want one working", before.Counts)
				}
				r.tu.add(ag("b", "needs_input", 0))
				r.fire()
				after := r.last(t)
				if after.Counts != [3]int{agents.NeedsYou: 1, agents.Working: 1} {
					t.Fatalf("counts %v after the change, want one that needs you and one working", after.Counts)
				}
				after.Counts = before.Counts
				if after != before {
					t.Fatalf("status %+v, want only other counts than %+v", after, before)
				}
			})
		})
	}
}

func TestHookSendNow(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.hooked()
		r.run(t)
		r.at(10 * time.Second) // in the gap and with no change
		r.do(Command{Do: "send"})
		r.at(20 * time.Second)
		r.do(Command{Do: "full"})
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 10*time.Second, 20*time.Second)
		if s := r.sends(); s[1].o.Full || !s[2].o.Full {
			t.Fatalf("sends %+v, want Full only for the full refresh", s)
		}
		if !r.sawBusy("send") || !r.sawBusy("full") || r.last(t).Busy != "" {
			t.Fatalf("statuses %+v", r.statuses())
		}
	})
}

// Send now is the "Try again" of the window: it sends also after the 3 tries of a round failed.
func TestHookSendNowAfterTries(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.err = ble.ErrNotFound
		r.hooked()
		r.run(t)
		r.at(time.Minute)
		if s := r.last(t); s.Link != "not_found" || s.Err != display.Plain(ble.ErrNotFound) || s.Detail != "ble: display not found" {
			t.Fatalf("status %+v", s)
		}
		r.fail(errors.New("the link is lost"))
		r.do(Command{Do: "send"})
		r.wantTimes(t, 0, 10*time.Second, 20*time.Second, time.Minute)
		if s := r.last(t); s.Link != "failed" || s.Err != display.Plain(errors.New("")) || s.Detail != "the link is lost" {
			t.Fatalf("status %+v", s)
		}
	})
}

func TestHookChirpVolume(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.hooked()
		r.run(t)
		r.at(10 * time.Second)
		r.do(Command{Do: "chirp"})
		r.do(Command{Do: "volume", Volume: 20})
		r.d.mu.Lock()
		chirps, volume := r.d.chirps, slices.Clone(r.d.volume)
		r.d.actErr = errors.New("this display has no buzzer")
		r.d.mu.Unlock()
		if chirps != 1 || !slices.Equal(volume, []int{20}) || !r.sawBusy("chirp") || !r.sawBusy("volume") {
			t.Fatalf("%d chirps, volume %v, statuses %+v", chirps, volume, r.statuses())
		}
		r.do(Command{Do: "chirp"})
		if s := r.last(t); s.Busy != "" || s.Link != "failed" || s.Err != display.Plain(r.d.actErr) || s.Detail != "this display has no buzzer" {
			t.Fatalf("status %+v", s)
		}
		if l := r.log.String(); strings.Count(l, "chirp played") != 1 || !strings.Contains(l, "chirp failed: this display has no buzzer") {
			t.Fatalf("log:\n%s", l)
		}
		r.at(time.Minute) // a config write can clear the panel: the board goes again after the gap
		if n := len(r.sends()); n != 2 {
			t.Fatalf("sends %v, want a second send after the volume", r.sends())
		}
	})
}

// A display that refuses a chirp or a volume answered: the link stays good, and the next command clears the refusal.
func TestHookRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []Command{{Do: "chirp"}, {Do: "volume", Volume: 20}} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.hooked()
			r.run(t)
			refuse := func(err error) {
				r.d.mu.Lock()
				defer r.d.mu.Unlock()
				r.d.actErr = err
			}
			refuse(fmt.Errorf("%w: this display has no buzzer", display.ErrRefused))
			r.do(c)
			if s := r.last(t); s.Link != "connected" || s.Err != "" || s.Detail != "" || s.Refused != "This display has no buzzer." {
				t.Fatalf("%s refused: status %+v", c.Do, s)
			}
			refuse(nil)
			r.do(c)
			if s := r.last(t); s.Link != "connected" || s.Refused != "" {
				t.Fatalf("%s taken: status %+v", c.Do, s)
			}
		})
	}
}

// The window saves the config, then wakes the loop with "config", or with "volume" after it wrote alerts.volume.
// Both read the config again: a write with the same size and mod time is not missed.
func TestHookReadsConfig(t *testing.T) {
	t.Parallel()
	for _, c := range []Command{{Do: "config"}, {Do: "volume", Volume: 20}} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.writeCfg(t, `{"display":{"mode":"per_update"}}`)
			r.hooked()
			r.run(t)
			r.writeCfg(t, `{"display":{"mode":"held"}}      `)
			r.do(c)
			if s := r.last(t); s.Mode != "held" {
				t.Fatalf("%s: mode %q, want held", c.Do, s.Mode)
			}
		})
	}
}

// A command that waits at a quit does not run with the canceled context.
func TestHookNoCommandAfterQuit(t *testing.T) {
	t.Parallel()
	for range 20 { // Run takes the ready cases in a random order
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.hooked()
			r.run(t)
			r.cancel() // the quit comes first: a command sent before it is a normal command
			r.cmds <- Command{Do: "chirp"}
			if err := r.stop(); err != nil {
				t.Fatal(err)
			}
			r.d.mu.Lock()
			defer r.d.mu.Unlock()
			if r.d.chirps != 0 {
				t.Fatalf("%d chirps after the quit", r.d.chirps)
			}
		})
	}
}

// Done, errored and limit rows do not keep the 5-min tick running; a wait does.
func TestTickOnlyForWork(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.list = []agents.Agent{ag("a", "done", time.Minute), ag("b", "errored", time.Minute), ag("c", "limit_reached", time.Minute)}
		r.run(t)
		r.at(11 * time.Minute)
		r.wantTimes(t, 0)
		w := ag("d", "needs_input", time.Minute)
		w.Focused = true // no overlay: only the tick sends
		r.tu.edit(func(l []agents.Agent) []agents.Agent { return append(l, w) })
		r.fire()
		r.at(16 * time.Minute)
		r.wantTimes(t, 0, 11*time.Minute, 15*time.Minute)
	})
}

// TestStatusFrameRotation: for each rotation the status frame is the frame as painted, not the panel frame.
// It must equal the frame of a display with rotation 0 and the same canvas size.
func TestStatusFrameRotation(t *testing.T) {
	t.Parallel()
	frame := func(s display.Size) (f *image.Paletted, sent image.Point) {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.d.size = s
			r.hooked()
			r.run(t)
			f, sent = r.last(t).Frame, r.sends()[0].size
		})
		return f, sent
	}
	for _, rot := range []int{0, 90, 180, 270} {
		s := display.Size{Width: 800, Height: 480, Rotation: rot}
		w, h := s.Canvas()
		got, sent := frame(s)
		want, _ := frame(display.Size{Width: w, Height: h})
		if sent != image.Pt(800, 480) {
			t.Errorf("rotation %d: sent %v, want the panel size 800x480", rot, sent)
		}
		if got == nil || got.Bounds() != image.Rect(0, 0, w, h) || !slices.Equal(got.Pix, want.Pix) {
			t.Errorf("rotation %d: status frame is not the painted %dx%d frame", rot, w, h)
		}
	}
}

// A pass that sends nothing logs why once, and again only when the reason or its time changes.
func TestSkipLog(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(5 * time.Second)
		r.tu.add(ag("x", "working", time.Minute))
		r.fire()
		r.at(6 * time.Second)
		r.fire() // the same wait: no new line
		count := func(s string) int { return strings.Count(r.log.String(), s) }
		if n := count("send waits for the refresh gap until "); n != 1 {
			t.Fatalf("%d gap lines, want 1\nlog:\n%s", n, r.log)
		}
		if n := count("tuios event\n"); n != 1 { // the second event came while the first still waits
			t.Fatalf("%d event lines, want 1\nlog:\n%s", n, r.log)
		}
		r.fail(errors.New("the link is lost"))
		r.at(30 * time.Second) // the send fails
		r.at(33 * time.Second)
		r.fire()
		r.fire()
		if n := count("send waits for the retry until "); n != 1 {
			t.Fatalf("%d retry lines, want 1\nlog:\n%s", n, r.log)
		}
		if n := count("send waits for the refresh gap until "); n != 1 {
			t.Fatalf("%d gap lines after the retry, want 1\nlog:\n%s", n, r.log)
		}
	})
}

// A trigger that leaves the frame as it was sends nothing, and logs the event and the same frame. The frame line
// logs once.
func TestSameFrameLog(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.run(t)
		r.at(20 * time.Second)
		r.fire()
		count := func(s string) int { return strings.Count(r.log.String(), s) }
		if count("tuios event\n") != 1 || count("frame is the same as the last send\n") != 1 {
			t.Fatalf("want one event line and one same-frame line\nlog:\n%s", r.log)
		}
		r.fire() // the pass settled, so the next event logs again; the same frame does not
		if count("tuios event\n") != 2 || count("frame is the same as the last send\n") != 1 {
			t.Fatalf("want two event lines and one same-frame line\nlog:\n%s", r.log)
		}
		r.at(4 * time.Minute)
		r.wantTimes(t, 0)
	})
}

// A press of Send now on a view with no data ends at once with an error, and Busy goes.
func TestSendNowViewNotReady(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "repos")
		v := testView("repos")
		v.gate = make(chan struct{})
		r.hooked()
		r.run(t)
		r.at(time.Minute)
		r.do(Command{Do: "send"})
		if !r.sawBusy("send") {
			t.Fatal("the window never saw Busy, so its press cannot end")
		}
		if s := r.last(t); s.Busy != "" || !strings.Contains(s.Err, "no data yet") {
			t.Fatalf("last status Busy %q Err %q, want no Busy and the no-data error", s.Busy, s.Err)
		}
		if !strings.Contains(r.log.String(), "repos view has no data yet\n") {
			t.Fatalf("log:\n%s", r.log)
		}
		r.wantTimes(t)
		close(v.gate)
	})
}

// tuios gives no event for each change (a closed session, a new question of the same wait, a hung stream), so the loop
// reads the list each 60 s. A new age that only this read finds waits for the tick, but a new wait does not. A quiet
// night sends nothing.
func TestChangeWithNoEvent(t *testing.T) {
	t.Parallel()
	const m, s = time.Minute, time.Second
	newAge := func(l []agents.Agent) []agents.Agent { l[1].StateAt = time.Now().UnixNano(); return l }
	for _, tc := range []struct {
		name, state string // the state of the second pane
		edit        func([]agents.Agent) []agents.Agent
		want        []time.Duration // the sends until 6 min, or 30 min for a quiet night
	}{
		{"quiet night", "errored", nil, []time.Duration{0}},
		{"closed", "errored", func(l []agents.Agent) []agents.Agent { return l[:1] }, []time.Duration{0, 3 * m}},
		{"new question", "needs_input", func(l []agents.Agent) []agents.Agent { l[1].Message = "approve Bash: two"; return l },
			[]time.Duration{0, 3 * m, 5 * m}},
		{"same question again", "needs_input", newAge, []time.Duration{0, 3 * m, 5 * m}},
		{"new age", "working", newAge, []time.Duration{0, 5 * m}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				r.tu.list = []agents.Agent{ag("a", "idle", m), ag("b", tc.state, m)}
				r.run(t)
				r.at(2*m + 30*s)
				until := 30 * m
				if tc.edit != nil {
					r.tu.edit(tc.edit)
					until = 6 * m
				}
				r.at(until)
				r.wantTimes(t, tc.want...)
			})
		})
	}
}

// tuios hangs, its event stream stays open and it works again: the loop finds it in 10 s, after the notice and also
// before it, when the end of the hold meets the one failed list.
func TestTuiosBackWithNoEvent(t *testing.T) {
	t.Parallel()
	const m, s = time.Minute, time.Second
	for _, tc := range []struct{ down, back, want time.Duration }{{4 * m, 11*m + 5*s, 11*m + 10*s}, {m + 19*s, m + 21*s, m + 30*s}} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.tu.list = []agents.Agent{ag("a", "idle", m)}
			r.run(t)
			r.at(m)
			r.tu.add(ag("x", "needs_input", 0))
			r.fire()
			r.at(tc.down)
			r.tu.fail(errors.New("tuios reply: i/o timeout"))
			r.at(tc.back)
			r.tu.edit(func(l []agents.Agent) []agents.Agent { return l })
			r.at(tc.want)
			if sends := r.sends(); sends[len(sends)-1].at != tc.want {
				t.Fatalf("back at %v: sends %+v, want the last at %v\nlog:\n%s", tc.back, sends, tc.want, r.log)
			}
		})
	}
}
