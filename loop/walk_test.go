package loop

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/buttons"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/views"
)

// walkNone is None of spec/tla/Loop.tla: no timer, or a frame with no content.
const walkNone = 99

// walkFrame is a frame of the model: the content, the wait number of the waiting agent, the overlay and the size.
type walkFrame [4]int

// walkState is one line of testdata/walks.txt.gz: the step, and the state of the model after it (Line in Walk.tla).
// The times are in steps of 10 s.
type walkState struct {
	act                                                     string
	ver, waits, waitN                                       int
	shown                                                   walkFrame
	lsize, everSent, waiting, fails                         int
	retryLeft, gapLeft, tryLeft, tryAfter, sendLeft, wakeAt int
	inflight                                                string
	shownOv, shownWt                                        int
	sleeps, awake, wakeWait                                 int
	reach, missed                                           int
}

// walkDisplay holds each Send until the test gives its result, so an event can come while a frame is in flight.
type walkDisplay struct {
	fakeDisplay
	l        *loop
	inflight bool
	frame    walkFrame // the frame in flight
	shown    walkFrame // the frame on the panel
	result   chan string
	wakeWait bool // the last pass got ErrAsleep
	gone     bool // the panel is out of reach: a failed try does not find it
}

// Send to an asleep panel gives [display.ErrAsleep] at once. Else it waits for "ok", "size" (the display has another
// size), "fail" or "lost" (the panel shows the frame, but the answer is lost). It ends with the context too.
func (d *walkDisplay) Send(ctx context.Context, f display.Frame, _ display.SendOptions) (display.Sent, error) {
	if !d.Awake() {
		d.wakeWait = true
		return display.Sent{}, display.ErrAsleep
	}
	d.frame = d.label(ctx, f)
	d.inflight = true
	defer func() { d.inflight = false }()
	select {
	case <-ctx.Done():
		return display.Sent{}, ctx.Err()
	case r := <-d.result:
		time.Sleep(1) // a try takes time: lastTry is after lastSent
		switch r {
		case "size":
			d.size = walkSizes[1]
			return display.Sent{}, display.ErrSize
		case "ok", "lost":
			d.shown = d.frame
		}
		if d.gone {
			return display.Sent{}, ble.ErrNotFound
		}
		if r != "ok" {
			return display.Sent{}, errors.New("the link is lost")
		}
		return display.Sent{MV: 3730, Seen: time.Now()}, nil
	}
}

// walkSizes are the display sizes 1 and 2 of the model. The real display has size 1. Small ones paint fast.
var walkSizes = map[int]display.Size{1: {Width: 200, Height: 200}, 2: {Width: 152, Height: 152}}

// label gives the model frame of f, from the agent model that the loop painted. A stop frame has no content.
func (d *walkDisplay) label(ctx context.Context, f display.Frame) walkFrame {
	sz := 2
	if f.Idx.Bounds().Size() == (image.Point{X: walkSizes[1].Width, Y: walkSizes[1].Height}) {
		sz = 1
	}
	if _, stop := ctx.Deadline(); stop { // only stopAt sets a time limit
		return walkFrame{walkNone, 0, 0, sz}
	}
	w := walkFrame{0, 0, b2i(d.l.m.Overlay != nil), sz}
	for _, r := range d.l.m.Rows {
		if w[2] == 0 { // the overlay covers the content
			fmt.Sscanf(r.Agent.Name, "content %d", &w[0])
		}
		fmt.Sscanf(r.Agent.Name, "wait %d", &w[1])
	}
	return w
}

// TestSpecWalks does each step of the random walks of the model on the real loop, and compares the state after it.
// So the model cannot become different from the code with no sign. scripts/tlc-walks.sh writes the walks.
func TestSpecWalks(t *testing.T) {
	t.Parallel()
	walks := readWalks(t)
	seen := map[string]int{} // how often each kind of step ran
	for i, w := range walks {
		synctest.Test(t, func(t *testing.T) { runWalk(t, i, w, seen) })
		if t.Failed() {
			return
		}
	}
	for _, k := range []string{"change", "drop", "back", "silent", "poll", "advance", "trigger", "timer", "quit", "stop", "stopped ok",
		"stopped size", "stopped fail", "end ok", "end size", "end fail", "end lost", "sleep", "wake", "wakepass", "stopasleep", "advert", "backoff"} {
		if seen[k] < 5 {
			t.Errorf("the walks do %q %d times, want 5 or more", k, seen[k])
		}
	}
	t.Logf("%d walks, steps: %v", len(walks), seen)
}

// runWalk does the steps of one walk. The test calls loop.pass where Run does, so it controls the order of the events.
func runWalk(t *testing.T, walk int, steps []walkState, seen map[string]int) {
	// Step 1: make a loop with no goroutine of its own. The agent "a" always shows; "b" is there while it waits.
	ctx, cancel := context.WithCancel(context.Background())
	t0, n := time.Now(), 0
	d := &walkDisplay{result: make(chan string), shown: walkFrame{walkNone, 0, 1, 0}}
	d.size = walkSizes[steps[0].lsize]
	d.asleep = steps[0].awake == 0
	if steps[0].sleeps == 1 {
		d.sleep = time.Minute
	}
	old := t0.Add(-time.Hour).UnixNano()
	var waitAt int64
	prev := steps[0]
	list := func(context.Context) ([]agents.Agent, error) {
		l := []agents.Agent{{Window: "a", Name: fmt.Sprint("content ", prev.ver), State: "idle", StateAt: old}}
		if prev.waits == 1 {
			l = append(l, agents.Agent{Window: "b", Name: fmt.Sprint("wait ", prev.waitN), State: "needs_input", StateAt: waitAt})
		}
		return l, nil
	}
	quiet := log.New(io.Discard, "", 0)
	l := &loop{cfg: &config.File{Path: filepath.Join(t.TempDir(), "config.json")}, list: list, d: d,
		log: quiet, views: views.NewSet(t.TempDir(), make(chan string, 8), quiet), start: t0, awake: d.Awake()}
	d.l = l
	var wake time.Time // the timer of Run
	queued := true     // a trigger waits: it goes before the timer, so the timer has no meaning then
	woke := false      // the 1 s poll found a wake that no pass used yet
	pass := func(trig bool) {
		d.wakeWait = false
		go func() {
			now := time.Now()
			l.start, l.nextTick = now, now.Add(time.Hour) // no 5 min tick in the walks
			if err := l.pass(ctx, now, trig, false, ""); err != nil {
				t.Error(err)
			}
			if wake = l.wake(now); wake.Sub(now) >= listEvery { // the model does not count the 60 s and the 5 min
				wake = time.Time{}
			}
		}()
	}
	for i, s := range steps[1:] {
		// Step 2: do the step.
		kind := s.act
		switch s.act {
		case "change", "silent":
			queued = queued || s.act == "change"
			if s.waitN != prev.waitN {
				waitAt = time.Now().UnixNano()
			}
		case "advance": // some µs more for each step: a timer that is due in the model is due here too
			n++
			time.Sleep(time.Until(t0.Add(time.Duration(n) * (10*time.Second + time.Microsecond))))
		case "trigger", "timer", "poll":
			if s.act == "timer" && wake.After(time.Now()) {
				t.Fatalf("walk %d step %d: the timer is due in the model, but the loop waits %s more", walk, i+1, time.Until(wake))
			}
			queued = false
			pass(s.act == "trigger")
		case "advert":
			_, p := l.buttons(ctx, buttons.Report{Source: buttons.Advert, At: time.Now()})
			queued = queued || p
		case "sleep", "wake":
			d.setAsleep(s.awake == 0)
		case "wakepass":
			if !woke {
				t.Fatalf("walk %d step %d: the model wakes a send, but the poll of the loop found no wake", walk, i+1)
			}
			woke = false
			pass(false)
		case "stopasleep":
			stopCtx, end := context.WithTimeout(context.WithoutCancel(ctx), StopWait)
			defer end()
			if err := l.stopTry(stopCtx, time.Now()); !errors.Is(err, display.ErrAsleep) {
				t.Fatalf("walk %d step %d: stop frame to an asleep panel: %v", walk, i+1, err)
			}
		case "quit":
			cancel()
		case "stop":
			stopCtx, end := context.WithTimeout(context.WithoutCancel(ctx), StopWait) // one try of stopAt
			defer end()
			go l.stopTry(stopCtx, time.Now())
		case "end", "stopped":
			r := "fail"
			switch {
			case s.inflight != "none":
				r = "size"
			case s.everSent == 1 && s.act == "end" || s.act == "stopped" && s.shown[0] == walkNone && s.shown[3] != 0:
				r = "ok"
			case s.shown != prev.shown:
				r = "lost"
			}
			kind += " " + r
			d.gone = s.reach == 0
			d.result <- r
			time.Sleep(2) // longer than the sleep in Send
		}
		synctest.Wait()
		if !d.inflight && ctx.Err() == nil { // the 1 s poll of Run goes between the steps of 10 s
			woke = l.poll() || woke
		}
		prev = s
		seen[kind]++
		if s.missed > 1 {
			seen["backoff"]++
		}
		// Step 3: compare the state. After a quit only the panel counts.
		got, want := walkGot(d, wake), s
		if ctx.Err() != nil {
			got, want = walkState{shown: d.shown, inflight: got.inflight}, walkState{shown: s.shown, inflight: map[bool]string{true: "loop", false: "none"}[s.inflight != "none"]}
		}
		if queued {
			got.wakeAt, want.wakeAt = 0, 0
		}
		walkSame(&got, &want)
		if got != want {
			t.Errorf("walk %d step %d (%s):\ncode  %+v\nmodel %+v", walk, i+1, kind, got, want)
			break
		}
	}
	// Step 4: end a send that is still in flight, also one of the stop frame.
	cancel()
	if synctest.Wait(); d.inflight {
		d.result <- "fail"
		time.Sleep(2)
	}
}

// walkGot reads the state of the loop in the terms of the model.
func walkGot(d *walkDisplay, wake time.Time) walkState {
	l, now := d.l, time.Now()
	left := func(t time.Time) int { // steps of 10 s from now until t; 0 when t passed
		return max(0, int(math.Round(t.Sub(now).Seconds()/10)))
	}
	gap := time.Duration(l.c.Display.RefreshGapS) * time.Second
	s := walkState{shown: d.shown, lsize: 2, everSent: b2i(l.last != nil), waiting: b2i(l.waiting), fails: l.retry.Fails,
		retryLeft: left(l.retry.At), gapLeft: left(l.lastSent.Add(gap)), tryLeft: left(l.lastTry.Add(l.roundWait(gap))),
		missed:   min(l.retry.Missed, 5), // the model stops at the longest wait: 30 s doubles to 5 min in 5
		tryAfter: b2i(l.lastTry.After(l.lastSent)), sendLeft: left(l.sendAt), wakeAt: left(wake), inflight: "none",
		shownOv: b2i(l.shown.Overlay != nil), shownWt: b2i(l.shown.Counts[agents.NeedsYou] > 0),
		sleeps: b2i(d.SleepTime() > 0), awake: b2i(d.Awake()), wakeWait: b2i(d.wakeWait)}
	if d.size == walkSizes[1] {
		s.lsize = 1
	}
	if wake.IsZero() {
		s.wakeAt = walkNone
	}
	if d.inflight {
		s.inflight = "loop"
	}
	return s
}

// walkSame clears the fields that have no meaning in the state, in both.
func walkSame(got, want *walkState) {
	want.act, want.ver, want.waits, want.waitN, want.reach = "", 0, 0, 0, 0
	for _, s := range []*walkState{got, want} {
		if s.waiting == 0 || s.inflight != "none" {
			s.sendLeft = 0
		}
		if s.inflight != "none" {
			s.wakeAt = walkNone // Run sets the timer after the pass
		}
		if s.tryAfter == 0 {
			s.tryLeft = 0
		}
	}
}

// readWalks reads testdata/walks.txt.gz, one slice for each walk. Its first line is the hash of the model.
func readWalks(t *testing.T) [][]walkState {
	t.Helper()
	// Step 1: check that the walks are of the model now.
	h := sha256.New()
	for _, f := range []string{"Loop.tla", "Walk.tla"} {
		b, err := os.ReadFile(filepath.Join("..", "spec", "tla", f))
		if err != nil {
			t.Fatal(err)
		}
		h.Write([]byte(strings.ReplaceAll(string(b), "\r", "")))
	}
	f, err := os.Open(filepath.Join("testdata", "walks.txt.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(z)
	if sc.Scan(); sc.Text() != fmt.Sprintf("%x", h.Sum(nil)) {
		t.Fatal("the model changed after the walks: run scripts/tlc-walks.sh")
	}
	// Step 2: read the states. Each walk begins with the line of its first state.
	var walks [][]walkState
	for sc.Scan() {
		var s walkState
		if _, err := fmt.Sscan(sc.Text(), &s.act, &s.ver, &s.waits, &s.waitN, &s.shown[0], &s.shown[1], &s.shown[2],
			&s.shown[3], &s.lsize, &s.everSent, &s.waiting, &s.fails, &s.retryLeft, &s.gapLeft, &s.tryLeft, &s.tryAfter,
			&s.sendLeft, &s.wakeAt, &s.inflight, &s.shownOv, &s.shownWt, &s.sleeps, &s.awake, &s.wakeWait, &s.reach, &s.missed); err != nil {
			t.Fatalf("%q: %v", sc.Text(), err)
		}
		if s.act == "start" {
			walks = append(walks, nil)
		}
		walks[len(walks)-1] = append(walks[len(walks)-1], s)
	}
	return walks
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
