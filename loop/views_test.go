package loop

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/views"
)

// fakeView is a data view for the loop tests. Its frame changes with val; with clock set it also shows the minute.
type fakeView struct {
	name  string
	every time.Duration // the next fetch after the last one
	clock bool
	gate  chan struct{} // when not nil, Fetch waits for it

	mu      sync.Mutex
	made    bool // a maker gave it out: the next maker call gives a new view
	data    int  // the data that the next fetch gets
	val     int  // the data that it shows
	last    time.Time
	fetches int
	stale   bool // Restart asked for all data at once
}

func (v *fakeView) Name() string { return v.name }

func (v *fakeView) Fetch(ctx context.Context, now time.Time) error {
	if v.gate != nil {
		select {
		case <-v.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.last, v.val = now, v.data
	v.fetches++
	return nil
}

func (v *fakeView) Stale() { v.stale = true }

func (v *fakeView) Next(time.Time) time.Time {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.last.IsZero() {
		return time.Time{}
	}
	return v.last.Add(v.every)
}

func (v *fakeView) Bar(time.Time) (string, string) { return v.name, "" }

func (v *fakeView) Paint(c *screen.Canvas, box image.Rectangle, now time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	c.Fill(image.Rect(box.Min.X, box.Min.Y, box.Min.X+20+10*v.val, box.Min.Y+20), screen.Black, 0)
	if v.clock {
		c.Text(box.Min.X, box.Min.Y+40, screen.TitleBase, now.Format("15:04"))
	}
}

// set gives the view new data for its next fetch.
func (v *fakeView) set(data int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.data = data
}

func (v *fakeView) count() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.fetches
}

// testViews holds the fake of each data view name for the test that runs. The makers give these.
var testViews = struct {
	sync.Mutex
	m map[string]*fakeView
}{m: map[string]*fakeView{}}

func init() {
	for _, n := range []string{"contributions", "repos", "stocks"} {
		views.Register(n, func(config.View, string) views.View { return makeView(n) })
	}
}

// testView gives the fake of name, made with a 1 h fetch period at its first use in a test.
func testView(name string) *fakeView {
	testViews.Lock()
	defer testViews.Unlock()
	if testViews.m[name] == nil {
		testViews.m[name] = &fakeView{name: name, every: time.Hour}
	}
	return testViews.m[name]
}

// makeView gives the fake of name to a maker. A second call gives a new view with the same settings, as a real maker
// makes a view with no data.
func makeView(name string) *fakeView {
	v := testView(name)
	testViews.Lock()
	defer testViews.Unlock()
	if v.made {
		v = &fakeView{name: name, every: v.every, clock: v.clock, gate: v.gate, data: v.data}
		testViews.m[name] = v
	}
	v.made = true
	return v
}

// views writes a config with the named views on, in that order, and new fakes for the data views.
func (r *rig) views(t *testing.T, on ...string) {
	t.Helper()
	testViews.Lock()
	testViews.m = map[string]*fakeView{}
	testViews.Unlock()
	r.writeViews(t, on...)
}

func (r *rig) writeViews(t *testing.T, on ...string) {
	t.Helper()
	var vs []string
	for _, n := range on {
		vs = append(vs, fmt.Sprintf(`{"name":%q,"on":true}`, n))
	}
	if err := os.WriteFile(r.cfg.Path, []byte(`{"views":[`+strings.Join(vs, ",")+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// sawView reports whether a status had View v.
func (r *rig) sawView(v string) bool {
	return slices.ContainsFunc(r.statuses(), func(s Status) bool { return s.View == v })
}

// Next view and Show view switch at once, past the gap, with a full refresh. A view that is off does not show.
func TestViewSwitch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "agents", "contributions")
		r.hooked()
		r.run(t)
		if s := r.last(t); s.View != "agents" {
			t.Fatalf("view %q at start", s.View)
		}
		r.at(10 * time.Second)
		r.do(Command{Do: "next"})
		if s := r.last(t); s.View != "contributions" || s.Busy != "" {
			t.Fatalf("status %+v after next", s)
		}
		r.at(20 * time.Second)
		r.do(Command{Do: "show", View: "agents"})
		r.at(30 * time.Second)
		r.do(Command{Do: "show", View: "repos"})  // off
		r.do(Command{Do: "show", View: "agents"}) // shown already
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 10*time.Second, 20*time.Second)
		if s := r.sends(); !s[1].o.Full || !s[2].o.Full {
			t.Fatalf("sends %+v, want full refreshes", s)
		}
		if s := r.last(t); s.View != "agents" || !r.sawBusy("full") {
			t.Fatalf("status %+v", s)
		}
	})
}

// A view switch during a send sees the config that turns its view on: the "config" before it, or the file alone.
func TestSwitchAfterConfig(t *testing.T) {
	config := Command{Do: "config"}
	for _, tc := range []struct {
		name  string
		cmds  []Command
		press int // the button id of a press with no command; 0 for none
	}{
		{name: "show", cmds: []Command{config, {Do: "show", View: "agents"}}},
		{name: "next", cmds: []Command{config, {Do: "next"}}},
		{name: "prev", cmds: []Command{config, {Do: "prev"}}},
		{name: "button", press: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newBtnRig(t)
				r.views(t, "contributions")
				r.d.block = 10 * time.Second // the first send
				r.hooked()
				r.run(t)
				r.writeViews(t, "contributions", "agents")
				for _, c := range tc.cmds {
					r.cmds <- c
				}
				if tc.press != 0 {
					r.press(tc.press)
				}
				r.at(time.Minute)
				r.wantTimes(t, 0, 10*time.Second)
				if s := r.last(t); !r.sends()[1].o.Full || s.View != "agents" || s.Busy != "" {
					t.Fatalf("sends %+v, status %+v", r.sends(), s)
				}
			})
		})
	}
}

// A fetch during a send reaches a view that the config before it turns on.
func TestFetchAfterConfig(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "agents")
		r.d.block = 10 * time.Second // the first send
		r.hooked()
		r.run(t)
		r.writeViews(t, "agents", "stocks")
		r.cmds <- Command{Do: "config"}
		r.cmds <- Command{Do: "fetch", View: "stocks"}
		r.at(time.Minute)
		if v := testView("stocks"); v.count() != 1 || !v.stale {
			t.Fatalf("%d fetches, all data asked: %v", v.count(), v.stale)
		}
	})
}

// A config file that is missing for one read keeps the views: the switch and its pass read it once.
func TestSwitchConfigMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "agents", "contributions")
		r.hooked()
		r.run(t)
		if err := os.Remove(r.cfg.Path); err != nil {
			t.Fatal(err)
		}
		r.do(Command{Do: "next"})
		if s := r.last(t); s.View != "contributions" {
			t.Fatalf("status %+v", s)
		}
	})
}

// View commands that wait during a send join: only the last view goes out, with one full refresh. The other commands
// between them still run.
func TestCommandsJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "agents", "contributions", "repos")
		r.d.block = 10 * time.Second // the first send
		r.hooked()
		r.run(t)
		for _, do := range []string{"next", "chirp", "next", "send"} {
			r.cmds <- Command{Do: do}
		}
		r.at(time.Minute)
		r.wantTimes(t, 0, 10*time.Second)
		if s := r.last(t); !r.sends()[1].o.Full || r.d.chirps != 1 || s.View != "repos" || s.Busy != "" || !r.sawBusy("full") {
			t.Fatalf("sends %+v, %d chirps, status %+v", r.sends(), r.d.chirps, s)
		}
	})
}

// On a data view an agent change sends nothing: the frame does not change. The agent tick sends nothing either.
func TestDataViewIgnoresAgents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "contributions")
		r.run(t)
		r.at(10 * time.Second)
		r.tu.add(ag("b", "working", 0))
		r.fire()
		r.at(11 * time.Minute)
		r.wantTimes(t, 0)
		testView("contributions").set(3) // new data: the runner sends its trigger after the next fetch
		r.at(time.Hour + time.Second)
		r.wantTimes(t, 0, time.Hour)
	})
}

// The NEEDS YOU overlay opens over a data view, with the chirp.
func TestDataViewOverlay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "contributions")
		r.run(t)
		r.at(5 * time.Second)
		r.tu.add(ag("x", "needs_input", 0))
		r.fire()
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 25*time.Second)
		if s := r.sendAt(t, 25*time.Second); !s.o.Full || !s.o.Chirp {
			t.Fatalf("overlay send %+v, want Full and Chirp", s)
		}
	})
}

// No frame until the first fetch of the view ends.
func TestDataViewWaitsForFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "repos")
		v := testView("repos")
		v.gate = make(chan struct{})
		r.run(t)
		r.at(time.Minute)
		r.wantTimes(t)
		close(v.gate)
		synctest.Wait()
		r.at(2 * time.Minute)
		r.wantTimes(t, time.Minute)
		if !r.sends()[0].o.Full {
			t.Fatal("the first frame is not full")
		}
	})
}

// The first fetch of the shown view hangs: a NEEDS YOU overlay does not wait for it, and it also closes before it.
func TestOverlayBeforeFirstFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "repos")
		testView("repos").gate = make(chan struct{})
		r.run(t)
		r.at(5 * time.Second)
		r.tu.add(ag("x", "needs_input", time.Minute))
		r.fire()
		r.at(time.Minute)
		r.tu.edit(func(l []agents.Agent) []agents.Agent { return l[:1] })
		r.fire()
		r.at(90 * time.Second) // the fetch limit is 2 min
		r.wantTimes(t, 5*time.Second, time.Minute)
		if !r.sends()[0].o.Chirp {
			t.Fatal("no chirp")
		}
	})
}

// A fetch of the shown view is a tick: a change in its time values sends with no agent at work. A fetch of a view
// that does not show is not: the age of a working agent waits for the agent tick.
func TestViewTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.list = []agents.Agent{ag("a", "done", time.Minute)} // no agent tick
		r.views(t, "contributions")
		v := testView("contributions")
		v.clock, v.every = true, 10*time.Minute
		r.run(t)
		r.at(15 * time.Minute)
		r.wantTimes(t, 0, 10*time.Minute)
	})
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "agents", "repos")
		testView("repos").every = 2 * time.Minute
		r.run(t)
		r.at(4*time.Minute + 30*time.Second)
		r.wantTimes(t, 0)
	})
}

// While tuios is down a data view still shows and sends; it gets no notice.
func TestDataViewTuiosDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.err = errors.New("tuios is not running")
		r.views(t, "stocks")
		r.run(t)
		r.at(10 * time.Minute)
		r.wantTimes(t, 0)
		if l := r.log.String(); strings.Count(l, "tuios is not running") != 1 {
			t.Fatalf("log:\n%s", l)
		}
	})
}

// tuios goes down while the overlay is over a data view: the overlay must not close as if the person had answered. Like
// on the board, nothing goes out for 5 min, then the notice. The view comes back with tuios, or with a view switch.
func TestDataViewLosesTuiosInOverlay(t *testing.T) {
	const m, s = time.Minute, time.Second
	for _, back := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			r.views(t, "stocks", "repos")
			r.hooked()
			r.run(t)
			r.at(5 * s)
			r.tu.add(ag("x", "needs_input", 0))
			r.fire()
			r.at(2 * m)
			r.tu.fail(errors.New("tuios is not running"))
			r.fire()
			r.at(10 * m)
			r.wantTimes(t, 0, 25*s, 7*m)
			notice := r.last(t).Frame
			if back {
				r.tu.edit(func(l []agents.Agent) []agents.Agent { return l[:1] })
				r.fire()
			} else {
				r.do(Command{Do: "next"})
			}
			r.at(30 * m)
			r.wantTimes(t, 0, 25*s, 7*m, 10*m)
			if display.Same(notice, r.last(t).Frame) {
				t.Fatal("the notice stays")
			}
		})
	}
}

// The mashup has an agent quadrant: like the board, it sends no frame for the first 5 minutes that tuios is down.
func TestMashupTuiosDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.err = errors.New("tuios is not running")
		r.views(t, "mashup")
		r.hooked()
		r.run(t)
		r.at(5*time.Minute - time.Second)
		r.wantTimes(t)
		r.at(6 * time.Minute)
		r.wantTimes(t, 5*time.Minute)
		if s := r.last(t); s.View != "mashup" || s.Frame == nil {
			t.Fatalf("status %+v", s)
		}
		for _, n := range []string{"contributions", "repos", "stocks"} {
			if testView(n).count() != 1 {
				t.Fatalf("%s fetched %d times", n, testView(n).count())
			}
		}
	})
}

// When the shown view goes off in the config, the first view that is on shows, with a full refresh.
func TestViewGoesOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "agents", "contributions")
		r.hooked()
		r.run(t)
		r.at(10 * time.Second)
		r.do(Command{Do: "next"})
		r.at(time.Minute)
		r.writeViews(t, "agents")
		r.do(Command{Do: "config"})
		r.at(4 * time.Minute)
		r.wantTimes(t, 0, 10*time.Second, time.Minute)
		if s := r.sendAt(t, time.Minute); !s.o.Full || r.last(t).View != "agents" || !r.sawView("contributions") {
			t.Fatalf("send %+v, status %+v", s, r.last(t))
		}
	})
}

// The fetch command makes the view again, so it fetches at once (after a new stock key).
func TestFetchCommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "agents", "stocks")
		r.hooked()
		r.run(t)
		r.at(time.Minute)
		old := testView("stocks")
		r.do(Command{Do: "fetch", View: "stocks"})
		if v := testView("stocks"); v == old || v.count() != 1 || old.count() != 1 {
			t.Fatalf("fetches: old %d, new %d", old.count(), v.count())
		}
		r.wantTimes(t, 0)
	})
}

// A quiet night on the mashup: a fetch with the same data sends nothing, because the agent rows keep the paint time
// of the last agent tick or change. An agent change still sends.
func TestMashupQuietNight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.tu.list = []agents.Agent{ag("a", "done", time.Minute)} // no agent tick
		r.views(t, "mashup")
		testView("repos").every = 15 * time.Minute
		r.run(t)
		r.at(40 * time.Minute)
		r.wantTimes(t, 0)
		r.tu.add(ag("b", "done", 0))
		r.fire()
		r.at(41 * time.Minute)
		r.wantTimes(t, 0, 40*time.Minute)
	})
}

// A view made again (a new config entry, a new stock key) counts as ready: it paints with no data until its first
// fetch ends, so the NEEDS YOU overlay and its chirp do not wait for that fetch.
func TestRemadeViewDoesNotHoldFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "stocks")
		r.hooked()
		r.run(t)
		testView("stocks").gate = make(chan struct{}) // the view made again waits in its first fetch
		r.at(time.Minute)
		r.do(Command{Do: "fetch", View: "stocks"})
		r.tu.add(ag("x", "needs_input", 0))
		r.fire()
		r.at(2 * time.Minute) // the fetch limit (2 min) ends the gated fetch at 3 min
		r.wantTimes(t, 0, time.Minute+20*time.Second)
		if s := r.sendAt(t, time.Minute+20*time.Second); !s.o.Chirp {
			t.Fatalf("overlay send %+v, want Chirp", s)
		}
	})
}

// When Run returns ErrNotMono, it sent nothing and its view runners end: no more gh or stock calls.
func TestNotMonoStopsTheViews(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.d.size.Scheme = 3
		r.views(t, "repos")
		r.run(t)
		r.at(3 * time.Hour)
		if n := testView("repos").count(); n != 1 {
			t.Fatalf("%d fetches, want 1", n)
		}
		if err := r.stop(); !errors.Is(err, display.ErrNotMono) {
			t.Fatalf("Run = %v, want ErrNotMono", err)
		}
		r.wantTimes(t)
	})
}

// A view that goes off gets a full refresh also when display.full_share is 1, which no share of pixels passes.
func TestViewGoesOffFullShareOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.views(t, "agents", "contributions")
		write := func(views string) {
			r.writeCfg(t, `{"display":{"full_share":1},"views":[`+views+`]}`)
		}
		write(`{"name":"agents","on":true},{"name":"contributions","on":true}`)
		r.hooked()
		r.run(t)
		r.at(10 * time.Second)
		r.do(Command{Do: "next"})
		r.at(time.Minute)
		write(`{"name":"agents","on":true}`)
		r.do(Command{Do: "config"})
		if s := r.sendAt(t, time.Minute); !s.o.Full {
			t.Fatalf("send %+v, want Full", s)
		}
	})
}
