package views

import (
	"context"
	"log"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/config"
)

const (
	fetchWait = 2 * time.Minute // a fetch that takes longer ends: a hung gh must not hold the first frame
	minGap    = time.Minute     // at least this between two fetches of one view, also when its Next is in the past
)

// Set runs the data views that the config needs, one goroutine each. The loop changes it; View, Ready and Shows are
// safe from any goroutine, so the app preview paints the views of the loop.
type Set struct {
	dir  string
	trig chan<- string // the name of a view after each of its fetches
	log  *log.Logger

	mu   sync.Mutex
	runs map[string]*run
	show []string // the quadrants of the mashup while it is on
}

// run is one running data view and its config entry.
type run struct {
	cfg   config.View
	v     View
	stop  context.CancelFunc
	done  chan struct{} // closed when the goroutine of the run ended
	ready atomic.Bool   // the first fetch ended, good or not, or the view was made again
}

// NewSet gives an empty set. dir is the folder of config.json. After each fetch, a runner sends the view name on trig.
func NewSet(dir string, trig chan<- string, log *log.Logger) *Set {
	return &Set{dir: dir, trig: trig, log: log, runs: map[string]*run{}}
}

// Sync runs the data views that are on or that an on mashup shows, and stops the others. A view whose entry changed
// (not only "on") is made again and is ready at once, so it holds no frame (the NEEDS YOU overlay). A view with a
// Carry method takes the data of the old one; another paints no data until its first fetch. The runners end with ctx.
func (s *Set) Sync(ctx context.Context, vs []config.View) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Step 1: find the quadrants of the mashup, and the data views that must run.
	need := map[string]config.View{}
	s.show = nil
	for _, v := range vs {
		if v.On && v.Name == "mashup" {
			s.show = v.Show
		}
	}
	for _, v := range vs {
		if makers[v.Name] != nil && (v.On || slices.Contains(s.show, v.Name)) {
			need[v.Name] = v
		}
	}
	// Step 2: stop the views that are not needed, and make the changed ones again.
	for name, r := range s.runs {
		v, ok := need[name]
		old := r.cfg
		old.On = v.On // a toggle of a view that the mashup shows is not a new entry
		switch {
		case !ok:
			r.stop()
			delete(s.runs, name)
		case !reflect.DeepEqual(v, old):
			r.stop()
			s.runs[name] = s.start(ctx, v, r, false)
		}
	}
	// Step 3: start the views that do not run yet.
	for name, v := range need {
		if s.runs[name] == nil {
			s.runs[name] = s.start(ctx, v, nil, false)
		}
	}
}

// Restart makes the running view name again, so it fetches all its data at once: the app calls it after a new stock
// key and for "Fetch now". A view with Carry and Stale methods keeps its data on the display until the answers come.
func (s *Set) Restart(ctx context.Context, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.runs[name]; r != nil {
		r.stop()
		s.runs[name] = s.start(ctx, r.cfg, r, true)
	}
}

// View gives the view to paint for name: a for "agents", the mashup, or a running data view. It gives nil when name
// has no view.
func (s *Set) View(name string, a Agents) View {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == "mashup" && s.show != nil {
		m := &Mashup{}
		for i, n := range s.show {
			m.Names[i], m.Parts[i] = n, s.view(n, a)
		}
		return m
	}
	return s.view(name, a)
}

// view gives the view of name for View, with no mashup. The caller holds s.mu.
func (s *Set) view(name string, a Agents) View {
	switch {
	case name == "agents":
		return a
	case s.runs[name] != nil:
		return s.runs[name].v
	}
	return nil
}

// Ready reports whether name can paint: the first fetch of a data view ended. Agents is always ready, and the mashup
// is ready when its data views are.
func (s *Set) Ready(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case name == "agents":
		return true
	case name == "mashup":
		if s.show == nil {
			return false
		}
		for _, n := range s.show {
			if r := s.runs[n]; r != nil && !r.ready.Load() {
				return false
			}
		}
		return true
	}
	r := s.runs[name]
	return r != nil && r.ready.Load()
}

// Shows reports whether the view cur paints the view name: name itself, or a quadrant of the mashup.
func (s *Set) Shows(cur, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cur == name || cur == "mashup" && slices.Contains(s.show, name)
}

// start makes the view of v and runs it until ctx ends or the run stops. prev is the run that the new one replaces, or
// nil; a view that replaces one is ready at once. stale makes the new view fetch all its data at once.
func (s *Set) start(ctx context.Context, v config.View, prev *run, stale bool) *run {
	ctx, stop := context.WithCancel(ctx)
	nv := makers[v.Name](v, s.dir)
	take := func() {
		if c, ok := nv.(interface{ Carry(View) }); ok && prev != nil {
			c.Carry(prev.v) // a config edit must not fetch all the data again (the free stock key allows 25 requests a day)
		}
		if f, ok := nv.(interface{ Stale() }); ok && stale {
			f.Stale()
		}
	}
	take() // at once, so a paint shows the data while the old run ends
	r := &run{cfg: v, v: nv, stop: stop, done: make(chan struct{})}
	r.ready.Store(prev != nil)
	go func() {
		defer close(r.done)
		if prev != nil {
			<-prev.done // its last fetch can still store answers that cost a request
			take()
		}
		r.loop(ctx, s.trig, s.log)
	}()
	return r
}

// clock gives the wall time to the runners. A test moves it as a sleep of the machine does.
var clock = time.Now

// loop waits for Next, fetches, and sends the view name to the loop, until ctx ends.
func (r *run) loop(ctx context.Context, trig chan<- string, log *log.Logger) {
	var last, from time.Time // from: the start of this wait on the monotonic clock
	var plan time.Duration   // the length of this wait when it began
	for ctx.Err() == nil {
		// Step 1: find the next fetch time, at least minGap after the last fetch.
		now := clock()
		next := r.v.Next(now)
		if !last.IsZero() && next.Before(last.Add(minGap)) {
			next = last.Add(minGap)
		}
		// Step 2: wait for it. A timer stops while the machine sleeps: wait 1 minute at most, then compare the wall
		// clock again (Round(0) drops the monotonic clock).
		d := next.Round(0).Sub(now.Round(0))
		if from.IsZero() {
			from, plan = time.Now(), d
		}
		d = min(d, plan-time.Since(from)) // a wall clock that steps back must not make the wait longer
		if d > 0 {
			t := time.NewTimer(min(d, time.Minute))
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			continue
		}
		// Step 3: fetch with a time limit, and log a masked error.
		from = time.Time{}
		fctx, cancel := context.WithTimeout(ctx, fetchWait)
		err := r.v.Fetch(fctx, clock())
		cancel()
		last = clock()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("%s: %s", r.cfg.Name, agents.Mask(err.Error())) // an error can hold a URL with the stock key
		}
		// Step 4: mark the view ready and tell the loop.
		r.ready.Store(true)
		select {
		case trig <- r.cfg.Name:
		case <-ctx.Done():
			return
		}
	}
}
