// Package loop joins the tuios triggers, the board, the send policy, the chirp rule and the display.
package loop

import (
	"cmp"
	"context"
	"errors"
	"image"
	"log"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	devconfig "github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/alert"
	"github.com/cr2007/stillboard/board"
	"github.com/cr2007/stillboard/buttons"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/views"
)

const (
	downAfter = 5 * time.Minute  // tuios down this long gives the notice frame
	listEvery = time.Minute      // the most time between two reads of the tuios list: no event tells of each change
	downEvery = 10 * time.Second // the same while tuios is down
	urgentGap = 30 * time.Second // the most wait of an urgent frame after a failed round: the refresh gap can be 1 h
)

// lead is how long before its due time a frame gets the early connect: a connect takes 4.8 s at p50 and up to 9.8 s.
const lead = 10 * time.Second

// StopWait is how long the quit can take from the signal. The caller gives up the stop frame after it.
const StopWait = 45 * time.Second

const (
	stopEvery = 3 * time.Second          // the wait after a failed try of the stop frame
	stopTries = StopWait - 5*time.Second // the tries end before the caller gives up at StopWait, which starts the watchdog
)

// Display is what the loop needs of the display. [display.Link] has these methods.
type Display interface {
	Size() display.Size // the display size of the last connect
	// Send shows f and plays the chirp when o.Chirp. It gives what the connect read, such as the battery.
	Send(ctx context.Context, f display.Frame, o display.SendOptions) (display.Sent, error)
	// Warm opens the link for a frame that goes at due, or keeps the open one for it.
	Warm(ctx context.Context, due time.Time) error
	Chirp(ctx context.Context) error            // plays the chirp with no frame
	SetVolume(ctx context.Context, v int) error // writes the buzzer duty v (1 to 50) to the display
	Name() string                               // the device name of the last connect, or ""
	Address() string                            // the address of the last connect, or ""
	Close() error                               // closes the link, unlocks and stops the scan
	Buttons() <-chan buttons.Report             // the advert data for the buttons; nil: none
	ButtonInputs() []devconfig.BinaryInputs     // the binary inputs of the display
	Poll() error                                // every 1 s: read the buttons over an open link, else keep the scan on
	Awake() bool                                // the panel takes a connect now; false only for a panel that sleeps
	Rebooted() bool                             // a connect after the last good Send saw that the display restarted
	SleepTime() time.Duration                   // the deep sleep time of the panel, 0 when it does not sleep
	SetSleepGate(on bool)                       // the wait for a sleeping panel, by display.sleep_gate
}

// waitsForWake is the status text of a frame that waits for a sleeping panel.
var waitsForWake = display.Plain(display.ErrAsleep)

// Hook connects the app to the loop. Run with a nil Hook works as for "stillboard run".
type Hook struct {
	Status   func(Status)   // called on the loop goroutine when the status changes
	Commands <-chan Command // each runs on the loop goroutine
}

// Command is an action from the app.
type Command struct {
	// Do is the action:
	//   - "send" sends the frame now, past the gap; "full" does the same with a full refresh.
	//   - "chirp" plays the chirp; "volume" sets the buzzer duty to Volume.
	//   - "config" reads the config again.
	//   - "next", "prev" and "show" switch the view and send it at once.
	//   - "fetch" makes the view View again, so it fetches at once.
	Do     string
	Volume int    // for "volume": the buzzer duty, 1 to 50
	View   string // for "show" and "fetch": the view name
}

// Status is what the loop reports to the hook.
type Status struct {
	Link          string // "idle" (no try yet), "connecting", "connected", "not_found", "failed"
	Busy          string // the command that runs now: "", "send", "full", "chirp", "volume"
	Err           string // the last failure in plain words (see [display.Plain]); "" after a good try
	Detail        string // the scrubbed error text behind Err; "" when Err has no other text
	Refused       string // why the display refused the last chirp or volume, in plain words; "" when it did not
	Name, Address string // of the last connect: show them only in the app window
	Mode          string // display.mode in use
	Size          display.Size
	Battery       display.Battery
	BatteryPct    int             // -1 when the chemistry is not known
	Frame         *image.Paletted // the last sent frame, as painted (not in panel orientation); nil before the first send
	FrameAt       time.Time       // its paint time
	Refresh       string          // "full", "partial", "unchanged"
	Secs          float64         // its send time
	View          string          // the view on the display, or the view that waits for its first fetch
	Page          int             // the board page of the green button, 0 for page 1
	Counts        [3]int          // the tiles of the board: [agents.Model] Counts; all 0 when tuios was down for [downAfter]
	Views         *views.Set      // the data views of the loop, for the app preview; the same for the whole run
}

// Run watches, paints and sends until ctx ends, then sends the stop frame and closes d. The green button calls focus.
// It returns nil after a good stop frame and when the panel sleeps, the error of the last try when none went out,
// and [display.ErrNotMono] at once for a display that is not monochrome.
func Run(ctx context.Context, cfg *config.File, list func(context.Context) ([]agents.Agent, error),
	focus func(context.Context, agents.Agent) error, triggers <-chan struct{}, d Display, log *log.Logger, hook *Hook) error {
	// Step 1: set up the loop state, the view runners and the timers.
	ctx, cancel := context.WithCancel(ctx) // the view runners end when Run returns, also with ErrNotMono
	defer cancel()
	defer d.Close()
	fetched := make(chan string, 8) // the name of a data view after each fetch
	set := views.NewSet(filepath.Dir(cfg.Path), fetched, log)
	l := &loop{cfg: cfg, list: list, focus: focus, d: d, log: log, start: time.Now(), hook: hook,
		st: Status{Link: "idle", BatteryPct: -1, Views: set}, views: set, awake: d.Awake()}
	var cmds <-chan Command // nil: never ready
	if hook != nil {
		cmds = hook.Commands
	}
	timer := time.NewTimer(time.Hour)
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	// Step 2: run a pass, then wait for the next event.
	force := ""
	for trig, shown := true, false; ; {
		now := time.Now()
		if err := l.pass(ctx, now, trig, shown, force); err != nil {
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
	wait:
		l.cfgRead = false
		select {
		case <-ctx.Done():
			return l.stopAt(ctx, time.Now())
		case <-triggers:
			trig, shown = true, false
			if !l.heard { // one line per quiet time: a settle clears it
				l.heard = true
				l.log.Print("tuios event")
			}
		case name := <-fetched:
			trig, shown = true, l.views.Shows(l.view, name)
		case <-timer.C:
			trig, shown = false, false
		case c := <-cmds:
			trig, shown = true, false
			force = l.commandsFrom(ctx, c, cmds)
		case r := <-d.Buttons():
			var pass bool
			if force, pass = l.buttons(ctx, r); !pass {
				l.report() // a battery reading from the adverts
				goto wait
			}
			trig, shown = true, false
		case <-poll.C:
			l.warm(ctx, time.Now()) // first: the poll closes a link that no frame needs
			pass := l.poll()
			poll.Reset(time.Second) // no second read at once after a long call: a real press would look like a bounce
			if !pass {
				goto wait
			}
			trig, shown = false, false
		}
	}
}

// commandsFrom runs c and the commands that wait in cmds, in order. They join: one pass sends the last view once.
func (l *loop) commandsFrom(ctx context.Context, c Command, cmds <-chan Command) string {
	force := ""
	for {
		force = joinForce(force, l.command(ctx, c))
		select {
		case c = <-cmds:
		default:
			l.st.Busy = force // a chirp or volume after a view cleared it
			return force
		}
	}
}

// joinForce gives the force of one pass for two sends that join: "full" wins, then f when it is not "", else old.
func joinForce(old, f string) string {
	if old == "full" || f == "" {
		return old
	}
	return f
}

// command runs c. It gives "send" or "full" for the next pass to send at once, else "".
func (l *loop) command(ctx context.Context, c Command) string {
	// Step 1: the commands that only set state for the next pass.
	if ctx.Err() != nil { // a quit: the stop frame comes next
		return ""
	}
	switch c.Do {
	case "config":
		l.staleConfig()
		return ""
	case "send", "full":
		l.st.Busy = c.Do
		if l.st.Link != "not_found" { // the window shows Err for a lost panel: it stays until a try ends
			l.st.Err, l.st.Detail = "", "" // a view with no data sets Err again
		}
		return c.Do
	case "next", "prev", "show":
		if !l.switchView(c) {
			return ""
		}
		l.st.Busy = "full"
		return "full"
	case "fetch":
		l.readConfig() // a "config" before c can turn c.View on
		l.views.Sync(ctx, l.c.Views)
		l.views.Restart(ctx, c.View)
		return ""
	}
	// Step 2: the commands that use the display now.
	l.st.Busy, l.st.Refused = c.Do, ""
	l.connecting()
	var err error
	switch c.Do {
	case "chirp":
		err = l.d.Chirp(ctx)
	case "volume":
		l.staleConfig() // the app wrote alerts.volume before this command
		err = l.d.SetVolume(ctx, c.Volume)
		if err == nil {
			l.last = nil // some firmware shows its boot screen after a config write: the next pass sends the board in full
		}
		unwritten := errors.Is(err, display.ErrAsleep) || errors.Is(err, display.ErrRefused) || errors.Is(err, ble.ErrNotFound)
		l.btn.wrote = l.btn.wrote || !unwritten // also after a lost answer: the display can have the new config
	}
	l.st.Busy = ""
	switch {
	case err != nil && ctx.Err() == nil:
		l.log.Printf("%s failed: %v", c.Do, err)
	case err == nil && c.Do == "chirp":
		l.log.Print("chirp played")
	}
	l.result(ctx, err)
	return ""
}

// connecting reports a try that starts. A sleeping panel gets no try.
func (l *loop) connecting() {
	if l.st.Link != "connected" && l.d.Awake() {
		l.st.Link = "connecting"
	}
	l.report()
}

// result records the link state after a try. [display.ErrAsleep] records a wait, not a failure.
func (l *loop) result(ctx context.Context, err error) {
	if errors.Is(err, display.ErrAsleep) && ctx.Err() == nil { // no try ran: a silent panel stays silent for poll
		l.sleeps()
		return
	}
	l.silent = false
	switch {
	case err == nil:
		l.st.Link, l.st.Err, l.st.Detail = "connected", "", ""
	case ctx.Err() != nil: // a quit, not a failure
	case errors.Is(err, display.ErrRefused): // the display answered: the link is good
		l.st.Link, l.st.Err, l.st.Detail, l.st.Refused = "connected", "", "", display.Plain(err)
	case errors.Is(err, ble.ErrNotFound):
		l.st.Link = "not_found"
		l.failure(err)
	default:
		l.st.Link = "failed"
		l.failure(err)
	}
}

// failure puts err in the status: the plain message, and the error text when it says more.
func (l *loop) failure(err error) {
	l.st.Err, l.st.Detail = display.Plain(err), ""
	if raw := err.Error(); raw != l.st.Err {
		l.st.Detail = raw
	}
}

// sleeps records a try that a sleeping panel refused. A panel that is not found stays so, with its message.
func (l *loop) sleeps() {
	if l.st.Link != "not_found" {
		l.st.Err, l.st.Detail = waitsForWake, "" // no try ran: there is no error text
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

// loop is the state of one [Run]. Only the loop goroutine uses it.
type loop struct {
	cfg  *config.File
	list func(context.Context) ([]agents.Agent, error)
	d    Display
	log  *log.Logger
	hook *Hook

	focus func(context.Context, agents.Agent) error // the green button moves the tuios focus

	st, reported Status
	silent       bool // st.Link is "not_found" because the adverts stopped, not from a try

	c         config.Config // from the last read
	cfgRead   bool          // c is from this wake: the file is not read again
	views     *views.Set
	view      string    // the name of the current view
	start     time.Time // the tick grid starts here
	nextTick  time.Time
	listed    []agents.Agent // the list of the last pass
	m         agents.Model   // the last built model; zero while tuios is down
	overlay   string         // the window of the overlay of m, for the log; "" for none
	downSince time.Time
	lost      bool // tuios went down while a data view showed an overlay: the view gets the notice too

	waiting, chirp bool // a frame waits to be sent, with a chirp
	rechirp        bool // the chirp of the last sent frame failed: it goes with the next one, once
	tickWait       bool // a tick pass made the frame wait: its time change must not be dropped
	sendAt         time.Time
	coldFor        time.Time // the due time of the last early connect that failed
	owed           string    // the force of a send that found the panel asleep: it goes at the wake
	awake          bool      // d.Awake at the last poll
	warnedHeld     bool
	skip           string // the last skip in the log, so a skip that goes on logs once
	heard          bool   // the log has a tuios event since the last settle (a send settles too)
	chirps         alert.Chirps
	retry          display.Retry
	battery        display.Battery
	btn            presses

	last     *image.Paletted // the last sent frame
	lastSent time.Time       // when its send ended: the picture is there, the refresh gap starts
	lastTry  time.Time       // when the last try ended, good or failed
	shownAt  time.Time       // its paint time
	agentsAt time.Time       // the paint time of its agent rows in the mashup
	shown    agents.Model    // its model
}

// readConfig puts the config on disk in l.c, once in a wake: a second [config.File.Get] takes a file that is missing
// for one read as gone.
func (l *loop) readConfig() {
	if l.cfgRead {
		return
	}
	l.cfgRead = true
	c, err := l.cfg.Get()
	if err != nil {
		l.log.Printf("config: %s; the last good config stays", strings.TrimPrefix(err.Error(), "config: "))
	}
	l.c = c
}

// staleConfig makes the next readConfig read the file again.
func (l *loop) staleConfig() {
	l.cfg.Stale()
	l.cfgRead = false
}

// pass reads the config and the agents, paints and sends by the policy. trig: an event came; shown: a fetch of the
// shown view came. force "send" or "full" sends at once, past the gap and the change checks. Its only error is from
// [display.Prepare].
func (l *loop) pass(ctx context.Context, now time.Time, trig, shown bool, force string) error {
	// Step 1: find the triggers and read the config, the view and the agents.
	// Step 1.1: the triggers, the config and the view.
	force = joinForce(force, l.owed)
	agentTick := l.ticks() && !now.Before(l.nextTick)
	tick := agentTick || shown // a fetch of the shown view: its new data or time values do not wait for the agent tick
	hold := !l.m.NextHold.IsZero() && !now.Before(l.m.NextHold)
	l.readConfig()
	c := l.c
	l.d.SetSleepGate(c.Display.SleepGate)
	l.nextTick = l.start.Add((now.Sub(l.start)/l.tickEvery() + 1) * l.tickEvery())
	l.warnHeld()
	l.views.Sync(ctx, c.Views)
	view := l.current()
	// Step 1.2: the agent list, and a new round of tries after a trigger.
	list, err := l.list(ctx)
	if ctx.Err() != nil {
		return nil
	}
	event := trig || tick || hold
	quiet := !event && force == "" && !l.waiting
	if quiet && agesOnly(l.listed, list) {
		list = l.listed // a new age found by the list read waits for the tick; a new question is not only an age
	}
	changed := !reflect.DeepEqual(list, l.listed) // a change with no tuios event is a trigger too
	l.listed = list
	// a spent round also starts again after the tick time: a quiet board gets no trigger (spec/tla/Loop.tla Converge)
	roundDue := l.retry.Spent() && !now.Before(l.lastTry.Add(l.tickEvery()))
	if event || changed || roundDue {
		l.retry.Trigger()
	}
	// Step 1.3: the tuios down state and the model.
	down := err != nil
	if down {
		if l.downSince.IsZero() {
			l.downSince = now
			l.lost = l.shown.Overlay != nil && !l.views.Shows(view, "agents")
			l.log.Print(err)
		}
		l.m = agents.Model{}
	} else {
		if !l.downSince.IsZero() {
			l.downSince, l.lost = time.Time{}, false
			l.log.Print("tuios is back")
		}
		l.m = l.paged(agents.Build(list, now), view, now)
	}
	l.st.Page = l.m.Page
	if !down || !now.Before(l.downSince.Add(downAfter)) { // the board keeps its rows until its notice, so the tray does too
		l.st.Counts = l.m.Counts
	}
	l.logOverlay()
	// Step 2: choose what to draw for the view, or settle with no frame.
	draw, at := l.content(view, down, force, now, agentTick)
	if draw == nil {
		return nil
	}
	// Step 3: drop a frame that is the same as the last sent frame.
	// A frame that a tick made wait stays when its change goes back. The checks compare painted canvases: only a
	// frame that goes out costs a Prepare.
	mayDrop := force == "" && l.last != nil
	tickHeld := l.waiting && l.tickWait
	timesWait := mayDrop && !tick && !tickHeld // only time values changed: they wait for the tick
	if timesWait && display.Same(l.st.Frame, l.canvas(draw, l.shownAt)) {
		l.settle()
		l.logSkip("frame is the same as the last send", time.Time{})
		return nil
	}
	cv := l.canvas(draw, now)
	if mayDrop && display.Same(l.st.Frame, cv) {
		l.settle()
		l.logSkip("frame is the same as the last send", time.Time{})
		return nil
	}
	f, err := l.prepare(cv)
	if err != nil {
		return err
	}
	// Step 4: decide the chirp and the send time, then send when it is time.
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
	urgent, gap := display.Urgent(l.shown, l.m) || now.Sub(l.btn.focusAt) < pressWait, p.Gap
	l.sendAt = p.SendAt(l.lastSent, urgent, now)
	if urgent {
		gap = min(gap, urgentGap)
	}
	// a new round of tries after a failed try also waits the gap; the retries of a round stay 10 s apart
	newRound := l.retry.Fails == 0 && l.lastTry.After(l.lastSent)
	if t := l.lastTry.Add(l.roundWait(gap)); newRound && t.After(l.sendAt) {
		l.sendAt = t
	}
	if force == "" && now.Before(l.sendAt) {
		l.logSkip("send waits for the refresh gap", l.sendAt)
		return nil
	}
	if force == "" && !l.retry.Ready(now) {
		l.logSkip("send waits for the retry", l.retry.At)
		return nil
	}
	return l.send(ctx, p, draw, now, at, f, force)
}

// content chooses what to draw for view, and at, the paint time of the agent rows in the mashup. A nil draw is no
// frame: content settles the pass. down is true while tuios does not answer.
func (l *loop) content(view string, down bool, force string, now time.Time, agentTick bool) (
	draw func(*screen.Canvas, time.Time), at time.Time) {
	m, c := l.m, l.c
	at = now
	agentRows := l.lost || l.views.Shows(view, "agents")
	noticeWaits := down && agentRows && force == "" && now.Before(l.downSince.Add(downAfter))
	noData := !l.views.Ready(view) && m.Overlay == nil && l.shown.Overlay == nil
	switch {
	case view == "agents" && !down:
		draw = func(cv *screen.Canvas, t time.Time) { board.Frame(cv, m, t, c.Board.MaskSecrets, l.d.Size().Buttons) }
	case noticeWaits:
		l.settle() // while tuios is down, the agents send no frame but the notice
	case view == "agents" || l.lost:
		draw = func(cv *screen.Canvas, t time.Time) { board.Notice(cv, board.DownNotice, t) }
	case noData:
		l.settle() // no frame until the first fetch of the view ends, but an overlay opens and closes
		l.logSkip(view+" view has no data yet", time.Time{})
		if force != "" {
			// Run clears Busy after this pass: report it first, so the window sees the press end with this error
			l.st.Err, l.st.Detail = "The "+view+" view has no data yet. Try again after its first fetch.", ""
			l.report()
		}
	default:
		// the agent rows keep the paint time of the last frame until an agent tick or change: a fetch of another
		// quadrant with the same data then gives the same frame
		keepRowTime := !agentTick && !l.tickWait && force == "" && l.last != nil && reflect.DeepEqual(m, l.shown)
		if keepRowTime {
			at = l.agentsAt
		}
		v := l.views.View(view, views.Agents{M: m, Down: down, At: at})
		draw = func(cv *screen.Canvas, t time.Time) {
			views.Frame(cv, v, t)
			board.PaintOverlay(cv, m, t, c.Board.MaskSecrets, l.d.Size().Buttons)
		}
	}
	return draw, at
}

// roundWait is the wait before a new round after a failed try: gap, and after 2 or more rounds in a row with no panel
// at least 1 min, then double each round up to the tick time: a quiet board already waits that long for a new round.
func (l *loop) roundWait(gap time.Duration) time.Duration {
	if n := l.retry.Missed; n > 1 {
		return max(gap, min(urgentGap<<min(n-1, 7), l.tickEvery()))
	}
	return gap
}

// tickEvery is the time between two updates of the times on the board (display.tick_min).
func (l *loop) tickEvery() time.Duration { return time.Duration(l.c.Display.TickMin) * time.Minute }

// warnHeld logs once that held mode and a sleeping panel work against each other.
func (l *loop) warnHeld() {
	clash := l.c.Display.Mode == "held" && l.d.SleepTime() > 0
	if clash && !l.warnedHeld {
		l.warnedHeld = true
		l.log.Print("held mode keeps the panel awake, so its deep sleep saves no battery: set display.mode to per_update")
	}
}

// agesOnly reports whether now differs from old only in the StateAt of panes that do not wait for input.
func agesOnly(old, now []agents.Agent) bool {
	if len(old) != len(now) {
		return false
	}
	for i, a := range now {
		if a.State != "needs_input" {
			a.StateAt = old[i].StateAt
		}
		if !reflect.DeepEqual(a, old[i]) {
			return false
		}
	}
	return true
}

// logOverlay logs when the overlay of the model opens, moves to another pane or closes. The pane name is masked.
func (l *loop) logOverlay() {
	o, w := l.m.Overlay, ""
	if o != nil {
		w = o.Window
	}
	switch {
	case w == l.overlay:
	case o == nil:
		l.log.Print("overlay closed")
	default:
		l.log.Printf("overlay open %s", agents.Mask(cmp.Or(o.Name, w)))
	}
	l.overlay = w
}

// ticks reports whether the tick runs: only while an agent works or waits for the person, not for done,
// errored or limit rows, so a quiet night sends no frames.
func (l *loop) ticks() bool { return l.m.Counts[agents.Working]+l.m.Waiting > 0 }

// onViews gives the names of the views that are on and that this program has, in the config order; agents when none.
func (l *loop) onViews() []string {
	var on []string
	for _, v := range l.c.Views {
		if v.On && slices.Contains(views.Built(), v.Name) {
			on = append(on, v.Name)
		}
	}
	if len(on) == 0 {
		return []string{"agents"}
	}
	return on
}

// current gives the current view. When it is no longer on, the first view that is on shows, as a view switch.
func (l *loop) current() string {
	if on := l.onViews(); !slices.Contains(on, l.view) {
		l.setView(on[0])
	}
	return l.view
}

// switchView moves to the next view that is on ("next"), the one before it ("prev") or to c.View ("show"). It
// reports whether the view changed.
func (l *loop) switchView(c Command) bool {
	l.readConfig() // a "config" before c, or a hand edit, can turn c.View on
	on := l.onViews()
	i := max(slices.Index(on, l.view), 0) // a view that went off counts as the first one, as current does
	v := c.View
	switch c.Do {
	case "next":
		v = on[(i+1)%len(on)]
	case "prev":
		v = on[(i+len(on)-1)%len(on)]
	}
	if v == l.view || !slices.Contains(on, v) {
		return false
	}
	l.setView(v)
	return true
}

// setView makes v the current view. A view switch is a full refresh: the next frame has no previous frame.
func (l *loop) setView(v string) {
	if l.view != "" {
		l.last = nil
	}
	l.view, l.st.View, l.lost = v, v, false
}

// logSkip logs why a pass sent nothing, and until when. It logs only a reason or time that differs from the last one.
func (l *loop) logSkip(reason string, until time.Time) {
	if !until.IsZero() {
		reason += " until " + until.Format("15:04:05")
	}
	if reason != l.skip {
		l.skip = reason
		l.log.Print(reason)
	}
}

// settle records that no frame waits, and that the next tuios event logs again.
func (l *loop) settle() { l.waiting, l.chirp, l.tickWait, l.heard = false, false, false, false }

// send sends f, painted at t with the agent rows of the mashup at at, with a full refresh when force is "full". Its
// only error is [display.ErrNotMono] from a paint at a new size. A sleeping panel keeps the frame waiting, with no
// failed try.
func (l *loop) send(ctx context.Context, p display.Policy, draw func(*screen.Canvas, time.Time), t, at time.Time,
	f display.Frame, force string) error {
	// Step 1: send.
	l.connecting()
	begin := time.Now()
	full := force == "full" || l.last == nil || p.Full(l.last, f.Idx)
	rechirp := l.rechirp && l.m.Overlay != nil
	o := display.SendOptions{Mode: l.c.Display.Mode, Full: full, FullAfter: l.c.Display.FullAfter,
		Chirp: l.chirp || rechirp}
	f, sent, err := l.resend(ctx, draw, t, f, o)
	if errors.Is(err, display.ErrAsleep) && ctx.Err() == nil {
		l.owed = force
		l.sleeps()
		l.logSkip("send waits for the panel to wake", time.Time{})
		return nil
	}
	l.skip, l.owed = "", ""
	l.lastTry = time.Now()
	if errors.Is(err, display.ErrNotMono) {
		return err
	}
	l.result(ctx, err)
	if err != nil && ctx.Err() != nil {
		return nil // a quit, not a failure
	}
	// Step 2: count a failed try.
	if err != nil {
		l.retry.Failed(l.lastTry) // the next try is 10 s after the failed send ends, not after the pass starts
		l.log.Printf("send failed (try %d of 3): %v", l.retry.Fails, err)
		switch {
		case !errors.Is(err, ble.ErrNotFound):
			l.retry.Missed = 0
		case l.retry.Spent():
			l.retry.Missed++
		}
		// The panel can show the frame of a failed try (a lost end ack, a link drop in the refresh), so what it
		// shows is not known: the next pass sends in full, also when the board goes back to the last sent frame.
		l.last = nil
		return nil
	}
	// Step 3: record the sent frame and log the result.
	prev := l.lastSent
	l.retry.Sent()
	l.last, l.lastSent, l.shownAt, l.agentsAt, l.shown = f.Idx, l.lastTry, t, at, l.m
	if l.btn.wrote { // this connect cleared the reboot flag
		l.btn.wrote, l.btn.flagTo = false, time.Now().Round(0).Add(oldAdvert)
	}
	l.settle()
	l.rechirp = sent.ChirpErr != nil && !l.rechirp
	secs := time.Since(begin).Seconds()
	l.st.Frame, l.st.FrameAt, l.st.Refresh, l.st.Secs = f.Canvas, t, sent.Refresh.String(), secs
	if sent.Refresh == opendisplay.Unchanged {
		l.log.Print("frame unchanged on the display")
	} else {
		l.log.Printf("sent %s frame in %.1f s, %d bytes (%v)", sent.Refresh, secs, sent.Bytes, sent.Stages)
	}
	switch {
	case sent.ChirpErr != nil:
		l.log.Printf("chirp failed: %v", sent.ChirpErr)
	case o.Chirp:
		l.log.Print("chirp played")
	}
	// Step 4: take the battery reading of a new connect.
	if sent.MV > 0 { // a new connect: a battery test needs each reading; the shown value keeps the 1 h rule
		b := display.Battery{MV: sent.MV, At: sent.Seen}
		l.btn.chem = sent.Chemistry // for a reading from the adverts
		l.log.Printf("battery %s", b.Text(sent.Chemistry))
		if l.battery.Take(sent.Seen, prev) {
			l.battery = b
			l.st.Battery, l.st.BatteryPct = b, b.Percent(sent.Chemistry)
		}
	}
	return nil
}

// resend sends f, painted by draw at t. [display.ErrSize] paints it again at the new size and sends it again, with
// Full true. It gives the frame that it sent last.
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
	if errors.Is(err, display.ErrAsleep) {
		l.last = nil // the panel shows a frame of the old size: the next one goes, also with the same canvas
	}
	return f, sent, err
}

// paint draws at t on a canvas of the display size and prepares the frame.
func (l *loop) paint(draw func(*screen.Canvas, time.Time), t time.Time) (display.Frame, error) {
	return l.prepare(l.canvas(draw, t))
}

// canvas paints draw at t on a new canvas of the display size, as the person sees it on the desk.
func (l *loop) canvas(draw func(*screen.Canvas, time.Time), t time.Time) *image.Paletted {
	w, h := l.d.Size().Canvas()
	cv := screen.NewSize(w, h, false)
	draw(cv, t)
	return cv.Paletted
}

// prepare makes the panel frame of cv.
func (l *loop) prepare(cv *image.Paletted) (display.Frame, error) {
	f, err := display.Prepare(cv, l.d.Size())
	f.Canvas = cv
	return f, err
}

// warm opens the link, or keeps it open, in the [lead] before the next frame is due: the end of the refresh gap, or of a
// hold that opens the overlay. A failure is only logged and ends it for that due time: the send connects again. Held
// mode has its link, and after a failed try the panel can be out of reach.
func (l *loop) warm(ctx context.Context, now time.Time) {
	lastFailed := l.lastTry.After(l.lastSent)
	if l.c.Display.Mode == "held" || lastFailed {
		return
	}
	var due time.Time
	if l.m.Overlay == nil { // an open overlay stays at a hold end: no frame comes
		due = l.m.NextHold
	}
	frameFirst := due.IsZero() || l.sendAt.Before(due)
	if l.waiting && frameFirst {
		due = l.sendAt
	}
	soon := now.Before(due) && !now.Before(due.Add(-lead))
	if !soon || due.Equal(l.coldFor) {
		return
	}
	if err := l.d.Warm(ctx, due); err != nil && ctx.Err() == nil { // a quit is no failure
		l.coldFor = due
		l.log.Printf("early connect failed: %v", err)
	}
}

// wake gives the earliest wake time after now, or zero for none.
func (l *loop) wake(now time.Time) time.Time {
	var w time.Time
	add := func(t time.Time) {
		earliest := w.IsZero() || t.Before(w)
		if t.After(now) && earliest {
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
		if l.retry.Spent() {
			add(l.lastTry.Add(l.tickEvery()))
		}
	}
	if l.downSince.IsZero() {
		add(now.Add(listEvery))
	} else {
		add(now.Add(downEvery))
		add(l.downSince.Add(downAfter))
	}
	if l.btn.page > 0 {
		add(l.btn.pageAt.Add(pageFor))
	}
	return w
}

// stopAt sends the stop frame with the time now. After a failed try that [loop.retryStop] allows, it tries again each
// [stopEvery] until [stopTries] ends. It gives the error of the last try. A sleeping panel gives nil: a clean quit.
func (l *loop) stopAt(ctx context.Context, now time.Time) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTries)
	defer cancel()
	end := time.Now().Add(stopTries)
	err := l.stopTry(ctx, now)
	for ; l.retryStop(err) && time.Until(end) > stopEvery; err = l.stopTry(ctx, now) {
		time.Sleep(stopEvery)
	}
	if errors.Is(err, display.ErrAsleep) {
		return nil
	}
	return err
}

// retryStop reports whether a new try can help after err of the stop frame. Only a panel that this run reached gets
// one: a quit with no display, a panel not found or no Bluetooth must not wait 40 s.
func (l *loop) retryStop(err error) bool {
	reached := !l.lastSent.IsZero() && l.st.Link != "not_found"
	hopeless := errors.Is(err, display.ErrNotMono) || errors.Is(err, display.ErrAsleep) || display.NoBluetooth(err)
	return err != nil && reached && !hopeless
}

// stopTry sends the stop frame with the time now once (again at a new size after [display.ErrSize]) and logs the
// result.
func (l *loop) stopTry(ctx context.Context, now time.Time) error {
	line := func(cv *screen.Canvas, t time.Time) { board.Notice(cv, "stillboard stopped at "+t.Format("15:04"), t) }
	f, err := l.paint(line, now)
	if err == nil {
		_, _, err = l.resend(ctx, line, now, f, display.SendOptions{Mode: l.c.Display.Mode, Full: true, FullAfter: l.c.Display.FullAfter})
	}
	if errors.Is(err, display.ErrAsleep) {
		l.log.Print("panel asleep: stop frame not sent")
		return err
	}
	if err != nil {
		l.log.Printf("stop frame failed: %v", err)
		return err
	}
	l.log.Print("stop frame sent")
	return nil
}
