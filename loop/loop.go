// Package loop joins the tuios triggers, the board, the send policy, the chirp rule and the display.
package loop

import (
	"context"
	"errors"
	"image"
	"log"
	"strings"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/alert"
	"github.com/cr2007/stillboard/board"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
)

const (
	tickEvery = 5 * time.Minute
	downAfter = 5 * time.Minute // tuios down this long gives the notice frame
)

// StopWait is how long the quit can take from the signal. Run gives up the stop frame after it.
const StopWait = 45 * time.Second

// Display is what the loop needs of the display. *display.Link has these methods.
type Display interface {
	Size() display.Size
	Send(ctx context.Context, f display.Frame, o display.SendOptions) (display.Sent, error)
	Chirp(ctx context.Context) error
	SetVolume(ctx context.Context, v int) error
	Name() string
	Address() string
	Close() error
}

// Hook connects the app to the loop. Run with a nil Hook works as for "stillboard run".
type Hook struct {
	Status   func(Status)   // called on the loop goroutine when the status changes
	Commands <-chan Command // each runs on the loop goroutine
}

// Command is an action from the app.
type Command struct {
	Do     string // "send" and "full" send the board now, past the gap; "chirp", "volume"; "config" reads the config again
	Volume int    // for "volume": the buzzer duty, 1 to 50
}

// Status is what the loop reports to the hook.
type Status struct {
	Link          string // "idle" (no try yet), "connecting", "connected", "not_found", "failed"
	Busy          string // the command that runs now: "", "send", "full", "chirp", "volume"
	Err           string // the last failure, scrubbed; "" after a good try
	Name, Address string // of the last connect: show them only in the app window
	Mode          string // display.mode in use
	Size          display.Size
	Battery       display.Battery
	BatteryPct    int             // -1 when the chemistry is not known
	Frame         *image.Paletted // the last sent frame, as painted (not in panel orientation); nil before the first send
	FrameAt       time.Time       // its paint time
	Refresh       string          // "full", "partial", "unchanged"
	Secs          float64         // its send time
}

// Run watches, paints and sends until ctx ends, then sends the stop frame and closes d. It returns
// display.ErrNotMono at once for a display that is not monochrome, else nil.
// tuios sends no heartbeat after the subscribe ack: with every agent idle there is no pass, so a hung daemon
// keeps the last board with no notice.
func Run(ctx context.Context, cfg *config.File, list func(context.Context) ([]agents.Agent, error),
	triggers <-chan struct{}, d Display, log *log.Logger, hook *Hook) error {
	defer d.Close()
	l := &loop{cfg: cfg, list: list, d: d, log: log, start: time.Now(), hook: hook, st: Status{Link: "idle", BatteryPct: -1}}
	var cmds <-chan Command // nil: never ready
	if hook != nil {
		cmds = hook.Commands
	}
	timer := time.NewTimer(time.Hour)
	force := ""
	for trig := true; ; {
		now := time.Now()
		if err := l.pass(ctx, now, trig, force); err != nil {
			return err
		}
		if force != "" {
			l.st.Busy, force = "", ""
		}
		l.report()
		if w := l.wake(now); w.IsZero() {
			timer.Stop()
		} else {
			timer.Reset(time.Until(w)) // after a long send this can be in the past: the timer fires at once
		}
		select {
		case <-ctx.Done():
			l.stop(ctx)
			return nil
		case <-triggers:
			trig = true
		case <-timer.C:
			trig = false
		case c := <-cmds:
			trig = true
			force = l.command(ctx, c)
		}
	}
}

// command runs c. It gives "send" or "full" for the next pass to send at once, else "".
func (l *loop) command(ctx context.Context, c Command) string {
	if ctx.Err() != nil { // a quit: the stop frame comes next
		return ""
	}
	switch c.Do {
	case "config":
		l.cfg.Stale()
		return ""
	case "send", "full":
		l.st.Busy = c.Do
		return c.Do
	}
	l.st.Busy = c.Do
	l.connecting()
	var err error
	switch c.Do {
	case "chirp":
		err = l.d.Chirp(ctx)
	case "volume":
		l.cfg.Stale() // the app wrote alerts.volume before this command
		err = l.d.SetVolume(ctx, c.Volume)
		if err == nil {
			l.last = nil // the display restarted and shows its boot screen: the next pass sends the board in full
		}
	}
	l.st.Busy = ""
	if err != nil && ctx.Err() == nil {
		l.log.Printf("%s failed: %v", c.Do, err)
	}
	l.result(ctx, err)
	return ""
}

// connecting reports a try that starts.
func (l *loop) connecting() {
	if l.st.Link != "connected" {
		l.st.Link = "connecting"
	}
	l.report()
}

// result records the link state after a try.
func (l *loop) result(ctx context.Context, err error) {
	switch {
	case err == nil:
		l.st.Link, l.st.Err = "connected", ""
	case ctx.Err() != nil: // a quit, not a failure
	case errors.Is(err, ble.ErrNotFound):
		l.st.Link, l.st.Err = "not_found", err.Error()
	default:
		l.st.Link, l.st.Err = "failed", err.Error()
	}
}

// report gives the status to the hook when it changed.
func (l *loop) report() {
	if l.hook == nil {
		return
	}
	l.st.Mode, l.st.Size, l.st.Name, l.st.Address = l.c.Display.Mode, l.d.Size(), l.d.Name(), l.d.Address()
	if l.st != l.reported {
		l.reported = l.st
		l.hook.Status(l.st)
	}
}

type loop struct {
	cfg  *config.File
	list func(context.Context) ([]agents.Agent, error)
	d    Display
	log  *log.Logger
	hook *Hook

	st, reported Status

	c         config.Config // from the last pass
	start     time.Time     // the tick grid starts here
	nextTick  time.Time
	m         agents.Model // the last built model; zero while tuios is down
	downSince time.Time

	waiting, chirp bool // a frame waits to be sent, with a chirp
	tickWait       bool // a tick pass made the frame wait: its time change must not be dropped
	sendAt         time.Time
	chirps         alert.Chirps
	retry          display.Retry
	battery        display.Battery

	last     *image.Paletted // the last sent frame
	lastSent time.Time       // when its send ended
	lastTry  time.Time       // when the last try ended, good or failed
	shownAt  time.Time       // its paint time
	shown    agents.Model    // its model
}

// pass reads the config and the agents, paints and sends by the policy. force "send" or "full" sends at once,
// past the gap and the change checks. Its only error is from display.Prepare.
func (l *loop) pass(ctx context.Context, now time.Time, trig bool, force string) error {
	tick := l.ticks() && !now.Before(l.nextTick)
	hold := !l.m.NextHold.IsZero() && !now.Before(l.m.NextHold)
	l.nextTick = l.start.Add((now.Sub(l.start)/tickEvery + 1) * tickEvery)
	if trig || tick || hold {
		l.retry.Trigger()
	}
	c, err := l.cfg.Get()
	if err != nil {
		l.log.Printf("config: %s; the last good config stays", strings.TrimPrefix(err.Error(), "config: "))
	}
	l.c = c

	list, err := l.list(ctx)
	if ctx.Err() != nil {
		return nil
	}
	var draw func(*screen.Canvas, time.Time)
	if err != nil {
		if l.downSince.IsZero() {
			l.downSince = now
			l.log.Print(err)
		}
		l.m = agents.Model{}
		if force == "" && now.Before(l.downSince.Add(downAfter)) { // while tuios is down, send no frame but the notice
			l.settle()
			return nil
		}
		draw = func(cv *screen.Canvas, t time.Time) { board.Notice(cv, "tuios is not running", t) }
	} else {
		if !l.downSince.IsZero() {
			l.downSince = time.Time{}
			l.log.Print("tuios is back")
		}
		m := agents.Build(list, now)
		l.m = m
		draw = func(cv *screen.Canvas, t time.Time) { board.Frame(cv, m, t, c.Board.MaskSecrets) }
	}

	// a frame that waits for a real change does not go when that change goes back, unless a tick made it wait
	if force == "" && !tick && l.last != nil && (!l.waiting || !l.tickWait) {
		f, err := l.paint(draw, l.shownAt)
		if err != nil {
			return err
		}
		if display.Changed(l.last, f.Idx) == 0 { // only time values changed: they wait for the tick
			l.settle()
			return nil
		}
	}
	f, err := l.paint(draw, now)
	if err != nil {
		return err
	}
	if force == "" && display.Changed(l.last, f.Idx) == 0 {
		l.settle()
		return nil
	}
	l.waiting, l.tickWait = true, l.tickWait || tick
	// A focused pane gives no overlay but its wait is open: Decide must keep an unknown-start entry then.
	open := map[string]bool{}
	for _, a := range list {
		if a.State == "needs_input" {
			open[a.Window] = true
		}
	}
	if l.chirps.Decide(alert.Rule{On: c.Alerts.Chirp, Gap: time.Duration(c.Alerts.GapMin) * time.Minute}, l.m.Overlay, open, now) {
		l.chirp = true
	} else if l.m.Overlay == nil {
		l.chirp = false
	}
	p := display.Policy{Gap: time.Duration(c.Display.RefreshGapS) * time.Second, FullShare: c.Display.FullShare}
	l.sendAt = p.SendAt(l.lastSent, display.Urgent(l.shown, l.m), now)
	// a new round of tries after a failed try also waits the gap; the retries of a round stay 10 s apart
	if t := l.lastTry.Add(p.Gap); l.retry.Fails == 0 && l.lastTry.After(l.lastSent) && t.After(l.sendAt) {
		l.sendAt = t
	}
	if force == "" && (now.Before(l.sendAt) || !l.retry.Ready(now)) {
		return nil
	}
	return l.send(ctx, p, draw, now, f, force == "full")
}

// ticks reports whether the 5-min tick runs: only while an agent works or waits for the person, not for done,
// errored or limit rows, so a quiet night sends no frames.
func (l *loop) ticks() bool { return l.m.Working+l.m.Waiting > 0 }

// settle records that no frame waits.
func (l *loop) settle() { l.waiting, l.chirp, l.tickWait = false, false, false }

// send sends f, painted at t, with a full refresh when full. Its only error is ErrNotMono from a paint at a new size.
func (l *loop) send(ctx context.Context, p display.Policy, draw func(*screen.Canvas, time.Time), t time.Time, f display.Frame, full bool) error {
	l.connecting()
	begin := time.Now()
	o := display.SendOptions{Mode: l.c.Display.Mode, Full: full || p.Full(l.last, f.Idx), Chirp: l.chirp, FullAfter: l.c.Display.FullAfter}
	f, sent, err := l.resend(ctx, draw, t, f, o)
	l.lastTry = time.Now()
	if errors.Is(err, display.ErrNotMono) {
		return err
	}
	l.result(ctx, err)
	if err != nil {
		if ctx.Err() == nil { // else it is a quit, not a failure
			l.retry.Failed(l.lastTry) // the next try is 10 s after the failed send ends, not after the pass starts
			l.log.Printf("send failed (try %d of 3): %v", l.retry.Fails, err)
		}
		return nil
	}
	prev := l.lastSent
	l.retry.Sent()
	l.last, l.lastSent, l.shownAt, l.shown = f.Idx, l.lastTry, t, l.m
	l.settle()
	l.st.Frame, l.st.FrameAt, l.st.Refresh, l.st.Secs = f.Canvas, t, sent.Refresh.String(), time.Since(begin).Seconds()
	if sent.Refresh == opendisplay.Unchanged {
		l.log.Print("frame unchanged on the display")
	} else {
		l.log.Printf("sent %s frame in %.1f s", sent.Refresh, time.Since(begin).Seconds())
	}
	if sent.ChirpErr != nil {
		l.log.Printf("chirp failed: %v", sent.ChirpErr)
	}
	if sent.MV > 0 && l.battery.Take(sent.Seen, prev) {
		l.battery = display.Battery{MV: sent.MV, At: sent.Seen}
		l.st.Battery, l.st.BatteryPct = l.battery, l.battery.Percent(sent.Chemistry)
		l.log.Printf("battery %s", l.battery.Text(sent.Chemistry))
	}
	return nil
}

// resend sends f, painted by draw at t. ErrSize paints it again at the new size and sends it again, with Full
// true. It gives the frame that it sent last.
func (l *loop) resend(ctx context.Context, draw func(*screen.Canvas, time.Time), t time.Time, f display.Frame,
	o display.SendOptions) (display.Frame, display.Sent, error) {
	sent, err := l.d.Send(ctx, f, o)
	if !errors.Is(err, display.ErrSize) {
		return f, sent, err
	}
	if f, err = l.paint(draw, t); err != nil {
		return f, sent, err
	}
	o.Full = true
	sent, err = l.d.Send(ctx, f, o)
	return f, sent, err
}

// paint draws at t on a canvas of the display size and prepares the frame.
func (l *loop) paint(draw func(*screen.Canvas, time.Time), t time.Time) (display.Frame, error) {
	s := l.d.Size()
	w, h := s.Canvas()
	cv := screen.NewSize(w, h, false)
	draw(cv, t)
	f, err := display.Prepare(cv.Paletted, s)
	f.Canvas = cv.Paletted
	return f, err
}

// wake gives the earliest wake time after now, or zero for none.
func (l *loop) wake(now time.Time) time.Time {
	var w time.Time
	add := func(t time.Time) {
		if t.After(now) && (w.IsZero() || t.Before(w)) {
			w = t
		}
	}
	if l.ticks() {
		add(l.nextTick)
	}
	add(l.m.NextHold)
	if l.waiting {
		add(l.sendAt)
		add(l.retry.At)
	}
	add(l.downSince.Add(downAfter))
	return w
}

// stop sends the stop frame once (again at a new size after ErrSize). It gives up after 45 s.
func (l *loop) stop(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), StopWait)
	defer cancel()
	line := func(cv *screen.Canvas, t time.Time) { board.Notice(cv, "stillboard stopped at "+t.Format("15:04"), t) }
	now := time.Now()
	f, err := l.paint(line, now)
	if err == nil {
		_, _, err = l.resend(ctx, line, now, f, display.SendOptions{Mode: l.c.Display.Mode, Full: true, FullAfter: l.c.Display.FullAfter})
	}
	if err != nil {
		l.log.Printf("stop frame failed: %v", err)
	}
}
