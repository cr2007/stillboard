package display

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/advert"
	"github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/devicelock"
	"github.com/cr2007/go-opendisplay/imaging"
	"github.com/cr2007/go-opendisplay/payload"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/buttons"
)

// chirp is the melody of a new overlay.
const chirp = "C7:60 R:20 G7:80"

// foundFor is how long a scan report is good for a connect. An older one: ble.Open scans again.
const foundFor = time.Minute

// The first read of the buttons gives their baseline. After a failed read, Poll connects for it: at once, then each
// readEvery, readTries times for each send, because a connect costs battery.
const (
	readEvery = time.Minute
	readTries = 3
)

// silentFor is how long the display can be silent: it sends a new advert each 60 s. See [SilentAfter].
const silentFor = 3 * time.Minute

// awakeFor is how long after a fresh advert a sleeping panel still takes a connect.
const awakeFor = 5 * time.Second

// Poll closes a per update link this long after a good send (linger), or after the due time of a frame that Warm opened
// or kept it for (spare).
const (
	linger = 0 * time.Second // 45 s would keep the link for the next frame, but it costs panel battery
	spare  = 5 * time.Second
)

// device is what Link uses of *opendisplay.Device.
type device interface {
	Config() (*config.Config, error)
	ReadMSD() ([]byte, error)
	Update(p *image.Paletted, f opendisplay.Frame, state *imaging.PartialState, o opendisplay.UploadOptions) (opendisplay.UpdateResult, error)
	Buzzer(instance byte, cfg payload.BuzzerActivateConfig) error
	SetBuzzerVolume(c *config.Config, percent int) error
	Close() error
	BytesSent() uint64
}

// Link drives the display ([Link.Send]) and reads its buttons ([Link.Poll]); end it with [Link.Close].
// It is not safe for concurrent use. Its scan runs on a goroutine of its own while no link is open.
type Link struct {
	dir, lockPath string
	size          Size
	open          func(ctx context.Context, target string) (device, ble.Found, error) // ble.Open: a 5 to 20 s scan, then a connect
	dial          func(ctx context.Context, f ble.Found) (device, error)              // a connect from a scan report
	scan          func(ctx context.Context, fn func(ble.Found)) error                 // ble.Scan

	dev      device
	linked   time.Time     // when open or dial got the link, before the login
	closing  time.Duration // how long the last close took, until a Send reports it
	until    time.Time     // when Poll closes the open link; zero for a held link
	early    Sent          // what the connect of Warm read and took, for the next Send over that link
	unlock   func()
	addr     string // the address of the last good connect, in memory only
	name     string // the device name of the last good connect, in memory only, for scrub
	upload   opendisplay.UploadOptions
	compress bool
	rebooted bool                  // the display restarted after the last good Update
	state    imaging.PartialState  // in memory only: it holds pane names and the overlay text
	inputs   []config.BinaryInputs // the binary inputs of the last connect
	reports  chan buttons.Report   // to Buttons

	based  bool      // a ReadMSD went to Buttons in this run
	reads  int       // the connects of Poll for the baseline since the last send
	readAt time.Time // the last of them

	heard atomic.Pointer[time.Time] // the last sign of the display: a connect, an advert or ReadMSD
	seen  atomic.Pointer[time.Time] // the last proof that a sleeping panel is awake: see Awake
	// display.sleep_gate false: the kill switch of the gate, so each connect runs as for a panel that does not sleep
	ungated atomic.Bool
	sleep   time.Duration // the deep sleep time of the panel, 0 for none; from the config or display.json
	hold    time.Duration // how long it stays awake with no link before each sleep

	// The scan goroutine writes these. The other methods read them only after the scan ends (scanDone), but
	// l.reported can read found and foundAt at any time.
	scanStop context.CancelFunc
	scanDone chan struct{}
	scanErr  error
	foundMu  sync.Mutex
	found    ble.Found // the last scan report of the display
	foundAt  time.Time
}

// NewLink reads dir/display.json. lockPath "" means no device lock (Windows).
func NewLink(dir, lockPath string) *Link {
	path := filepath.Join(dir, "display.json")
	l := &Link{dir: dir, lockPath: lockPath, size: LoadSize(path), scan: ble.Scan, reports: make(chan buttons.Report, 64)}
	l.sleep, l.hold = LoadSleep(path)
	if l.sleep > 0 {
		l.hear() // the silent limit runs from the start: a sleeping panel that never wakes must show
	}
	l.open = func(ctx context.Context, target string) (device, ble.Found, error) { // ble.Open, with the time of the link
		f, err := ble.FindTarget(ctx, target) // target "": the only OpenDisplay device in range
		if err != nil {
			return nil, f, err
		}
		d, err := l.login(ctx, f, target)
		return d, f, err
	}
	l.dial = func(ctx context.Context, f ble.Found) (device, error) { // ble.OpenFound, with the time of the link
		return l.login(ctx, f, f.Address)
	}
	return l
}

// openWith is a variable for the test of login: the real one needs Bluetooth.
var openWith = ble.OpenWith

// login connects to f, which the scan for target found, and opens it with its key file. It sets l.linked.
func (l *Link) login(ctx context.Context, f ble.Found, target string) (device, error) {
	o, err := openWith(ctx, f, ble.OpenOptions{Target: target, Connected: func(*ble.Conn) { l.linked = time.Now() }})
	if err != nil {
		return nil, refused(err) // not a nil *Device in a non-nil interface
	}
	return o.Device, nil
}

// errUnclaimed tells the person what to do when the display has a key file but answers as unclaimed: the frame
// would go with no encryption, and another device can answer so with the address of the display.
var errUnclaimed = errors.New(`the display says it is not claimed, but it has a key file: run "opendisplay claim", or delete its key file`)

// errNoKey refuses the first display of a run when it has no key file and another display has one. The text has no
// address, unlike the error of [opendisplay.CheckNamed].
var errNoKey = errors.New("a display with no key file answered, but another display has one; wake your display")

// ErrRefused is the error of a command that the display answered with a refusal: the link is good.
var ErrRefused = errors.New("the display refused the command")

// The other failures of a link that already tell the person what to do: see [Plain].
var (
	errOtherDisplay = errors.New("another display answered; restart stillboard to use it")
	errNoBuzzer     = fmt.Errorf("%w: this display has no buzzer", ErrRefused)
	errBadSize      = errors.New("stillboard supports 1 to 4000 px")
)

// ErrInUse is the error of a device lock that another program holds.
var ErrInUse = errors.New("the display is in use by another program")

// TryLock takes the device lock at path without a wait; a held lock gives [ErrInUse]. An empty path is no lock
// (Windows).
func TryLock(path string) (unlock func(), err error) {
	if path == "" {
		return func() {}, nil
	}
	unlock, err = devicelock.Try(path)
	if errors.Is(err, devicelock.ErrBusy) {
		err = ErrInUse
	}
	return unlock, err
}

// refused gives the error of a failed open: err, or [errUnclaimed] in its place. The library closed the link.
func refused(err error) error {
	if errors.Is(err, opendisplay.ErrUnclaimed) {
		return errUnclaimed
	}
	return err
}

// Buttons gives the advert data of the display for a buttons.Tracker: from the scan while no link is open, and
// from the link (see Poll and Send).
func (l *Link) Buttons() <-chan buttons.Report { return l.reports }

// ButtonInputs gives the binary inputs of the last connect, nil when there are none. [buttons.Tracker] reads their
// button bytes.
func (l *Link) ButtonInputs() []config.BinaryInputs { return l.inputs }

// Awake reports whether the panel takes a connect now. A panel that does not sleep always does. A sleeping panel
// does over an open link, or less than [awakeFor] after a fresh advert.
func (l *Link) Awake() bool {
	noWait := l.ungated.Load() || l.sleep == 0 || l.dev != nil
	if noWait {
		return true
	}
	t := l.seen.Load()
	return t != nil && time.Since(*t) < awakeFor
}

// SetSleepGate turns the wait for a sleeping panel on (the default) or off, by display.sleep_gate.
func (l *Link) SetSleepGate(on bool) { l.ungated.Store(!on) }

// Rebooted reports whether a connect after the last good [Link.Send] saw the reboot flag of the display. That connect
// cleared the flag, so the later adverts do not have it.
func (l *Link) Rebooted() bool { return l.rebooted }

// SleepTime is the deep sleep time of the panel, 0 when it does not sleep.
func (l *Link) SleepTime() time.Duration { return l.sleep }

// sawAwake records that the panel is awake now.
func (l *Link) sawAwake() {
	now := time.Now().Round(0) // wall clock: the age must count a suspend
	l.seen.Store(&now)
}

// SilentAfter is how long a display can be silent before it is not found: 3 min, but a sleeping panel can miss one
// wake, so at least 2 x (sleep + hold) and 1 min. spec/lean/Sleep.lean proves this rule.
func SilentAfter(sleep, hold time.Duration) time.Duration {
	if sleep == 0 {
		return silentFor
	}
	return max(silentFor, 2*(sleep+hold)+time.Minute)
}

// silentAfter is [SilentAfter] of the sleep times of the panel.
func (l *Link) silentAfter() time.Duration { return SilentAfter(l.sleep, l.hold) }

// Poll reads the buttons between sends. Call it every 1 s. An open link: it reads the advert data over it, then closes a
// per update link whose time is over. No link: it keeps the scan on. It gives the scrubbed error of a read or of a scan
// that ended, and [ble.ErrNotFound] after [Link.silentAfter] with no advert.
func (l *Link) Poll() error {
	// Step 1: an open link: read over it, because the display sends no adverts then. A failed read closes it too.
	if l.dev != nil {
		err := l.readMSD()
		over := !l.until.IsZero() && !time.Now().Before(l.until)
		if err != nil || over {
			_ = l.release()
			_ = l.listen()
		}
		if err != nil {
			return l.scrub(fmt.Errorf("read the buttons over the link: %w", err))
		}
		return nil
	}
	// Step 2: no link: keep the scan on, check for a silent display and read the button baseline when it is due.
	err := l.listen()
	if t, limit := l.heard.Load(), l.silentAfter(); t != nil && time.Since(*t) > limit {
		err = fmt.Errorf("%w: %w", ble.ErrNotFound, cmp.Or(err, fmt.Errorf("no advert for %d min", limit/time.Minute)))
	}
	if err == nil && l.needsBaseline() {
		err = l.readBaseline()
	}
	return l.scrub(err)
}

// needsBaseline reports whether [Link.Poll] connects for the button baseline now.
func (l *Link) needsBaseline() bool {
	missing := l.size.Buttons && !l.based && l.addr != ""
	due := l.reads < readTries && time.Since(l.readAt) >= readEvery
	return missing && due
}

// readBaseline reads the buttons on a new link. A sleeping panel gets no connect: that is no error and no try.
func (l *Link) readBaseline() error {
	ctx := context.Background()
	if !l.reported() { // a scan ends after 10 s, but a connect that is slow is still good
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	err := l.fresh(ctx, l.readMSD)
	if errors.Is(err, ErrAsleep) {
		return nil
	}
	if err == nil {
		l.sawAwake() // the read took a while: a frame that waits can still follow
	}
	l.reads, l.readAt = l.reads+1, time.Now()
	return err
}

// hear records a sign of the display. The monotonic clock stops in a suspend, so a wake does not look like a silence.
func (l *Link) hear() {
	now := time.Now()
	l.heard.Store(&now)
}

// readMSD reads the advert data over the link and gives it to Buttons.
func (l *Link) readMSD() error {
	msd, err := l.dev.ReadMSD()
	if err == nil {
		l.hear()
		l.based = l.report(buttons.Link, msd) || l.based
	}
	return err
}

// report gives the advert data msd to Buttons, and tells whether it went there.
func (l *Link) report(src buttons.Source, msd []byte) bool {
	a, err := advert.Parse(msd)
	if err != nil {
		return false
	}
	select {
	case l.reports <- buttons.Report{Source: src, Advert: a, At: time.Now()}:
		return true
	default: // a full channel drops the report; the next report of the button (its release) gives its press
		return false
	}
}

// listen starts the scan when no link is open, a connect found the display and no scan runs. It gives the error
// of a scan that ended by itself.
func (l *Link) listen() error {
	// Step 1: stop when a link is open, a scan runs, or no display is known and it does not sleep: a sleeping panel
	// is found by its advert. Take the error of a scan that ended.
	addr := l.Address()
	linked, unknown := l.dev != nil, addr == "" && l.sleep == 0
	if linked || unknown {
		return nil
	}
	var err error
	if l.scanDone != nil {
		select {
		case <-l.scanDone:
			err = l.scanErr
		default:
			return nil // it runs
		}
	}
	// Step 2: start a new scan that gives the reports of the display to Buttons.
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	l.scanStop, l.scanDone = stop, done
	go func() {
		defer close(done)
		var last []byte
		again := false
		l.scanErr = l.scan(ctx, func(f ble.Found) {
			otherDisplay := addr != "" && f.Address != addr
			staleStranger := addr == "" && f.Cached // it must not replace a fresh report of another display
			if otherDisplay || staleStranger {
				return
			}
			l.foundMu.Lock()
			l.found, l.foundAt = f, time.Now().Round(0) // wall clock: the age must count a suspend
			l.foundMu.Unlock()
			if f.Cached {
				return // BlueZ data from before this scan, of any age: a press tracker must not see it
			}
			l.hear()
			l.sawAwake()
			// the same data comes again with each RSSI change: give new data twice, because the press tracker
			// takes its baseline from a report that comes twice (a single report can be a BlueZ cache replay)
			if !bytes.Equal(f.MSD, last) {
				last, again = f.MSD, true
				l.report(buttons.Advert, f.MSD)
			} else if again {
				again = false
				l.report(buttons.Advert, f.MSD)
			}
		})
	}()
	return err
}

// reported tells whether the last scan report of the display is good for a connect. The scan can run.
func (l *Link) reported() bool {
	l.foundMu.Lock()
	defer l.foundMu.Unlock()
	return l.found.Address != "" && time.Since(l.foundAt) < foundFor
}

// scanStopLimit is how long [Link.stopScan] waits. The library bounds each D-Bus call of the stop at 30 s.
var scanStopLimit = 10 * time.Second

// stopScan stops the scan and waits for its end. A connect reads what the scan writes, so it needs it stopped.
// A scan that does not end in [scanStopLimit] gives an error, and the next call waits for it again.
func (l *Link) stopScan() error {
	if l.scanDone == nil {
		return nil
	}
	l.scanStop()
	select {
	case <-l.scanDone:
	case <-time.After(scanStopLimit):
		return errors.New("the Bluetooth scan does not stop")
	}
	l.scanStop, l.scanDone = nil, nil
	return nil
}

// Size is the display size from the last connect, else from display.json.
func (l *Link) Size() Size { return l.size }

// Name is the device name of the last connect, or "". Show it only in the app window.
func (l *Link) Name() string { return l.name }

// Address is the address of the last connect, or "". Show it only in the app window.
func (l *Link) Address() string { return l.addr }

// Chirp plays the chirp with no frame. Its error is scrubbed.
func (l *Link) Chirp(ctx context.Context) error { return l.fresh(ctx, l.buzz) }

// buzz plays the chirp on the open link.
func (l *Link) buzz() error {
	m, err := payload.BuzzerMelody(chirp, payload.DefaultMelodyOptions())
	if err != nil {
		return err
	}
	err = l.dev.Buzzer(0, m)
	if err != nil && strings.Contains(err.Error(), "refused") { // the library has no error type for a refusal
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}
	return err
}

// SetVolume writes the buzzer duty v (1 to 50) into the device config and restarts the display, as the opendisplay
// CLI "volume -set" does. The raw config holds the device key: it stays in memory. Its error is scrubbed.
func (l *Link) SetVolume(ctx context.Context, v int) error {
	return l.fresh(ctx, func() error {
		c, err := l.dev.Config()
		if err != nil {
			return err
		}
		if len(c.Buzzers) == 0 {
			return errNoBuzzer
		}
		l.state.Invalidate()               // the restart clears the panel memory: the next frame goes full
		return l.dev.SetBuzzerVolume(c, v) // writes the config and restarts the display
	})
}

// fresh runs fn on a new link, then closes it. An open link can be stale, and these actions are rare.
func (l *Link) fresh(ctx context.Context, fn func() error) (err error) {
	if l.dev != nil {
		l.sawAwake() // an open link keeps the panel awake
		if perUpdate := !l.until.IsZero(); perUpdate {
			_ = l.readMSD() // the presses since the last Poll
		}
	}
	_ = l.release()
	defer func() {
		_ = l.release()
		_ = l.listen()
		err = l.scrub(err)
	}()
	// a new size needs no frame here: the loop paints at the new size at its next pass
	if err := l.connect(ctx, &Sent{}); err != nil && err != ErrSize {
		return err
	}
	return fn()
}

// Warm opens the link for a frame that goes at due, or keeps an open one for it: the next [Link.Send] uses it. It opens
// none to a panel that sleeps or with no fresh scan report. A new size is no error: the caller paints at [Link.Size]
// anyway. A failed connect gives its scrubbed error and starts the scan again.
func (l *Link) Warm(ctx context.Context, due time.Time) error {
	if l.dev == nil {
		if l.sleep > 0 || !l.reported() {
			return nil
		}
		err := l.connect(ctx, &l.early)
		if err == ErrSize {
			l.state.Invalidate() // the first frame at the new size goes in full
		} else if err != nil {
			_ = l.release()
			_ = l.listen()
			return l.scrub(err)
		}
		l.until = time.Now().Add(spare)
	}
	if end := due.Add(spare); !l.until.IsZero() && end.After(l.until) { // zero: a held link
		l.until = end
	}
	return nil
}

// Send shows f on the display and plays the chirp when o.Chirp. After a good per update send, the next [Link.Poll]
// reads the buttons and closes the link, so the caller does not wait for the close.
// Every error except ErrSize is scrubbed of the address and the name.
func (l *Link) Send(ctx context.Context, f Frame, o SendOptions) (sent Sent, err error) {
	// Step 1: at the end, close the link or set when Poll closes it. An open link keeps a panel that sleeps awake.
	sent, l.early = l.early, Sent{}
	defer func() {
		l.until = time.Time{}
		switch {
		case err != nil:
			_ = l.release()
		case o.Mode != "held":
			l.reads, l.readAt, l.until = 0, time.Time{}, time.Now().Add(linger)
			if l.sleep > 0 {
				_ = l.readMSD()
				_ = l.release()
			}
		}
		sent.Stages.Close, l.closing = l.closing, 0
		_ = l.listen()
		if err != ErrSize {
			err = l.scrub(err)
		}
	}()
	// Step 2: read the battery again over a link of Warm: its reading can be too soon after the last upload.
	if sent.MV > 0 {
		if msd, err := l.dev.ReadMSD(); err == nil {
			sent.battery(msd)
		}
	}
	// Step 3: send the frame. A lost link gets one retry on a new link.
	if o.Full {
		l.state.Invalidate()
	}
	for try := 0; ; try++ {
		if l.dev == nil {
			if err := l.connect(ctx, &sent); err != nil {
				return sent, err
			}
		}
		uo := l.upload
		uo.FullAfter, uo.Rebooted = o.FullAfter, l.rebooted
		of := opendisplay.Frame{Data: f.Data}
		if l.compress {
			of.Compressed = imaging.Compress(f.Data)
		}
		dev, before := l.dev, l.dev.BytesSent()
		begin := time.Now()
		first, last := begin, begin // when data went out; a refused partial that goes full starts the count again
		uo.Progress = func(int, int) {
			if last = time.Now(); first.Equal(begin) {
				first = last
			}
		}
		sent.Refresh, err = dev.Update(f.Idx, of, &l.state, uo)
		sent.Stages.Start += first.Sub(begin)
		sent.Stages.Data += last.Sub(first)
		sent.Stages.Panel += time.Since(last)
		sent.Bytes += int(dev.BytesSent() - before) // a retry adds its own bytes
		lost := errors.Is(err, opendisplay.ErrDisconnected) || errors.Is(err, opendisplay.ErrSessionLost)
		if try > 0 || !lost {
			break
		}
		_ = l.release()
		l.sawAwake() // it was awake a moment ago: connect again at once
	}
	if err != nil {
		return sent, err
	}
	// Step 4: play the chirp. Its error does not fail the send.
	l.rebooted = false
	if o.Chirp {
		sent.ChirpErr = l.scrub(l.buzz())
	}
	return sent, nil
}

// battery takes the battery reading of the advert data msd, seen now.
func (s *Sent) battery(msd []byte) {
	if a, err := advert.Parse(msd); err == nil {
		s.MV, s.Seen = a.BatteryMV, time.Now()
	}
}

// connect takes the device lock, opens the display and reads its config. It fills the battery and stages of sent.
// It connects from the last scan report when that is less than 1 min old, else with ble.Open. A panel that is not
// [Link.Awake] gives [ErrAsleep] before the scan stops.
func (l *Link) connect(ctx context.Context, sent *Sent) error {
	if !l.Awake() {
		return ErrAsleep
	}
	// Step 1: stop the scan and take the device lock.
	begin := time.Now()
	if err := l.stopScan(); err != nil {
		return err
	}
	unlock, err := TryLock(l.lockPath)
	if err != nil {
		return err
	}
	l.unlock = unlock
	// Step 2: connect, and refuse a display that is not the saved one.
	var dev device
	pin := l.Address() // after the first connect of the run, only that display
	found := l.found
	l.linked = time.Time{}
	if l.reported() {
		dev, err = l.dial(ctx, found)
	} else {
		dev, found, err = l.open(ctx, pin)
	}
	if !l.linked.IsZero() {
		sent.Stages.Connect += l.linked.Sub(begin)
		sent.Stages.Login += time.Since(l.linked)
	}
	otherDisplay := pin != "" && found.Address != "" && !strings.EqualFold(found.Address, pin) // ble.Open also matches a name
	// ble.Open applies the key rule for an empty target, but its text has the address; l.dial does not apply it
	firstDisplay := pin == "" && found.Address != ""
	var refusal error
	switch {
	case otherDisplay:
		refusal = errOtherDisplay
	case firstDisplay && opendisplay.CheckNamed("", found.Address) != nil:
		refusal = errNoKey
	}
	if refusal != nil {
		if err == nil {
			_ = dev.Close()
		}
		return refusal
	}
	if err != nil {
		return Scrub(err, found.Address, found.Name) // l.scrub does not know this display
	}
	l.hear()
	// Step 3: read the advert of the connect for the reboot flag and the battery.
	l.dev = dev
	l.rebooted = l.rebooted || found.Rebooted() // the connect clears the flag of the display: keep it until a good Update
	sent.battery(found.MSD)
	// Step 4: read the device config and set the upload options from it. Config also sets the session timeout.
	begin = time.Now()
	cfg, err := dev.Config()
	sent.Stages.Config += time.Since(begin)
	if err != nil {
		return Scrub(err, found.Address, found.Name) // l.scrub does not know this display
	}
	// only now: a display that refuses us can be the display of another person, and with no key the config read is the
	// first call that it can refuse
	if found.Address != "" {
		l.addr = found.Address
	}
	if found.Name != "" {
		l.name = found.Name
	}
	caps, err := cfg.Capabilities()
	if err != nil {
		return err
	}
	if cfg.Power != nil && sent.MV != 0 {
		sent.Chemistry = int(cfg.Power.CapacityEstimator)
	}
	l.inputs = cfg.BinaryInputs
	oldSleep, oldHold := l.sleep, l.hold
	l.sleep, l.hold = sleepTimes(cfg.Power)
	d := cfg.Displays[0] // Capabilities checked that there is one
	l.upload = opendisplay.UploadOptionsFor(d)
	l.compress = d.SupportsZlib()
	// Step 5: check the size. A new size gives ErrSize, so the caller paints again.
	s := Size{Width: int(caps.Width), Height: int(caps.Height), Rotation: caps.Rotation, Scheme: int(caps.ColorScheme),
		Buttons: len(cfg.BinaryInputs) > 0}
	if !s.valid() {
		return fmt.Errorf("the display reports a size of %d x %d px; %w", s.Width, s.Height, errBadSize)
	}
	resized := s != l.size
	l.size = s
	stale := resized || l.sleep != oldSleep || l.hold != oldHold
	if stale && s.Scheme == 0 { // a cached colour size would refuse every later start before a connect
		_ = SaveSize(filepath.Join(l.dir, "display.json"), s, l.sleep, l.hold) // only a cache: the values in memory are correct
	}
	if resized {
		l.sawAwake() // the panel just answered: the frame at the new size follows at once
		return ErrSize
	}
	return nil
}

// sleepTimes gives the deep sleep time of p and the awake hold before each sleep, 0 and 0 for a panel that does not
// sleep. The firmware sleeps only on battery power (power_mode 1).
func sleepTimes(p *config.PowerOption) (sleep, hold time.Duration) {
	if p == nil || p.PowerMode != 1 || p.DeepSleepTimeSeconds == 0 {
		return 0, 0
	}
	return time.Duration(p.DeepSleepTimeSeconds) * time.Second, time.Duration(p.SleepTimeoutMs) * time.Millisecond
}

// Close closes the link, unlocks and stops the scan.
func (l *Link) Close() error {
	err := l.stopScan()
	if rerr := l.release(); err == nil {
		err = rerr
	}
	return err
}

// release closes the link and unlocks. A reading of Warm that no Send took goes with its link.
func (l *Link) release() error {
	var err error
	if l.dev != nil {
		begin := time.Now()
		err = l.scrub(l.dev.Close())
		l.dev, l.closing = nil, time.Since(begin)
	}
	if l.unlock != nil {
		l.unlock()
		l.unlock = nil
	}
	l.early = Sent{}
	return err
}

// scrub is [Scrub] with the address and the name of the last connect.
func (l *Link) scrub(err error) error {
	return Scrub(err, l.Address(), l.name)
}
