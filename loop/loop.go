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
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/alert"
	"github.com/cr2007/stillboard/board"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
)

const (
	tickEvery = 5 * time.Minute
	downAfter = 5 * time.Minute // tuios down this long gives the notice frame
	stopWait  = 45 * time.Second
)

// Display is what the loop needs of the display. *display.Link has these methods.
type Display interface {
	Size() display.Size
	Send(ctx context.Context, f display.Frame, o display.SendOptions) (display.Sent, error)
	Close() error
}

// Run watches, paints and sends until ctx ends, then sends the stop frame and closes d. It returns
// display.ErrNotMono at once for a display that is not monochrome, else nil.
// tuios sends no heartbeat after the subscribe ack: with every agent idle there is no pass, so a hung daemon
// keeps the last board with no notice.
func Run(ctx context.Context, cfg *config.File, list func(context.Context) ([]agents.Agent, error),
	triggers <-chan struct{}, d Display, log *log.Logger) error {
	defer d.Close()
	l := &loop{cfg: cfg, list: list, d: d, log: log, start: time.Now()}
	timer := time.NewTimer(time.Hour)
	for trig := true; ; {
		now := time.Now()
		if err := l.pass(ctx, now, trig); err != nil {
			return err
		}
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
		}
	}
}

type loop struct {
	cfg  *config.File
	list func(context.Context) ([]agents.Agent, error)
	d    Display
	log  *log.Logger

	c         config.Config // from the last pass
	start     time.Time     // the tick grid starts here
	nextTick  time.Time
	m         agents.Model // the last built model; zero while tuios is down
	downSince time.Time

	waiting, chirp bool // a frame waits to be sent, with a chirp
	sendAt         time.Time
	chirps         alert.Chirps
	retry          display.Retry
	battery        display.Battery

	last     *image.Paletted // the last sent frame
	lastSent time.Time       // when its send ended
	shownAt  time.Time       // its paint time
	shown    agents.Model    // its model
}

// pass reads the config and the agents, paints and sends by the policy. Its only error is from display.Prepare.
func (l *loop) pass(ctx context.Context, now time.Time, trig bool) error {
	tick := l.m.Active > 0 && !now.Before(l.nextTick)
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
		if now.Before(l.downSince.Add(downAfter)) { // while tuios is down, send no frame but the notice
			l.waiting, l.chirp = false, false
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

	if !tick && l.last != nil && !l.waiting {
		f, err := l.paint(draw, l.shownAt)
		if err != nil {
			return err
		}
		if display.Changed(l.last, f.Idx) == 0 { // only time values changed: they wait for the tick
			return nil
		}
	}
	f, err := l.paint(draw, now)
	if err != nil {
		return err
	}
	if display.Changed(l.last, f.Idx) == 0 {
		l.waiting, l.chirp = false, false
		return nil
	}
	l.waiting = true
	if l.m.Overlay == nil {
		l.chirp = false
	} else if l.chirps.Decide(alert.Rule{On: c.Alerts.Chirp, Gap: time.Duration(c.Alerts.GapMin) * time.Minute}, l.m.Overlay, now) {
		l.chirp = true
	}
	p := display.Policy{Gap: time.Duration(c.Display.RefreshGapS) * time.Second, FullShare: c.Display.FullShare}
	l.sendAt = p.SendAt(l.lastSent, display.Urgent(l.shown, l.m), now)
	if now.Before(l.sendAt) || !l.retry.Ready(now) {
		return nil
	}
	return l.send(ctx, p, draw, now, f)
}

// send sends f, painted at t. ErrSize paints it again at the new size and sends again. Its only error is from
// display.Prepare.
func (l *loop) send(ctx context.Context, p display.Policy, draw func(*screen.Canvas, time.Time), t time.Time, f display.Frame) error {
	begin := time.Now()
	o := display.SendOptions{Mode: l.c.Display.Mode, Full: p.Full(l.last, f.Idx), Chirp: l.chirp, FullAfter: l.c.Display.FullAfter}
	sent, err := l.d.Send(ctx, f, o)
	if errors.Is(err, display.ErrSize) {
		if f, err = l.paint(draw, t); err != nil {
			return err
		}
		o.Full = p.Full(l.last, f.Idx)
		sent, err = l.d.Send(ctx, f, o)
	}
	if err != nil {
		if ctx.Err() == nil { // else it is a quit, not a failure
			l.retry.Failed(time.Now()) // not the pass time: after a long send the next try is still 10 s away
			l.log.Printf("send failed (try %d of 3): %v", l.retry.Fails, err)
		}
		return nil
	}
	prev := l.lastSent
	l.retry.Sent()
	l.last, l.lastSent, l.shownAt, l.shown = f.Idx, time.Now(), t, l.m
	l.waiting, l.chirp = false, false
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
		l.log.Printf("battery %s", l.battery.Text(sent.Chemistry))
	}
	return nil
}

// paint draws at t on a canvas of the display size and prepares the frame.
func (l *loop) paint(draw func(*screen.Canvas, time.Time), t time.Time) (display.Frame, error) {
	s := l.d.Size()
	w, h := s.Canvas()
	cv := screen.NewSize(w, h, false)
	draw(cv, t)
	return display.Prepare(cv.Paletted, s)
}

// wake gives the earliest wake time after now, or zero for none.
func (l *loop) wake(now time.Time) time.Time {
	var w time.Time
	add := func(t time.Time) {
		if t.After(now) && (w.IsZero() || t.Before(w)) {
			w = t
		}
	}
	if l.m.Active > 0 {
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

// stop sends the stop frame once. It gives up after 45 s.
func (l *loop) stop(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopWait)
	defer cancel()
	line := func(cv *screen.Canvas, t time.Time) { board.Notice(cv, "stillboard stopped at "+t.Format("15:04"), t) }
	f, err := l.paint(line, time.Now())
	if err == nil {
		_, err = l.d.Send(ctx, f, display.SendOptions{Mode: l.c.Display.Mode, Full: true, FullAfter: l.c.Display.FullAfter})
	}
	if err != nil {
		l.log.Printf("stop frame failed: %v", err)
	}
}
