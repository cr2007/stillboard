package views

import (
	"context"
	"errors"
	"image"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/config"
)

// fake is a data view that records its fetches. Its Next is every after the last fetch (now when every is 0).
type fake struct {
	name  string
	cfg   config.View
	every time.Duration
	err   error

	mu      sync.Mutex
	fetches []time.Time
	last    time.Time
	dead    bool          // the fetch context had no deadline
	carried View          // the view that Carry took data from
	stale   bool          // Stale was called, with no Carry after it
	took    int           // the fetches of the old view at the last Carry
	gate    chan struct{} // nil, or a fetch waits until it closes
}

func (f *fake) Carry(old View) {
	n := old.(*fake).count()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.carried, f.took, f.stale = old, n, false
}

func (f *fake) Stale() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stale = true
}

func (f *fake) from() View {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.carried
}

func (f *fake) Fetch(ctx context.Context, now time.Time) error {
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := ctx.Deadline(); !ok {
		f.dead = true
	}
	f.fetches, f.last = append(f.fetches, now), now
	return f.err
}

func (f *fake) Next(now time.Time) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.last.IsZero() {
		return time.Time{}
	}
	return f.last.Add(f.every)
}

func (f *fake) Bar(time.Time) (string, string) { return f.name, "" }

func (f *fake) Paint(c *screen.Canvas, box image.Rectangle, _ time.Time) {
	c.Fill(box, screen.Black, 0)
}

func (f *fake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.fetches)
}

// rig records the views that the makers made and the triggers.
type rig struct {
	mu    sync.Mutex
	made  []*fake
	every time.Duration
	err   error
	gate  chan struct{} // given to each fake made after it is set
	trig  chan string
	log   strings.Builder
	set   *Set
}

func newRig(t *testing.T) *rig {
	r := &rig{trig: make(chan string, 16), every: 15 * time.Minute}
	mk := func(cfg config.View, dir string) View {
		if dir != "/cfg" {
			t.Errorf("dir %q", dir)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		f := &fake{name: cfg.Name, cfg: cfg, every: r.every, err: r.err, gate: r.gate}
		r.made = append(r.made, f)
		return f
	}
	old := makers
	makers = map[string]Maker{"contributions": mk, "repos": mk, "stocks": mk}
	t.Cleanup(func() { makers = old })
	r.set = NewSet("/cfg", r.trig, log.New(&syncWriter{b: &r.log, mu: &r.mu}, "", 0))
	return r
}

type syncWriter struct {
	b  *strings.Builder
	mu *sync.Mutex
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

// views gives the config list with the named views on.
func views(on ...string) []config.View {
	c, err := config.Parse([]byte(`{}`))
	if err != nil {
		panic(err)
	}
	for i := range c.Views {
		c.Views[i].On = false
		for _, n := range on {
			if c.Views[i].Name == n {
				c.Views[i].On = true
			}
		}
	}
	return c.Views
}

func (r *rig) view(name string) *fake {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.made) - 1; i >= 0; i-- {
		if r.made[i].name == name {
			return r.made[i]
		}
	}
	return nil
}

func (r *rig) triggers() []string {
	var got []string
	for {
		select {
		case n := <-r.trig:
			got = append(got, n)
		default:
			return got
		}
	}
}

// A view that is on fetches at once, then at its Next. Each fetch sends its name to the loop.
func TestRunFetchesAtNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := newRig(t)
		if r.set.Ready("repos") {
			t.Fatal("ready before Sync")
		}
		r.set.Sync(ctx, views("agents", "repos"))
		synctest.Wait()
		v := r.view("repos")
		if v == nil || v.count() != 1 || !r.set.Ready("repos") {
			t.Fatalf("view %+v, ready %v", v, r.set.Ready("repos"))
		}
		if r.view("stocks") != nil || r.view("contributions") != nil {
			t.Fatal("a view that is off was made")
		}
		if got := r.triggers(); len(got) != 1 || got[0] != "repos" {
			t.Fatalf("triggers %v", got)
		}
		time.Sleep(15*time.Minute - time.Second)
		synctest.Wait()
		if v.count() != 1 {
			t.Fatalf("%d fetches before Next", v.count())
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if v.count() != 2 || len(r.triggers()) != 1 {
			t.Fatalf("%d fetches at Next", v.count())
		}
		if v.dead {
			t.Fatal("a fetch had no deadline")
		}
	})
}

// A view that goes off stops; a view whose entry changes is made again; the same entry keeps its view.
func TestSyncStopsAndRemakes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := newRig(t)
		vs := views("repos", "stocks")
		r.set.Sync(ctx, vs)
		synctest.Wait()
		repos, stocks := r.view("repos"), r.view("stocks")
		r.set.Sync(ctx, views("repos", "stocks")) // the same entries
		synctest.Wait()
		if r.view("repos") != repos || r.view("stocks") != stocks {
			t.Fatal("the same entry made a new view")
		}
		vs = views("stocks")
		vs[3].Tickers = []string{"AAPL"}
		r.set.Sync(ctx, vs)
		if !r.set.Ready("stocks") {
			t.Fatal("a view made again waits for its first fetch")
		}
		synctest.Wait()
		if r.set.View("repos", Agents{}) != nil || r.set.Ready("repos") {
			t.Fatal("repos is off but still there")
		}
		if v := r.view("stocks"); v == stocks || v.carried != stocks || len(v.cfg.Tickers) != 1 || v.count() != 1 {
			t.Fatalf("stocks with new tickers: %+v", v)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if repos.count() != 1 || stocks.count() != 1 {
			t.Fatalf("a stopped view fetched: repos %d, stocks %d", repos.count(), stocks.count())
		}
	})
}

// While the mashup is on, the data views that it shows run, also when they are off.
func TestSyncMashup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := newRig(t)
		if r.set.Ready("mashup") {
			t.Fatal("the mashup is ready before Sync")
		}
		// the fetches wait at a gate: the runners start at once, so a free fetch could end before this check
		r.gate = make(chan struct{})
		r.set.Sync(ctx, views("mashup"))
		synctest.Wait()
		if r.set.Ready("mashup") {
			t.Fatal("the mashup is ready before its views fetched")
		}
		close(r.gate)
		synctest.Wait()
		for _, n := range []string{"contributions", "repos", "stocks"} {
			if r.view(n) == nil {
				t.Fatalf("%s does not run", n)
			}
		}
		if !r.set.Ready("mashup") || !r.set.Ready("agents") {
			t.Fatal("not ready after the fetches")
		}
		m, ok := r.set.View("mashup", Agents{}).(*Mashup)
		if !ok || m.Names != [4]string{"agents", "contributions", "repos", "stocks"} || m.Parts[1] != r.view("contributions") {
			t.Fatalf("mashup %+v", m)
		}
		if !r.set.Shows("mashup", "repos") || !r.set.Shows("mashup", "agents") || r.set.Shows("repos", "stocks") || !r.set.Shows("repos", "repos") {
			t.Fatal("Shows")
		}
	})
}

// A toggle of a view that the mashup shows keeps its view: no new fetch (stocks has 25 calls a day).
func TestSyncToggleKeepsView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := newRig(t)
		r.set.Sync(ctx, views("mashup", "stocks"))
		synctest.Wait()
		stocks := r.view("stocks")
		r.set.Sync(ctx, views("mashup"))
		synctest.Wait()
		r.set.Sync(ctx, views("mashup", "stocks"))
		synctest.Wait()
		if v := r.view("stocks"); v != stocks || v.count() != 1 {
			t.Fatalf("a toggle made the view again: %d fetches", v.count())
		}
	})
}

// A view whose Next stays in the past after a fetch does not fetch in a tight loop.
func TestRunNoSpin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := newRig(t)
		r.every = -time.Hour
		r.set.Sync(ctx, views("repos"))
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if n := r.view("repos").count(); n > 11 {
			t.Fatalf("%d fetches in 10 minutes", n)
		}
	})
}

// A timer stops while the machine sleeps. The runner reads the wall clock again each minute, so a fetch that came due
// in a sleep starts within 1 minute after the wake, not a whole sleep late.
func TestRunAfterSleep(t *testing.T) {
	var slept atomic.Int64
	old := clock
	clock = func() time.Time { return time.Now().Round(0).Add(time.Duration(slept.Load())) }
	defer func() { clock = old }()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := newRig(t)
		r.every = 24 * time.Hour
		r.set.Sync(ctx, views("stocks"))
		synctest.Wait()
		time.Sleep(time.Hour + 30*time.Second)
		slept.Store(int64(23 * time.Hour)) // the wall clock moves 23 h; the timers do not
		time.Sleep(time.Minute)
		synctest.Wait()
		if n := r.view("stocks").count(); n != 2 {
			t.Fatalf("%d fetches, want 2", n)
		}
	})
}

// A failed fetch still ends the wait for the first frame; the log line hides keys.
func TestRunFetchError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := newRig(t)
		r.err = errors.New(`Get "https://www.alphavantage.co/query?function=TIME_SERIES_DAILY&symbol=AAPL&apikey=DEMO1234KEY5678": dial tcp: no route`)
		r.set.Sync(ctx, views("stocks"))
		synctest.Wait()
		if !r.set.Ready("stocks") || len(r.triggers()) != 1 {
			t.Fatal("a failed fetch is not ready or sent no trigger")
		}
		r.mu.Lock()
		l := r.log.String()
		r.mu.Unlock()
		if strings.Contains(l, "DEMO1234KEY5678") || !strings.Contains(l, "stocks: ") {
			t.Fatalf("log %q", l)
		}
	})
}

// Restart makes a view again, so it fetches at once.
func TestRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := newRig(t)
		r.set.Sync(ctx, views("stocks"))
		synctest.Wait()
		old := r.view("stocks")
		r.set.Restart(ctx, "stocks")
		r.set.Restart(ctx, "repos") // not running: nothing to do
		synctest.Wait()
		if v := r.view("stocks"); v == old || v.count() != 1 || r.view("repos") != nil || v.carried != old || !v.stale {
			t.Fatalf("restart: %+v", v)
		}
	})
}

// A fetch that still runs at an edit or a "Fetch now" can store answers that cost a request. The new view takes them
// before its first fetch, also after a second edit, and a restart stays stale.
func TestRemakeWaitsForOldFetch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := newRig(t)
		gate := make(chan struct{})
		r.gate = gate
		r.set.Sync(ctx, views("stocks"))
		synctest.Wait()
		r.gate = nil
		old := r.view("stocks")
		r.set.Restart(ctx, "stocks")
		mid := r.view("stocks")
		vs := views("stocks")
		vs[3].Tickers = []string{"AAPL"}
		r.set.Sync(ctx, vs)
		v := r.view("stocks")
		synctest.Wait()
		if mid.from() != old || v.from() != mid || v.count() != 0 {
			t.Fatalf("before the old fetch ended: %d fetches", v.count())
		}
		close(gate)
		synctest.Wait()
		if mid.took != 1 || !mid.stale || mid.count() != 0 {
			t.Fatalf("restart: took %d, stale %v, %d fetches", mid.took, mid.stale, mid.count())
		}
		if v.count() != 1 {
			t.Fatalf("new view: %d fetches", v.count())
		}
	})
}

// The runners end with the context.
func TestRunStopsWithContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		r := newRig(t)
		r.set.Sync(ctx, views("repos", "stocks", "contributions"))
		synctest.Wait()
		cancel()
		synctest.Wait() // synctest fails the test when a goroutine of the bubble is left at the end
	})
}

func TestRegister(t *testing.T) {
	old := makers
	makers = map[string]Maker{}
	t.Cleanup(func() { makers = old })
	mk := func(config.View, string) View { return nil }
	Register("stocks", mk)
	if got := Built(); strings.Join(got, ",") != "agents,stocks,mashup" {
		t.Fatalf("Built() = %v", got)
	}
	for _, name := range []string{"stocks", "agents", "mashup", "weather"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Register(%q) did not panic", name)
				}
			}()
			Register(name, mk)
		}()
	}
}

// The wall clock steps back 4 h after a fetch. The next fetch comes after the normal wait, not after the step too.
func TestRunClockStepBack(t *testing.T) {
	var step atomic.Int64
	old := clock
	clock = func() time.Time { return time.Now().Round(0).Add(time.Duration(step.Load())) }
	defer func() { clock = old }()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := newRig(t)
		r.every = time.Hour
		r.set.Sync(ctx, views("stocks"))
		synctest.Wait()
		step.Store(int64(-4 * time.Hour))
		time.Sleep(time.Hour + 2*time.Minute)
		synctest.Wait()
		if n := r.view("stocks").count(); n != 2 {
			t.Fatalf("%d fetches, want 2", n)
		}
	})
}
