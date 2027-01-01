package display_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/board"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/loop"
)

// The stress test runs the real loop.Run with the real display.Link on a timed fake radio (stress_radio_test.go), in
// synctest time. It replays the event times of real sends. The rules, checked from the calls and from the glass:
//
//	R1 each change reaches the glass in time, and the glass shows a whole frame, the newest one at the end.
//	R2 from a picture to the start of the next data: at least the pause, but for an urgent change or a hold end.
//	R3 no idle link: a per_update link with nothing on it closes at the next poll, or at the first poll 5 s after the
//	   last due time of an early connect, and each good connect carries a frame.
//	R5 a frame holds the board of the time when its send starts.
//	R6 each press gives one action.
//	R7 one link at a time, no connect in a close or a scan, and the device lock is held for a link, else free.
//	R8 a sleeping panel gets a connect only for a send, and no idle link.
//	A send fails only when a connect, a login or a config read failed, or when another program has the lock.

const (
	pause     = 30 * time.Second // display.refresh_gap_s
	pressSkip = 10 * time.Second // a frame this soon after a green press skips the pause
	pollEvery = time.Second
	spare     = 5 * time.Second // R3: an early link waits this long after its due time
)

// row is one real send.
type row struct {
	after   time.Duration // from the end of the last send to the first event; below 0: no event, a tick made the send
	connect time.Duration
}

// stressCase is one run of the loop. Cases with the same name give one result.
type stressCase struct {
	name         string
	rows         []row
	within       time.Duration // R1: the most time from a change to its picture
	drop         stage         // in each row, one link drops in this stage
	extra        bool          // in each row, a second change up to 40 s after the first one
	held, sleepy bool
	slow         bool // each 4th connect takes 20 s and fails, a close takes 5 s, a ReadMSD 3 s
	press        bool
	each         func(b *bench, i int) // runs at the start of row i
}

// version is one state of the agents. The hold end of a NEEDS YOU agent is a version too: it opens the overlay.
type version struct {
	from   time.Time
	list   []agents.Agent
	urgent bool
}

// sendCall is one call of Link.Send.
type sendCall struct {
	painted time.Time // the start of the call, or of the call before it that gave ErrSize
	frame   display.Frame
	data    time.Time // the start of its first data
	picture time.Time // the time of its last picture
	version int       // from versionOf, after its first picture; -1: not known
	dropped bool      // a link dropped in it
	err     error
	end     time.Time
}

// bench is one run: the script, the panel and the records for the rules. mu guards all of it.
type bench struct {
	panel
	t    *testing.T
	c    stressCase
	lock string
	rng  *rand.Rand
	trig chan struct{}
	seen chan struct{} // a new picture

	mu        sync.Mutex
	list      []agents.Agent // the first one works or is done; its name is the number of the version
	versions  []version
	shown     int       // the version on the glass
	pictureAt time.Time // the last picture
	send      *sendCall // the last call
	good      *sendCall // the last good call with a picture
	based     time.Time // the end of the first good call
	sending   bool
	other     bool // another program has the device lock
	stopping  bool
	focused   int
	focusAt   time.Time
	faults    int
	holdEnd   time.Time // when the last NEEDS YOU wait that is long enough opens the overlay
	ended     int       // the holds that end with no overlay: an early connect for the overlay carries no frame then

	sends, failed int
	lat           []float64 // for each picture with a change: the seconds from its oldest change
}

// fault fails the test for a broken rule. A run prints its first 5 faults.
func (b *bench) fault(rule, format string, args ...any) {
	if b.faults++; b.faults <= 5 {
		b.t.Errorf("%s broken at %s: %s", rule, time.Now().Format("15:04:05.0"), fmt.Sprintf(format, args...))
	}
}

// change edits the agents, gives the board a new version and sends a tuios event. It gives the number of the version.
func (b *bench) change(urgent bool, edit func()) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if edit != nil {
		edit()
	}
	n, now := len(b.versions), time.Now()
	name := fmt.Sprintf("v%04d", n)
	b.list[0].Name, b.list[0].StateAt = name, now.UnixNano()
	for i := range b.list {
		if b.list[i].State == "needs_input" {
			b.list[i].Message = name // the overlay hides the rows
		}
	}
	b.versions = append(b.versions, version{now, slices.Clone(b.list), urgent})
	select {
	case b.trig <- struct{}{}:
	default:
	}
	return n
}

// work sets the state of the first agent: only a working agent gives ticks.
func (b *bench) work(on bool) {
	b.list[0].State, b.list[0].FinishedUnread = "done", true
	if on {
		b.list[0].State, b.list[0].FinishedUnread = "working", false
	}
}

// need opens a NEEDS YOU wait that the person ends after d. A wait of 20 s opens the overlay.
func (b *bench) need(d time.Duration) {
	b.mu.Lock()
	open := len(b.list) > 1
	b.mu.Unlock()
	if open {
		return
	}
	if d < agents.Hold {
		b.mu.Lock()
		b.ended++
		b.mu.Unlock()
	}
	b.change(true, func() {
		b.list = append(b.list, agents.Agent{Window: "n", Name: "n", State: "needs_input", StateAt: time.Now().UnixNano()})
	})
	if d > agents.Hold {
		b.mu.Lock()
		b.holdEnd = time.Now().Add(agents.Hold) // known before it comes: the loop can send at that very instant
		b.mu.Unlock()
		time.Sleep(agents.Hold)
		b.mu.Lock()
		b.versions = append(b.versions, version{time.Now(), slices.Clone(b.list), true})
		b.mu.Unlock()
		d -= agents.Hold
	}
	time.Sleep(d)
	b.change(false, func() { b.list = b.list[:1] })
}

// otherProgram holds the device lock for d, as soon as it is free.
func (b *bench) otherProgram(d time.Duration) {
	for {
		b.mu.Lock()
		if b.stopping {
			b.mu.Unlock()
			return
		}
		unlock, err := display.TryLock(b.lock)
		b.other = err == nil
		b.mu.Unlock()
		if err == nil {
			time.Sleep(d)
			b.mu.Lock()
			unlock()
			b.other = false
			b.mu.Unlock()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// later runs fn after a random time of up to d.
func (b *bench) later(d time.Duration, fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	time.AfterFunc(time.Duration(b.rng.Int64N(int64(d))), fn)
}

// aim lets a press come soon after a change of the link.
func (b *bench) aim() {
	if b.c.press && b.rng.Float64() < 0.3 {
		time.AfterFunc(time.Duration(b.rng.Int64N(int64(3*time.Second))), b.tap)
	}
}

// focus is the action of the green button.
func (b *bench) focus(context.Context, agents.Agent) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.focused, b.focusAt = b.focused+1, time.Now()
	if b.focused > b.press {
		b.fault("R6", "%d actions after %d presses", b.focused, b.press)
	}
	return nil
}

// newLink checks the rules for a connect that starts now.
func (b *bench) newLink() {
	switch l := b.link; {
	case l != nil && l.closing:
		b.fault("R7", "a connect in a close")
	case l != nil:
		b.fault("R7", "a connect while a link is open")
	}
	if b.scans > 0 {
		b.fault("R7", "a connect while the scan runs")
	}
	if b.sleep > 0 && !b.sending {
		b.fault("R8", "a connect to a sleeping panel with no send")
	}
	unlock, err := display.TryLock(b.lock)
	if err == nil {
		unlock()
	}
	if err == nil || b.other {
		b.fault("R7", "a connect without the device lock")
	}
}

// lockFree checks that the device lock is free when no link is open.
func (b *bench) lockFree(after string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.link != nil || b.other {
		return
	}
	unlock, err := display.TryLock(b.lock)
	if err != nil {
		b.fault("R7", "no link is open after %s, but the device lock is held", after)
		return
	}
	unlock()
}

// busy ends an idle time of the link: a frame or the close starts.
func (c *conn) busy() {
	b := c.b
	limit := max(c.due.Add(spare).Sub(c.free), 0) + pollEvery + b.msdTime // the last read can start just in time
	switch {
	case b.c.held:
		limit = math.MaxInt64
	case b.sleep > 0:
		limit = 0
	}
	idle := time.Since(c.free)
	known := !c.free.IsZero() && !c.lost // the link code learns of a drop at its next call
	if known && idle > limit {
		rule := "R3"
		if b.sleep > 0 {
			rule = "R8"
		}
		b.fault(rule, "the link was idle for %v, limit %v", idle, limit)
	}
}

// dataStarts checks the pause before the first data of s.
func (b *bench) dataStarts(s *sendCall) {
	if !s.data.IsZero() || b.stopping {
		return
	}
	s.data = time.Now()
	if b.good == nil || time.Since(b.good.picture) >= pause {
		return
	}
	urgent := s.painted.Sub(b.focusAt) < pressSkip || b.holdEnd.After(b.good.painted) && !b.holdEnd.After(s.painted)
	for _, v := range b.versions[b.good.version+1:] {
		urgent = urgent || v.urgent && !v.from.After(s.painted)
	}
	if !urgent {
		b.fault("R2", "data starts %v after the last picture", time.Since(b.good.picture))
	}
}

// versionOf gives the newest version whose board s shows, painted when s started. -1: s shows another board.
func (b *bench) versionOf(s *sendCall) int {
	for i, v := range slices.Backward(b.versions) {
		if v.from.After(s.painted) {
			continue
		}
		cv := screen.NewSize(s.frame.Canvas.Rect.Dx(), s.frame.Canvas.Rect.Dy(), false)
		board.Frame(cv, agents.Build(v.list, s.painted), s.painted, true, true)
		if display.Same(cv.Paletted, s.frame.Canvas) {
			return i
		}
		if v.from.Before(s.painted) {
			break // the versions before it ended before s started
		}
	}
	return -1
}

// paint ends a refresh: the glass shows the rectangle r of the frame of s, unless the panel restarted since number
// glass. It checks what the glass shows.
func (b *bench) paint(s *sendCall, r image.Rectangle, etag uint32, glass int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if glass != b.glasses {
		return
	}
	// Step 1: change the glass.
	p := s.frame.Idx
	if r == p.Rect {
		b.glass = &image.Paletted{Pix: make([]uint8, len(p.Pix)), Stride: p.Stride, Rect: p.Rect}
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(b.glass.Pix[b.glass.PixOffset(r.Min.X, y):b.glass.PixOffset(r.Max.X, y)], p.Pix[p.PixOffset(r.Min.X, y):])
	}
	b.etag = etag
	b.pictureAt, s.picture = time.Now(), time.Now()
	if b.stopping {
		return
	}
	if !display.Same(b.glass, p) {
		b.fault("R1", "the glass shows a mix of two frames")
	}
	if p.Rect.Dx() != b.size.Width || p.Rect.Dy() != b.size.Height {
		b.fault("R1", "a frame of %v on a panel of %d x %d", p.Rect, b.size.Width, b.size.Height)
	}
	// Step 2: find its version, and the time from each change that it shows first.
	if s.version < 0 {
		s.version = b.versionOf(s)
	}
	if s.version < b.shown {
		b.fault("R5", "a frame of a send at %s does not show the board of that time (version %d, on the glass %d)",
			s.painted.Format("15:04:05.0"), s.version, b.shown)
		s.version = b.shown
	}
	for i := b.shown + 1; i <= s.version; i++ {
		d := time.Since(b.versions[i].from)
		if i == b.shown+1 {
			b.lat = append(b.lat, d.Seconds())
		}
		limit := b.c.within
		if b.versions[i].urgent {
			limit -= pause
		}
		if d > limit {
			b.fault("R1", "version %d reached the glass after %v, limit %v", i, d, limit)
		}
	}
	b.shown = s.version
	select {
	case b.seen <- struct{}{}:
	default:
	}
}

// watched is the real Link for the loop. It records each send and checks the lock after each call.
type watched struct {
	*display.Link
	b *bench
}

// Send records one send.
func (w watched) Send(ctx context.Context, f display.Frame, o display.SendOptions) (display.Sent, error) {
	b := w.b
	b.mu.Lock()
	s := &sendCall{painted: time.Now(), frame: f, version: -1}
	if p := b.send; p != nil && errors.Is(p.err, display.ErrSize) && p.end.Equal(s.painted) {
		s.painted = p.painted // the loop paints the same board again at the new size
	}
	b.send, b.sending = s, true
	b.mu.Unlock()
	sent, err := w.Link.Send(ctx, f, o)
	b.mu.Lock()
	b.sending, s.err, s.end = false, err, time.Now()
	switch {
	case b.stopping:
	case err == nil:
		b.sends++
		if !b.resized && !display.Same(b.glass, f.Idx) { // a panel that restarts after the frame has an empty glass
			b.fault("R1", "a good send, but the glass shows another frame")
		}
		if b.good == nil {
			b.based = s.end
		}
		if !s.picture.IsZero() {
			b.good = s
		}
	case errors.Is(err, display.ErrSize), errors.Is(err, display.ErrAsleep):
	default:
		b.failed++
		if errors.Is(err, display.ErrInUse) && b.other {
			b.broken++
		}
		if b.failed > b.broken {
			b.fault("retry", "a send failed with no failed connect: %v", err)
		}
	}
	b.mu.Unlock()
	b.lockFree("a send")
	return sent, err
}

// Warm records the due time on the link, for R3.
func (w watched) Warm(ctx context.Context, due time.Time) error {
	err := w.Link.Warm(ctx, due)
	w.b.mu.Lock()
	defer w.b.mu.Unlock()
	if c := w.b.link; c != nil {
		c.due = due
		if now := time.Now(); now.After(due) {
			c.due = now
		}
	}
	return err
}

// Poll polls the link.
func (w watched) Poll() error {
	err := w.Link.Poll()
	w.b.lockFree("a poll")
	return err
}

// wait waits until the glass shows version v, or any new picture for v below 0. It reports false after the limit.
func (b *bench) wait(v int, limit time.Duration) bool {
	b.mu.Lock()
	from := b.pictureAt
	b.mu.Unlock()
	end := time.After(limit)
	for {
		b.mu.Lock()
		done := v >= 0 && b.shown >= v || v < 0 && b.pictureAt.After(from)
		b.mu.Unlock()
		if done {
			return true
		}
		select {
		case <-b.seen:
		case <-end:
			b.mu.Lock()
			defer b.mu.Unlock()
			b.fault("R1", "version %d is not on the glass %v after its change (it shows %d)", v, limit, b.shown)
			return false
		}
	}
}

// replay plays the rows: after each picture, the change comes at the real time. It reports false when one is lost.
func (b *bench) replay() bool {
	for i, r := range b.c.rows {
		b.mu.Lock()
		b.connectTime, b.drop = r.connect, b.c.drop
		next := b.pictureAt.Add(closeTime + r.after)
		b.mu.Unlock()
		if b.c.each != nil {
			b.c.each(b, i)
		}
		if r.after < 0 {
			if !b.wait(-1, 5*time.Minute+b.c.within) { // display.tick_min is 5
				return false
			}
			continue
		}
		time.Sleep(time.Until(next))
		ticks := i+1 < len(b.c.rows) && b.c.rows[i+1].after < 0
		v := b.change(false, func() { b.work(ticks) })
		if b.c.extra {
			b.later(40*time.Second, func() { b.change(false, nil) })
		}
		if !b.wait(v, b.c.within) {
			return false
		}
	}
	return true
}

// result is the JSON line of a case.
type result struct {
	Case     string  `json:"case"`
	Sends    int     `json:"sends"`    // the good sends
	Count    int     `json:"count"`    // the pictures that show a change
	P50      float64 `json:"p50"`      // seconds from the oldest change of a picture to the picture
	P95      float64 `json:"p95"`      // the same
	Mean     float64 `json:"mean"`     // the same
	LinkOn   float64 `json:"link_on"`  // the share of the time from the start of a connect to the end of its close
	Connects int     `json:"connects"` // with the failed ones
	Failed   int     `json:"failed"`   // the failed tries of a send

	lat        []float64
	link, wall time.Duration
	presses    map[string]int // by the state of the link
}

// launch runs the real loop with the real link on the radio of case c, in a synctest bubble. stop quits it and gives its
// error. Read out, its log, after stop.
func launch(t *testing.T, c stressCase, seed uint64) (b *bench, out *bytes.Buffer, stop func() error) {
	t.Helper()
	dir, start := t.TempDir(), time.Now()
	b = &bench{t: t, c: c, lock: filepath.Join(dir, "run", "device.lock"), rng: rand.New(rand.NewPCG(seed, 1)),
		trig: make(chan struct{}, 1), seen: make(chan struct{}, 1), shown: -1}
	b.panel = panel{size: display.Size{Width: 296, Height: 128, Buttons: true}, connectTime: c.rows[0].connect,
		closeTime: closeTime, freeAt: start, pubAt: start, phases: map[string]int{}}
	if c.sleepy {
		b.sleep, b.hold = 2*time.Minute, 40*time.Second // awake for the whole pause: an early connect could come
	}
	if c.slow {
		b.closeTime, b.msdTime = 5*time.Second, 3*time.Second
	}
	b.list = []agents.Agent{{Window: "a"}}
	b.work(c.rows[0].after < 0)
	if c.press { // green always has a pane to focus, and an errored agent opens no overlay
		for _, w := range []string{"e1", "e2"} {
			b.list = append(b.list, agents.Agent{Window: w, Name: w, State: "errored", StateAt: start.UnixNano()})
		}
	}
	b.change(false, nil)
	if err := display.SaveSize(filepath.Join(dir, "display.json"), b.size, b.sleep, b.hold); err != nil {
		t.Fatal(err)
	}
	cfg := &config.File{Path: filepath.Join(dir, "config.json")}
	if c.held {
		if err := os.WriteFile(cfg.Path, []byte(`{"display":{"mode":"held"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := display.NewLink(dir, b.lock)
	link.SetRadio(b.open, b.dial, b.scan)
	list := func(context.Context) ([]agents.Agent, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		return slices.Clone(b.list), nil
	}
	out = &bytes.Buffer{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- loop.Run(ctx, cfg, list, b.focus, b.trig, watched{link, b}, log.New(out, "", log.Ltime), nil)
	}()
	return b, out, sync.OnceValue(func() error { cancel(); return <-done })
}

// play runs the loop for case c in a synctest bubble, checks the rules and adds its numbers to r.
func play(t *testing.T, c stressCase, seed uint64, r *result, mu *sync.Mutex) {
	// Step 1: run the loop and replay the sends.
	defer time.Sleep(time.Minute) // a call that wrong code left behind ends in the bubble
	start := time.Now()
	b, out, stop := launch(t, c, seed)
	good := b.wait(0, c.within) && b.replay()
	b.mu.Lock()
	mu.Lock()
	r.Sends, r.Connects, r.Failed = r.Sends+b.sends, r.Connects+b.connects, r.Failed+b.failed
	r.lat = append(r.lat, b.lat[min(1, len(b.lat)):]...) // not the first board
	r.link, r.wall = r.link+b.linkTime, r.wall+time.Since(start)
	if b.link != nil {
		r.link += time.Since(b.link.start)
	}
	mu.Unlock()
	b.mu.Unlock()
	// Step 2: a last change after all the others, then a quiet time.
	if good {
		time.Sleep(5 * time.Minute) // the scripts of each end
		b.mu.Lock()
		b.drop = ""
		b.mu.Unlock()
		b.wait(b.change(false, nil), c.within)
		time.Sleep(2 * time.Minute)
	}
	synctest.Wait()
	b.mu.Lock()
	b.stopping = true
	b.mu.Unlock()
	err := stop()
	b.lockFree("the end")
	// Step 3: the rules for the whole run.
	b.mu.Lock()
	defer b.mu.Unlock()
	cut := c.slow && errors.Is(err, context.DeadlineExceeded) // the 40 s for the stop frame end in a slow connect
	if err != nil && !cut || b.link != nil || b.scans > 0 {
		b.fault("R7", "the loop ended with error %v, open link %t, %d scans", err, b.link != nil, b.scans)
	}
	if last := len(b.versions) - 1; b.shown != last {
		b.fault("R1", "the glass shows version %d at the end, want %d", b.shown, last)
	}
	if b.focused != b.press {
		b.fault("R6", "%d actions for %d presses (%v)", b.focused, b.press, b.phases)
	}
	slowPoll := c.slow // the polls of 3 s can hold back the frame until the link closes again
	if b.empty > b.ended && !slowPoll {
		b.fault("R3", "%d good connects carried no frame, want at most %d", b.empty, b.ended)
	}
	if c.drop != "" && b.dropped < len(c.rows)/4 {
		t.Errorf("%d links dropped in %d rows: the case tests too little", b.dropped, len(c.rows))
	}
	mu.Lock()
	for k, n := range b.phases {
		r.presses[k] += n
	}
	mu.Unlock()
	if t.Failed() {
		lines := strings.Split(out.String(), "\n")
		t.Logf("the first lines of the log:\n%s", strings.Join(lines[:min(len(lines), 60)], "\n"))
	}
}

// noKeys sets a temp home folder, so that a test never reads the key files of the person.
func noKeys(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
}

// realSends reads the times of the real sends. The connect time is the total time less the other stages.
func realSends(t *testing.T) []row {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "sends.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []row
	for line := range strings.Lines(string(raw)) {
		f := strings.Fields(line)
		if len(f) != 3 { // the comment and the starts of the runs
			continue
		}
		total, err := strconv.ParseFloat(f[2], 64)
		if err != nil {
			t.Fatal(err)
		}
		rest := loginTime + configTime + partialData + partialPanel + closeTime
		if f[1] == "full" {
			rest = loginTime + configTime + fullData + fullPanel + closeTime
		}
		r := row{after: -1, connect: max(time.Second, time.Duration(total*float64(time.Second))-rest)}
		if s, err := strconv.Atoi(f[0]); err == nil {
			r.after = time.Duration(s) * time.Second
		}
		rows = append(rows, r)
	}
	return rows
}

// TestStress replays more than 1000 sends (about 200 with -short) in parallel runs and prints one JSON line for each
// case: "go test ./display -run TestStress -v | sed -n 's/.*stress {/{/p'".
func TestStress(t *testing.T) {
	// Step 1: the cases. Each one takes the next real sends.
	noKeys(t)
	all := realSends(t)
	at := 0
	take := func(n int) []row {
		if testing.Short() {
			n = max(n/8, 4)
		}
		rows := make([]row, n)
		for i := range rows {
			rows[i] = all[(at+i)%len(all)]
		}
		at += n
		return rows
	}
	var cases []stressCase
	add := func(c stressCase) { cases = append(cases, c) }
	const usual = 100 * time.Second // the rest of a send, the pause and a send, with the slowest real connects
	for range 8 {
		add(stressCase{name: "plain", rows: take((len(all) + 7) / 8), within: usual})
	}
	add(stressCase{name: "changes", rows: take(40), within: usual, extra: true})
	for _, s := range []stage{inConnect, inLogin, inConfig, inData, inPanel, inIdle, inClose} {
		add(stressCase{name: "drop " + string(s), rows: take(16), within: usual + time.Minute, drop: s, extra: true})
	}
	add(stressCase{name: "drop idle held", rows: take(16), within: usual + time.Minute, drop: inIdle, extra: true, held: true})
	add(stressCase{name: "slow", rows: take(24), within: usual + 2*time.Minute, slow: true, extra: true})
	for range 4 {
		add(stressCase{name: "press", rows: take(20), within: usual, press: true, each: func(b *bench, _ int) {
			b.later(40*time.Second, b.tap)
		}})
	}
	add(stressCase{name: "needs you", rows: take(24), within: usual, each: func(b *bench, i int) {
		d := 45 * time.Second
		if i%2 == 1 {
			d = 12 * time.Second // it ends in the hold
		}
		b.later(30*time.Second, func() { b.need(d) })
	}})
	add(stressCase{name: "size", rows: take(16), within: usual + 30*time.Second, extra: true, each: func(b *bench, i int) {
		if i%4 != 1 {
			return
		}
		b.later(40*time.Second, b.resize)
	}})
	add(stressCase{name: "sleep", rows: take(16), within: usual + 6*time.Minute, extra: true, sleepy: true})
	add(stressCase{name: "away", rows: take(12), within: usual + 13*time.Minute, extra: true, each: func(b *bench, i int) {
		if i%6 != 2 {
			return
		}
		b.later(40*time.Second, func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.goneFrom, b.goneTo = time.Now(), time.Now().Add(10*time.Minute)
		})
	}})
	add(stressCase{name: "lock", rows: take(16), within: usual + 9*time.Minute, extra: true, each: func(b *bench, i int) {
		if i%4 == 1 {
			b.later(40*time.Second, func() { b.otherProgram(3 * time.Minute) })
		}
	}})
	// Step 2: run them.
	var mu sync.Mutex
	var results []*result
	t.Run("runs", func(t *testing.T) {
		for i, c := range cases {
			if len(results) == 0 || results[len(results)-1].Case != c.name {
				results = append(results, &result{Case: c.name, presses: map[string]int{}})
			}
			r := results[len(results)-1]
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) { play(t, c, uint64(i), r, &mu) })
			})
		}
	})
	// Step 3: the numbers.
	total := 0
	for _, r := range results {
		total += r.Sends
		r.Count = len(r.lat)
		if r.Count == 0 {
			t.Fatalf("%s: no picture", r.Case)
		}
		slices.Sort(r.lat)
		sum := 0.0
		for _, s := range r.lat {
			sum += s
		}
		round := func(f float64) float64 { return math.Round(f*1000) / 1000 }
		r.P50, r.P95 = round(r.lat[r.Count/2]), round(r.lat[r.Count*95/100])
		r.Mean, r.LinkOn = round(sum/float64(r.Count)), round(r.link.Seconds()/r.wall.Seconds())
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("stress %s", line)
		for _, k := range []string{"no link", "opens", "open", "closes"} {
			if r.Case == "press" && r.presses[k] < 3 && !testing.Short() {
				t.Errorf("%d presses in the state %q (%v): the case tests too little", r.presses[k], k, r.presses)
			}
		}
	}
	if total < 1000 && !testing.Short() {
		t.Errorf("%d sends, want 1000", total)
	}
}
