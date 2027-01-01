package loop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
	"github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/buttons"
	"github.com/cr2007/stillboard/display"
)

// The fakeDisplay has no buttons.
func (d *fakeDisplay) Buttons() <-chan buttons.Report      { return nil }
func (d *fakeDisplay) ButtonInputs() []config.BinaryInputs { return nil }
func (d *fakeDisplay) Poll() error                         { return nil }

// btnDisplay is a fakeDisplay with buttons: the test gives the reports on ch.
type btnDisplay struct {
	*fakeDisplay
	ch      chan buttons.Report
	polls   atomic.Int32
	pollErr error // of Poll; mu guards it
}

func (d *btnDisplay) Buttons() <-chan buttons.Report { return d.ch }
func (d *btnDisplay) Poll() error {
	d.polls.Add(1)
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pollErr
}

func (r *btnRig) setPollErr(err error) {
	r.d.mu.Lock()
	defer r.d.mu.Unlock()
	r.b.pollErr = err
}

// fakeFocus records the focus calls.
type fakeFocus struct {
	mu    sync.Mutex
	panes []agents.Agent
	err   error
}

func (f *fakeFocus) Focus(_ context.Context, a agents.Agent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.panes = append(f.panes, a)
	return f.err
}

func (f *fakeFocus) windows() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var w []string
	for _, a := range f.panes {
		w = append(w, a.Window)
	}
	return w
}

type btnRig struct {
	*rig
	b     *btnDisplay
	fo    *fakeFocus
	count [8]int // the press count of each button id
}

func newBtnRig(t *testing.T) *btnRig {
	r := newRig(t)
	return &btnRig{rig: r, b: &btnDisplay{fakeDisplay: r.d, ch: make(chan buttons.Report, 16)}, fo: &fakeFocus{}}
}

// run starts Run with the buttons, gives the baseline report and lets the first pass end.
func (r *btnRig) run(t *testing.T) {
	r.start(t, r.fo.Focus, r.b)
	r.giveFrom(buttons.Link, 0, 0, 0) // the ReadMSD of the first send: the baseline (byte 0)
}

// give queues an advert with byte b at dynamic byte 0, the voltage mv and the loop counter n, and waits until Run
// blocks.
func (r *btnRig) give(b byte, mv, n int) { r.giveFrom(buttons.Advert, b, mv, n) }

// giveFrom is give with the source of the report.
func (r *btnRig) giveFrom(src buttons.Source, b byte, mv, n int) {
	data := make([]byte, 11)
	data[0] = b
	r.b.ch <- buttons.Report{Source: src, At: time.Now(),
		Advert: advert.Advertisement{Format: advert.FormatV1, DynamicData: data, BatteryMV: mv, LoopCounter: n}}
	synctest.Wait()
}

// press queues a new press of button id: 2 first white, 1 second white, 0 green.
func (r *btnRig) press(id int) {
	r.count[id]++
	r.give(byte(id)|byte(r.count[id]&15)<<3|0x80, 0, 0)
}

func (r *btnRig) logs(t *testing.T, s string, n int) {
	t.Helper()
	if got := strings.Count(r.log.String(), s); got != n {
		t.Fatalf("%d lines %q, want %d\nlog:\n%s", got, s, n, r.log)
	}
}

// The white buttons switch the view at once with a full refresh: first white back, second white on.
func TestButtonViews(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBtnRig(t)
		r.views(t, "agents", "contributions", "repos")
		r.hooked()
		r.run(t)
		r.at(10 * time.Second)
		r.press(2) // previous: wraps round to repos
		r.at(20 * time.Second)
		r.press(1) // next: agents
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 10*time.Second, 20*time.Second)
		if s := r.sends(); !s[1].o.Full || !s[2].o.Full {
			t.Fatalf("sends %+v, want full refreshes", s)
		}
		if !r.sawView("repos") || r.last(t).View != "agents" {
			t.Fatalf("statuses %+v", r.statuses())
		}
		r.logs(t, "button: prev view, now repos", 1)
	})
}

// With one view on, a white button sends nothing.
func TestButtonOneView(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newBtnRig(t)
		r.run(t)
		r.at(10 * time.Second)
		r.press(1)
		r.at(time.Minute)
		r.wantTimes(t, 0)
	})
}

// Presses during a send join: one more send after it. A press that shows again (link and advert) acts once.
func TestButtonsJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newBtnRig(t)
		r.views(t, "agents", "contributions", "repos")
		r.d.block = 5 * time.Second // the first send
		r.hooked()
		r.run(t)
		r.press(1)
		r.count[1]--
		r.press(1) // the same press again
		r.at(400 * time.Millisecond)
		r.press(1)
		r.at(time.Minute)
		r.wantTimes(t, 0, 5*time.Second)
		if v := r.last(t).View; v != "repos" {
			t.Fatalf("view %q, want repos", v)
		}
	})
}

// Green with panes that need you: the tuios focus goes to the next one in board order, round. The frame that
// the focus causes skips the gap.
func TestGreenFocus(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newBtnRig(t)
		a := ag("a", "needs_input", 2*time.Minute)
		a.Session = "work"
		r.tu.list = []agents.Agent{a, ag("w", "working", time.Minute)}
		r.run(t)
		r.at(10 * time.Second)
		r.press(0)
		r.wantTimes(t, 0) // no frame before tuios moves the focus
		r.tu.edit(func(l []agents.Agent) []agents.Agent { l[0].Focused = true; return l })
		r.fire() // window-focused: the overlay closes at once, not after the 30 s gap
		r.wantTimes(t, 0, 10*time.Second)
		r.at(40 * time.Second)
		r.tu.edit(func(l []agents.Agent) []agents.Agent {
			l[0].Focused = false
			return append(l, ag("b", "needs_input", time.Minute))
		})
		r.fire()
		r.at(50 * time.Second)
		r.press(0) // the pane after a
		r.at(60 * time.Second)
		r.press(0) // round to a
		r.at(70 * time.Second)
		if got := r.fo.windows(); strings.Join(got, " ") != "a b a" || r.fo.panes[0].Session != "work" {
			t.Fatalf("focus calls %v (%+v)", got, r.fo.panes)
		}
		r.wantTimes(t, 0, 10*time.Second, 40*time.Second)
		r.logs(t, "button: focus the next pane that needs you", 3)
	})
}

// A failed focus gives a log line.
func TestGreenFocusFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newBtnRig(t)
		r.fo.err = errors.New("tuios window_not_found: no window a")
		r.tu.list = []agents.Agent{ag("a", "needs_input", time.Minute)}
		r.run(t)
		r.at(10 * time.Second)
		r.press(0)
		r.logs(t, "focus failed: tuios window_not_found", 1)
	})
}

// Green with no pane that needs you: the next board page, at once, round. Back to page 1 after 2 min with no green
// press, and at once on a new NEEDS YOU. All rows on one page: no action.
func TestGreenPages(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newBtnRig(t)
		r.tu.list = nil
		for i := range 14 {
			r.tu.list = append(r.tu.list, ag(fmt.Sprint("w", i), "idle", time.Duration(i+1)*time.Minute))
		}
		r.hooked()
		r.run(t)
		r.at(10 * time.Second)
		r.press(0)
		if p := r.last(t).Page; p != 1 {
			t.Fatalf("status page %d, want 1", p)
		}
		r.at(20 * time.Second)
		r.press(0)
		r.logs(t, "button: page 2 of 2", 1)
		r.logs(t, "button: page 1 of 2", 1)
		r.at(30 * time.Second)
		r.press(0)
		r.at(3 * time.Minute) // 2 min with no press: page 1
		r.logs(t, "board: page 1 again", 1)
		r.press(0)
		r.at(3*time.Minute + 10*time.Second)
		r.tu.add(ag("n", "needs_input", 0))
		r.fire()
		r.logs(t, "board: page 1 again", 2)
		r.wantTimes(t, 0, 10*time.Second, 20*time.Second, 30*time.Second, 150*time.Second, 3*time.Minute, 190*time.Second)

		r.tu.edit(func(l []agents.Agent) []agents.Agent {
			n := l[len(l)-1]
			n.Focused = true
			return []agents.Agent{n, l[0]}
		})
		r.fire()
		r.at(5 * time.Minute)
		r.press(0) // n is the only pane that needs you, and it has the focus: the page rule
		r.logs(t, "button: no pane to focus, and all rows fit on one page", 1)
	})
}

// Every 1 s the loop polls the buttons. The same error gives one log line.
func TestButtonPoll(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newBtnRig(t)
		r.b.pollErr = errors.New("bluetooth is off")
		r.run(t)
		r.at(10*time.Second + time.Millisecond)
		if n := r.b.polls.Load(); n != 10 {
			t.Fatalf("%d polls in 10 s, want 10", n)
		}
		r.logs(t, "buttons: bluetooth is off", 1)
		r.wantTimes(t, 0)
	})
}

// The display restarts on a quiet board and shows its boot screen: an advert with the reboot flag sends the board in full
// once. An advert within 1 min of a send can be older than the send, and a display with no good send yet has its tries.
func TestRebootAdvertSendsBoard(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const m = time.Minute
		r := newBtnRig(t)
		r.tu.list = []agents.Agent{ag("a", "idle", m)}
		r.run(t)
		reboot := func() {
			r.b.ch <- buttons.Report{Source: buttons.Advert, At: time.Now(), Advert: advert.Advertisement{
				Format: advert.FormatV1, DynamicData: make([]byte, 11), RebootFlag: true}}
			synctest.Wait()
		}
		r.at(10 * m)
		r.give(0, 0, 1) // no flag
		r.at(20 * m)
		reboot()
		r.at(20*m + 30*time.Second)
		reboot()
		r.at(30 * m)
		r.wantTimes(t, 0, 20*m)
		if !r.sends()[1].o.Full {
			t.Fatalf("send %+v, want Full", r.sends()[1])
		}
		r.fail(errors.New("the link is lost"))
		for i := range 4 {
			r.at(time.Duration(40+i) * m)
			reboot()
		}
		r.wantTimes(t, 0, 20*m, 40*m, 40*m+10*time.Second, 40*m+20*time.Second)
	})
}

// A chirp or another connect with no frame clears the reboot flag before an advert tells it: the board goes again in
// full, once, at the end of the pause.
func TestRebootSeenByConnect(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)}
		r.run(t)
		r.at(10 * time.Second)
		r.d.mu.Lock()
		r.d.rebooted = true
		r.d.mu.Unlock()
		r.at(time.Hour)
		r.wantTimes(t, 0, 30*time.Second)
		if !r.sends()[1].o.Full {
			t.Fatalf("send %+v, want Full", r.sends()[1])
		}
		if n := strings.Count(r.log.String(), "the display restarted"); n != 1 {
			t.Fatalf("%d log lines, want 1\nlog:\n%s", n, r.log)
		}
	})
}

// A silent display must not look connected, and it looks connected again when it is back. The status of a failed try
// stays.
func TestSilentDisplayStatus(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const m = time.Minute
		r := newBtnRig(t)
		r.tu.list = []agents.Agent{ag("a", "idle", m)}
		r.hooked()
		r.run(t)
		want := func(at time.Duration, link string, cause error) {
			t.Helper()
			r.at(at)
			var text, raw string
			if cause != nil {
				text, raw = display.Plain(cause), cause.Error()
			}
			if s := r.last(t); s.Link != link || s.Err != text || s.Detail != raw {
				t.Fatalf("status %q %q %q at %v, want %q %q %q", s.Link, s.Err, s.Detail, at, link, text, raw)
			}
		}
		r.setPollErr(ble.ErrNotFound)
		want(10*m, "not_found", ble.ErrNotFound)
		r.setPollErr(nil)
		want(20*m, "connected", nil)
		lost := errors.New("the link is lost")
		r.fail(lost)
		r.do(Command{Do: "send"})
		r.setPollErr(ble.ErrNotFound)
		want(20*m+5*time.Second, "failed", lost)
		r.setPollErr(nil)
		want(20*m+9*time.Second, "failed", lost)
	})
}

// The battery from the adverts: the median of 5 publishes, by the battery rule (1 h old, 2 min after an upload). The
// chemistry of the last connect gives the percent of both readings.
func TestAdvertBattery(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const chem = advert.ChemistryLiIon
		r := newBtnRig(t)
		r.d.chem = chem
		r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)} // no ticks: no uploads after the start
		r.hooked()
		r.run(t)
		if s := r.last(t); s.BatteryPct != s.Battery.Percent(chem) || s.BatteryPct < 0 {
			t.Fatalf("status battery %+v, %d%%", s.Battery, s.BatteryPct)
		}
		r.at(time.Hour)
		for i, mv := range []int{3600, 3700, 3720, 3710, 3730, 3740} {
			r.give(0, mv, i+1)
		}
		median := display.Battery{MV: 3710}
		r.logs(t, "battery "+median.Text(chem)+", median of 5 adverts", 1) // the sixth publish: the reading is new
		r.logs(t, "battery ", 2)                                           // the connect at the start and the median
		if s := r.last(t); s.Battery.MV != 3710 || s.BatteryPct != median.Percent(chem) || s.BatteryPct < 0 {
			t.Fatalf("status battery %+v, %d%%", s.Battery, s.BatteryPct)
		}
	})
}

// A poll error that comes back after the display was there again gets a new log line.
func TestButtonPollErrorAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newBtnRig(t)
		r.run(t)
		for i := range 2 {
			r.setPollErr(ble.ErrNotFound)
			r.at(time.Duration(20*i+10) * time.Second)
			r.setPollErr(nil)
			r.at(time.Duration(20*i+20) * time.Second)
		}
		r.logs(t, "buttons: "+ble.ErrNotFound.Error(), 2)
	})
}

// A panel that is not found gets less and less rounds: the wait before a new one doubles from the refresh gap up to
// the tick time, also with a trigger each 10 s. An advert ends the wait.
func TestNotFoundBacksOff(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const s = time.Second
		r := newBtnRig(t)
		r.d.err = ble.ErrNotFound
		r.start(t, r.fo.Focus, r.b)
		until := func(end time.Duration) (starts []time.Duration) { // the start of each round
			for d := time.Since(r.d.t0) + 10*s; d <= end; d += 10 * s {
				r.at(d)
				r.fire()
			}
			sends := r.sends()
			for i := 0; i < len(sends); i += 3 {
				starts = append(starts, sends[i].at)
			}
			return starts
		}
		want := []time.Duration{0, 50 * s, 130 * s, 270 * s, 530 * s, 850 * s, 1170 * s}
		if got := until(1200 * s); !slices.Equal(got, want) {
			t.Fatalf("rounds start at %v, want %v", got, want)
		}
		r.b.ch <- buttons.Report{Source: buttons.Advert, At: time.Now()}
		synctest.Wait()
		want = append(want, 1220*s, 1270*s, 1350*s)
		if got := until(1400 * s); !slices.Equal(got, want) {
			t.Fatalf("after an advert the rounds start at %v, want %v", got, want)
		}
	})
}

// A config write sets the reboot flag and keeps the press counts, so a flagged advert after a volume is no restart: it
// gives no press, and a real press in it counts once. The answer of the write can be lost. Later the flag is a restart,
// and also after a volume command that wrote nothing.
func TestVolumeIsNoPress(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newBtnRig(t)
		r.hooked()
		r.run(t)
		step := func(at time.Duration, id, count byte, loop int, flag bool, prev, next int) {
			t.Helper()
			r.at(at)
			r.b.ch <- buttons.Report{Source: buttons.Advert, At: time.Now(), Advert: advert.Advertisement{
				Format: advert.FormatV1, DynamicData: append([]byte{id | count<<3}, make([]byte, 10)...), LoopCounter: loop, RebootFlag: flag}}
			synctest.Wait()
			r.logs(t, "button: prev view", prev)
			r.logs(t, "button: next view", next)
		}
		const s = time.Second
		step(10*s, 2, 1, 1, false, 1, 0)
		step(11*s, 2, 2, 2, false, 2, 0)
		step(12*s, 1, 1, 3, false, 2, 1)
		r.do(Command{Do: "volume", Volume: 20})
		step(13*s, 1, 1, 4, true, 2, 1) // the write: no press
		step(14*s, 2, 3, 5, true, 3, 1) // one press of the other button
		step(50*s, 1, 2, 6, false, 3, 2)
		step(51*s, 2, 3, 5, true, 3, 2)      // a late advert after the next send
		step(time.Hour, 1, 3, 1, true, 3, 5) // a restart, then three presses: a known restart counts from 0
		step(time.Hour+s, 2, 1, 2, false, 4, 5)
		volume := func(err error) {
			r.d.mu.Lock()
			r.d.actErr = err
			r.d.mu.Unlock()
			r.do(Command{Do: "volume", Volume: 30})
		}
		volume(errors.New("no answer"))
		step(time.Hour+2*s, 2, 1, 3, true, 4, 5)
		for i, err := range []error{display.ErrAsleep, display.ErrRefused, ble.ErrNotFound} {
			at := time.Duration(i+2) * time.Hour
			step(at, 2, 1, 8+i, false, 4+i, 5)
			volume(err)
			step(at+2*time.Minute, 2, 1, 1+i, true, 5+i, 5) // a wake click: a restart with a press
		}
	})
}
