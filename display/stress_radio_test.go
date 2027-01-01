package display_test

import (
	"cmp"
	"context"
	"errors"
	"image"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/imaging"
	"github.com/cr2007/go-opendisplay/payload"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/display"
)

// The stage times of a send with no fault. The connect time comes from the real sends.
const (
	loginTime    = 200 * time.Millisecond
	configTime   = 100 * time.Millisecond
	partialData  = 1400 * time.Millisecond
	partialPanel = 2400 * time.Millisecond
	fullData     = 700 * time.Millisecond
	fullPanel    = 4200 * time.Millisecond
	closeTime    = 2100 * time.Millisecond // BlueZ waits 2 s before it ends a link
	connectLimit = 20 * time.Second        // BlueZ gives up a connect after this time
	pressFor     = 150 * time.Millisecond  // a quick tap: the scan often sees only the release
	pressEvery   = 8 * time.Second         // the panel counts to 15, and the tracker takes at most 4 presses at a time
	maxPresses   = 15                      // press 16 has count 0: its release reads as a restart (docs/spec/loop.md)
	panelAddress = "AA:BB:CC:DD:EE:FF"
)

// stage is the part of a link in which the radio drops it.
type stage string

const (
	inConnect stage = "connect"
	inLogin   stage = "login"
	inConfig  stage = "config"
	inData    stage = "data"
	inPanel   stage = "panel"
	inIdle    stage = "idle" // the link is open and nothing runs on it
	inClose   stage = "close"
)

// panel is a timed fake of the display, its buttons and BlueZ. The lock of its bench guards it: the caller of a
// method holds the lock, but for tap, resize, scan, open, dial and the methods of conn.
type panel struct {
	size        display.Size
	resized     bool          // no link read the new size yet
	sleep, hold time.Duration // the deep sleep, and the time awake before it; 0: the panel does not sleep
	goneFrom    time.Time     // the panel is out of range from here to goneTo
	goneTo      time.Time
	connectTime time.Duration
	closeTime   time.Duration
	msdTime     time.Duration
	drop        stage // the next link that comes to this stage drops in it

	link     *conn     // the link that is not closed yet
	freeAt   time.Time // the end of the last link: a sleeping panel counts its times from here
	scans    int       // the scans that run
	button   byte
	loop     int       // the publish counter of the adverts
	pubAt    time.Time // the last publish
	heard    []byte    // the last advert that a scan gave
	glass    *image.Paletted
	glasses  int  // the restarts of the panel: a refresh does not go on after one
	rebooted bool // the reboot flag of the adverts: a connect clears it
	etag     uint32
	press    int // the presses after the first ReadMSD
	pressAt  time.Time

	connects int
	dropped  int            // the links that dropped in their stage
	broken   int            // the faults that can fail a send: a failed connect, login or config read, or a held lock
	empty    int            // the good connects that carried no frame, but for a new size or a drop
	linkTime time.Duration  // from the start of each connect to the end of its close
	phases   map[string]int // the presses by the state of the link
}

// conn is one link. The embedded nil Device gives it the methods that no test calls.
type conn struct {
	display.Device
	b       *bench
	start   time.Time
	due     time.Time // the due time of the last Warm for it, or the end of its connect when that is later
	free    time.Time // since when no config read and no frame runs on the link; the time of the other calls is taken out
	up      bool
	closing bool
	lost    bool
	carried bool // a frame went over it
	resized bool // it gave a new size
	ops     int
}

// awake reports whether the panel takes a connect now.
func (b *bench) awake() bool {
	if b.link != nil && b.link.up || b.sleep == 0 {
		return true
	}
	return time.Since(b.freeAt)%(b.hold+b.sleep) < b.hold
}

// gone reports whether the panel is out of range.
func (b *bench) gone() bool { return !time.Now().Before(b.goneFrom) && time.Now().Before(b.goneTo) }

// msd gives the advert data: the button byte, 3730 mV and the publish counter, which goes on each 60 s.
func (b *bench) msd() []byte {
	for time.Since(b.pubAt) >= time.Minute {
		b.publish(b.button, b.pubAt.Add(time.Minute))
	}
	p := make([]byte, 14)
	p[0], p[12], p[13] = b.button, 0x75, byte(b.loop&15)<<4|1
	if b.rebooted {
		p[13] |= 2
	}
	return p
}

// publish puts the button byte in the adverts.
func (b *bench) publish(button byte, at time.Time) { b.button, b.pubAt, b.loop = button, at, b.loop+1 }

// tap presses the green button, unless the last press is too near. The presses start 2 s after the first good send:
// the button read of that send is their baseline.
func (b *bench) tap() {
	b.mu.Lock()
	defer b.mu.Unlock()
	tooSoon := time.Since(b.pressAt) < pressEvery
	noBaseline := b.good == nil || time.Since(b.based) < 2*time.Second
	noTap := tooSoon || noBaseline || b.stopping || b.press == maxPresses
	if noTap {
		return
	}
	b.msd()
	b.press, b.pressAt = b.press+1, time.Now()
	switch l := b.link; {
	case l == nil:
		b.phases["no link"]++
	case !l.up:
		b.phases["opens"]++
	case l.closing:
		b.phases["closes"]++
	default:
		b.phases["open"]++
	}
	b.publish(0x80|byte(b.press)<<3, time.Now())
	time.AfterFunc(pressFor, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.publish(b.button&0x7f, time.Now())
	})
}

// scan gives an advert each 1 s while no link is open. As BlueZ does, it starts with the last advert that it knows.
func (b *bench) scan(ctx context.Context, fn func(ble.Found)) error {
	b.mu.Lock()
	b.scans++
	old := b.heard
	replay := old != nil && b.sleep == 0 && !b.gone()
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.scans--
	}()
	if replay {
		fn(ble.Found{Address: panelAddress, MSD: old})
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			b.mu.Lock()
			silent := b.link != nil && !b.link.lost || b.gone() || !b.awake()
			if !silent {
				b.heard = b.msd()
			}
			msd := b.heard
			b.mu.Unlock()
			if !silent {
				fn(ble.Found{Address: panelAddress, MSD: msd})
			}
		}
	}
}

// open is ble.Open: a scan of up to 20 s, 5 s long with no target, then a connect.
func (b *bench) open(ctx context.Context, target string) (display.Device, ble.Found, error) {
	wait, limit := time.Second, time.Now().Add(connectLimit)
	if target == "" {
		wait = 5 * time.Second
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ble.Found{}, ctx.Err()
		case <-time.After(wait):
		}
		wait = time.Second
		b.mu.Lock()
		there := b.awake() && !b.gone()
		f := ble.Found{Address: panelAddress, MSD: b.msd()}
		if !there && time.Now().After(limit) {
			b.broken++
			b.mu.Unlock()
			return nil, ble.Found{}, ble.ErrNotFound
		}
		b.mu.Unlock()
		if there {
			d, err := b.dial(ctx, f)
			return d, f, err
		}
	}
}

// dial connects and logs in; the end of ctx ends the connect. A connect during a close is good at once, and then the link drops: BlueZ does this.
func (b *bench) dial(ctx context.Context, _ ble.Found) (display.Device, error) {
	// Step 1: the rules of a new link, and how it will go.
	c := &conn{b: b, start: time.Now()}
	b.mu.Lock()
	old := b.link
	b.newLink()
	b.link, b.connects = c, b.connects+1
	b.aim()
	wait := b.connectTime
	bad := b.takes(inConnect)
	switch {
	case bad:
		wait /= 2
	case b.gone(), !b.awake(), b.c.slow && b.connects%4 == 0:
		wait, bad = connectLimit, true
	}
	b.mu.Unlock()
	if old != nil {
		c.up, c.lost = true, true
		return c, nil
	}
	// Step 2: the connect and the login.
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		bad = true
	}
	b.mu.Lock()
	bad = bad || b.gone()
	c.up = !bad
	b.rebooted = b.rebooted && bad
	b.mu.Unlock()
	err := cmp.Or(ctx.Err(), errors.New("the connect failed"))
	if !bad {
		err = c.run(inLogin, loginTime)
	}
	if err != nil {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.broken++
		c.up = false
		b.end(c)
		return nil, err
	}
	return c, nil
}

// end records the end of link c.
func (b *bench) end(c *conn) {
	b.linkTime += time.Since(c.start)
	useless := c.up && !c.carried && !c.resized && !c.lost
	if useless {
		b.empty++
	}
	if b.link == c {
		b.link, b.freeAt = nil, time.Now()
	}
}

// takes reports whether the link drops in stage s, one time. A send gets one drop: its retry must work.
func (b *bench) takes(s stage) bool {
	again := b.sending && b.send.dropped
	if b.drop != s || again {
		return false
	}
	b.drop, b.dropped = "", b.dropped+1
	b.send.dropped = b.sending
	return true
}

// run takes d for stage s. A link that drops in it, or before it, gives [opendisplay.ErrDisconnected].
func (c *conn) run(s stage, d time.Duration) error {
	b := c.b
	b.mu.Lock()
	c.ops++
	dead := c.lost || b.gone()
	c.lost = dead
	drop := !dead && b.takes(s)
	b.mu.Unlock()
	if dead {
		return opendisplay.ErrDisconnected
	}
	if drop {
		d /= 2
	}
	time.Sleep(d)
	b.mu.Lock()
	defer b.mu.Unlock()
	if c.lost = c.lost || drop || b.gone(); c.lost {
		return opendisplay.ErrDisconnected
	}
	c.ops++
	if n := c.ops; b.drop == inIdle {
		time.AfterFunc(200*time.Millisecond, func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			idle := c.ops == n && !c.closing
			c.lost = c.lost || idle && b.takes(inIdle)
		})
	}
	return nil
}

// Config reads the device config.
func (c *conn) Config() (*config.Config, error) {
	err := c.run(inConfig, configTime)
	b := c.b
	b.mu.Lock()
	defer b.mu.Unlock()
	c.free = time.Now()
	if err != nil {
		b.broken++
		return nil, err
	}
	power := &config.PowerOption{CapacityEstimator: 5}
	if b.sleep > 0 {
		power.PowerMode = 1
		power.DeepSleepTimeSeconds, power.SleepTimeoutMs = uint16(b.sleep/time.Second), uint16(b.hold/time.Millisecond)
	}
	c.resized, b.resized = b.resized, false
	raw, err := config.Serialize(&config.Config{
		System: &config.SystemConfig{}, Manufacturer: &config.ManufacturerData{}, Power: power,
		Displays: []config.DisplayConfig{{PixelWidth: uint16(b.size.Width), PixelHeight: uint16(b.size.Height),
			TransmissionModes: 0x11, PartialUpdateSupport: 1}},
		BinaryInputs: []config.BinaryInputs{{}},
	})
	if err != nil {
		return nil, err
	}
	return config.Parse(raw, false)
}

// ReadMSD gives the advert data over the link.
func (c *conn) ReadMSD() ([]byte, error) {
	err := c.run("msd", c.b.msdTime)
	c.b.mu.Lock()
	defer c.b.mu.Unlock()
	c.free = c.free.Add(c.b.msdTime)
	if err != nil {
		return nil, err
	}
	return c.b.msd(), nil
}

// Buzzer plays a melody in no time.
func (c *conn) Buzzer(byte, payload.BuzzerActivateConfig) error { return c.run("buzzer", 0) }

// BytesSent is 0: no rule reads it.
func (c *conn) BytesSent() uint64 { return 0 }

// Update sends p as the library does: the changed rectangle when the panel has the etag of st, else the whole frame.
// The panel ends its refresh with or without the link, and then the glass shows the frame.
func (c *conn) Update(p *image.Paletted, _ opendisplay.Frame, st *imaging.PartialState, o opendisplay.UploadOptions) (opendisplay.UpdateResult, error) {
	// Step 1: choose the refresh.
	b := c.b
	if o.FullAfter > 0 && st.Partials >= uint32(o.FullAfter) {
		o.Partial = imaging.PartialNone
	}
	r, res := imaging.ComputePartialRegion(p, st, o.Partial, o.Scheme)
	if res == imaging.PartialNoChange && !o.Rebooted {
		return opendisplay.Unchanged, nil
	}
	b.mu.Lock()
	kind, dataTime, panelTime, count := opendisplay.UpdatedPartial, partialData, partialPanel, st.Partials+1
	if res != imaging.PartialRegion || st.Etag != b.etag {
		r, kind, dataTime, panelTime, count = p.Rect, opendisplay.UpdatedFull, fullData, fullPanel, 0
	}
	c.busy()
	c.carried = true
	s, glass := b.send, b.glasses
	if !c.lost {
		b.dataStarts(s)
	}
	b.aim()
	b.mu.Unlock()
	// Step 2: the data.
	if err := c.run(inData, dataTime); err != nil {
		st.Invalidate()
		return kind, err
	}
	// Step 3: the refresh.
	etag, begin := imaging.GenerateEtag(), time.Now()
	show := func() { b.paint(s, r, etag, glass) }
	err := c.run(inPanel, panelTime)
	if err != nil {
		st.Invalidate()
		time.AfterFunc(panelTime-time.Since(begin), show)
		return kind, err
	}
	show()
	st.Commit(etag, p)
	st.Partials = count
	b.mu.Lock()
	defer b.mu.Unlock()
	c.free = time.Now()
	return kind, nil
}

// Close ends the link: BlueZ needs [closeTime], or no time when the link is lost.
func (c *conn) Close() error {
	b := c.b
	b.mu.Lock()
	c.busy()
	c.closing = true
	wait := b.closeTime
	drop := !c.lost && b.takes(inClose)
	switch {
	case c.lost:
		wait = 0
	case drop:
		wait /= 2
	}
	b.aim()
	b.mu.Unlock()
	time.Sleep(wait)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.end(c)
	if drop {
		return errors.New("the link dropped in its close")
	}
	return nil
}

// restart restarts the panel: its glass is empty and an open link drops. The caller holds the lock.
func (b *bench) restart() {
	b.glass, b.etag, b.rebooted = nil, 0, true
	b.glasses++
	if b.link != nil {
		b.link.lost = true
	}
}

// resize gives the panel another size, as a new device config does. The panel restarts.
func (b *bench) resize() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.size.Width, b.size.Height = 696-b.size.Width, 428-b.size.Height // 296 x 128 and 400 x 300
	b.resized = true
	b.restart()
}
