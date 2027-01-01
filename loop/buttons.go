package loop

import (
	"context"
	"errors"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/board"
	"github.com/cr2007/stillboard/buttons"
	"github.com/cr2007/stillboard/display"
)

const (
	pageFor   = 2 * time.Minute  // a board page after page 1 stays this long after the last green press
	oldAdvert = time.Minute      // an advert this soon after a try can be older than the try
	pressWait = 10 * time.Second // a frame this soon after a focus press skips the gap: tuios sends window-focused at once
)

// presses is the state of the display buttons in the loop.
type presses struct {
	track   buttons.Tracker
	pubs    advert.BatteryFilter
	chem    int       // the battery chemistry of the last connect
	last    string    // the window of the last focus press
	focusAt time.Time // the time of the last focus press
	wrote   bool      // a volume write set the reboot flag, and no good send cleared it yet
	flagTo  time.Time // an advert before this time can show that flag late
	page    int       // the board page, 0 for page 1
	pageAt  time.Time // the time of the last page press
	pollErr string    // the last Poll error in the log
}

// buttons feeds r and the reports that wait to the tracker and runs their actions. Presses that wait join: it gives
// the force of one pass for all of them, "" for none. pass: a pass must run, for a press or a restart of the display.
func (l *loop) buttons(ctx context.Context, r buttons.Report) (force string, pass bool) {
	for {
		l.advertBattery(r)
		if l.retry.Missed > 0 && r.At.After(l.lastTry) { // the panel is back: the waiting frame does not back off
			l.retry.Missed, pass = 0, pass || l.waiting
		}
		rebooted := r.Source == buttons.Advert && r.Advert.RebootFlag && r.At.Sub(l.lastTry) > oldAdvert
		if rebooted && l.last != nil { // with no last frame the next good send is full already
			l.log.Print("the display restarted: the board goes again")
			l.last, pass = nil, true
		}
		l.btn.track.Inputs = l.d.ButtonInputs()
		if l.btn.wrote || r.At.Before(l.btn.flagTo) { // a config write keeps the press counts: its flag is no restart
			r.Advert.RebootFlag = false
		}
		for _, a := range l.btn.track.Feed(r) {
			force = joinForce(force, l.press(ctx, a))
		}
		select {
		case r = <-l.d.Buttons():
		default:
			return force, pass || force != ""
		}
	}
}

// press runs the action of a press. It gives "send" or "full" for a frame at once, else "".
func (l *loop) press(ctx context.Context, a buttons.Action) string {
	// Step 1: a white button switches the view.
	if a == buttons.PrevView || a == buttons.NextView {
		c := Command{Do: "next"}
		if a == buttons.PrevView {
			c.Do = "prev"
		}
		force := l.command(ctx, c)
		l.log.Printf("button: %s view, now %s", c.Do, l.view)
		return force
	}
	// Step 2: green focuses the next pane that needs the person.
	now := time.Now()
	if p, ok := buttons.GreenTarget(l.m, l.btn.last); ok {
		l.btn.last, l.btn.focusAt = p.Window, now
		l.log.Print("button: focus the next pane that needs you")
		if err := l.focus(ctx, p); err != nil {
			l.log.Printf("focus failed: %v", err)
		}
		return "" // the window-focused event of tuios gives the frame
	}
	// Step 3: else green shows the next board page.
	if l.view != "agents" {
		l.log.Print("button: no pane to focus, and the board is not on the display")
		return ""
	}
	w, h := l.d.Size().Canvas()
	n := board.Paint(screen.NewSize(w, h, false), l.m, now) // the page count at this size
	if n < 2 {
		l.log.Print("button: no pane to focus, and all rows fit on one page")
		return ""
	}
	l.btn.page, l.btn.pageAt = (l.btn.page+1)%n, now
	l.log.Printf("button: page %d of %d", l.btn.page+1, n)
	l.st.Busy = "send"
	return "send"
}

// paged gives m with its board page. Page 1 comes again after 2 min with no green press, at once on a new NEEDS YOU,
// and on another view.
func (l *loop) paged(m agents.Model, view string, now time.Time) agents.Model {
	newNeed := m.Counts[agents.NeedsYou] > l.m.Counts[agents.NeedsYou]
	pageOne := view != "agents" || !now.Before(l.btn.pageAt.Add(pageFor)) || newNeed
	if l.btn.page > 0 && pageOne {
		l.btn.page = 0
		l.log.Print("board: page 1 again")
	}
	m.Page = l.btn.page
	return m
}

// advertBattery keeps the voltage of each publish in the adverts and takes their median by the battery rule.
func (l *loop) advertBattery(r buttons.Report) {
	if r.Advert.BatteryMV == 0 {
		return
	}
	l.btn.pubs.Add(r.Advert, r.At, l.lastSent)
	if mv, ok := l.btn.pubs.Median(); ok && l.battery.Take(r.At, l.lastSent) {
		l.battery = display.Battery{MV: mv, At: r.At}
		l.st.Battery, l.st.BatteryPct = l.battery, l.battery.Percent(l.btn.chem)
		l.log.Printf("battery %s, median of 5 adverts", l.battery.Text(l.btn.chem))
	}
}

// poll reads the buttons over an open link, or keeps the scan on. It logs each new error once. A display that went silent
// must not look connected: its status is "not_found" until it is there again. It reports whether a pass must run: a
// sleeping panel woke while a frame waits, or a connect with no frame found that the display restarted.
func (l *loop) poll() (pass bool) {
	err := l.d.Poll()
	if err != nil && err.Error() != l.btn.pollErr {
		l.btn.pollErr = err.Error()
		l.log.Printf("buttons: %v", err)
	}
	looksUp := l.st.Link == "connected" || l.st.Link == "idle"
	lost := errors.Is(err, ble.ErrNotFound) && looksUp
	switch {
	case lost:
		l.silent, l.st.Link = true, "not_found"
		l.failure(err)
	case err == nil && l.silent:
		l.silent, l.st.Link, l.st.Err, l.st.Detail = false, "connected", "", ""
		l.btn.pollErr = "" // the same error can come again: it gets a new log line
	}
	l.report()
	awake := l.d.Awake()
	pass = awake && !l.awake && l.waiting
	l.awake = awake
	if l.last != nil && l.d.Rebooted() {
		l.log.Print("the display restarted: the board goes again")
		l.last, pass = nil, true
	}
	return pass
}
