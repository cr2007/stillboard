package display

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/advert"
	"github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/imaging"
	"github.com/cr2007/go-opendisplay/payload"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/buttons"
	"github.com/cr2007/stillboard/lock"
)

// chirp is the melody of a new overlay.
const chirp = "C7:60 R:20 G7:80"

// foundFor is how long a scan report is good for a connect. An older one: ble.Open scans again.
const foundFor = time.Minute

// device is what Link uses of *opendisplay.Device.
type device interface {
	ReadConfig() ([]byte, error)
	ReadMSD() ([]byte, error)
	SetSessionTimeout(t time.Duration)
	Update(p *image.Paletted, f opendisplay.Frame, state *imaging.PartialState, o opendisplay.UploadOptions) (opendisplay.UpdateResult, error)
	Buzzer(instance byte, cfg payload.BuzzerActivateConfig) error
	SetBuzzerVolume(c *config.Config, percent int) error
	Close() error
	BytesSent() uint64
}

// Link drives the display and reads its buttons. It is not safe for concurrent use. Its scan runs on a goroutine
// of its own while no link is open.
type Link struct {
	dir, lockPath string
	size          Size
	open          func(ctx context.Context, target string) (device, ble.Found, error) // ble.Open: a 5 s scan, then a connect
	dial          func(f ble.Found) (device, error)                                   // a connect from a scan report
	scan          func(ctx context.Context, fn func(ble.Found)) error                 // ble.Scan

	dev      device
	unlock   func()
	known    []string // the address of the last connect, in two forms, in memory only, for scrub
	name     string   // the device name of the last connect, in memory only, for scrub
	upload   opendisplay.UploadOptions
	compress bool
	rebooted bool
	state    imaging.PartialState // in memory only: it holds pane names and the overlay text
	index    int                  // the button byte of the last connect
	reports  chan buttons.Report  // to Buttons

	// The scan goroutine writes these. The other methods read them only after the scan ends (scanDone).
	scanStop context.CancelFunc
	scanDone chan struct{}
	scanErr  error
	found    ble.Found // the last scan report of the display
	foundAt  time.Time
}

// NewLink reads dir/display.json. lockPath "" means no device lock (Windows).
func NewLink(dir, lockPath string) *Link {
	l := &Link{dir: dir, lockPath: lockPath, size: LoadSize(filepath.Join(dir, "display.json")),
		scan: ble.Scan, reports: make(chan buttons.Report, 64)}
	l.open = func(ctx context.Context, target string) (device, ble.Found, error) {
		d, f, err := ble.Open(ctx, target, "") // target "": the only OpenDisplay device in range
		if err != nil {
			return nil, f, refused(d, err) // not a nil *Device in a non-nil interface
		}
		return d, f, nil
	}
	l.dial = func(f ble.Found) (device, error) { // what ble.Open does after its scan
		conn, err := ble.Connect(f)
		if err != nil {
			return nil, err
		}
		d, _, err := opendisplay.OpenKeyFile(conn, "", f.Address)
		if err != nil {
			if d == nil {
				_ = conn.Close() // else refused closes it through d
			}
			return nil, refused(d, err)
		}
		return d, nil
	}
	return l
}

// errUnclaimed tells the person what to do when the display has a key file but answers as unclaimed: the frame
// would go with no encryption, and another device can answer so with the address of the display.
var errUnclaimed = errors.New(`the display says it is not claimed, but it has a key file: run "opendisplay claim", or delete its key file`)

// refused closes d after a failed open, because the library gives the device with [opendisplay.ErrUnclaimed]. It
// gives err, or [errUnclaimed] in its place.
func refused(d *opendisplay.Device, err error) error {
	if d != nil {
		_ = d.Close()
	}
	if errors.Is(err, opendisplay.ErrUnclaimed) {
		return errUnclaimed
	}
	return err
}

// Buttons gives the advert data of the display for a buttons.Tracker: from the scan while no link is open, and
// from the link (see Poll and Send).
func (l *Link) Buttons() <-chan buttons.Report { return l.reports }

// ButtonIndex is the button byte of the last connect: binary_inputs[0].button_data_byte_index, 0 when there is none.
func (l *Link) ButtonIndex() int { return l.index }

// Poll keeps the buttons read between sends. Call it every 1 s. A held link: it reads the advert data over the
// link (ReadMSD), because the display sends no adverts then; a failed read closes the link. No link: it starts
// the scan when none runs, and gives the error of a scan that ended by itself. Its error is scrubbed.
func (l *Link) Poll() error {
	if l.dev == nil {
		return l.scrub(l.listen())
	}
	if err := l.readMSD(); err != nil {
		_ = l.release()
		_ = l.listen()
		return l.scrub(fmt.Errorf("read the buttons over the link: %w", err))
	}
	return nil
}

// readMSD reads the advert data over the link and gives it to Buttons.
func (l *Link) readMSD() error {
	msd, err := l.dev.ReadMSD()
	if err == nil {
		l.report(buttons.Link, msd)
	}
	return err
}

// report gives the advert data msd to Buttons.
func (l *Link) report(src buttons.Source, msd []byte) {
	a, err := advert.Parse(msd)
	if err != nil {
		return
	}
	select {
	case l.reports <- buttons.Report{Source: src, Advert: a, At: time.Now()}:
	default: // shortcut: a full channel drops the report; the next report of the button (its release) gives its press
	}
}

// listen starts the scan when no link is open, a connect found the display and no scan runs. It gives the error
// of a scan that ended by itself.
func (l *Link) listen() error {
	addr := l.Address()
	if l.dev != nil || addr == "" {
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
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	l.scanStop, l.scanDone = stop, done
	go func() {
		defer close(done)
		var last []byte
		again := false
		l.scanErr = l.scan(ctx, func(f ble.Found) {
			if f.Address != addr { // another display
				return
			}
			l.found, l.foundAt = f, time.Now()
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

// stopScan stops the scan and waits for its end. One process can run one scan, so a connect needs it stopped.
func (l *Link) stopScan() {
	if l.scanDone == nil {
		return
	}
	l.scanStop()
	<-l.scanDone
	l.scanStop, l.scanDone = nil, nil
}

// Size is the display size from the last connect, else from display.json.
func (l *Link) Size() Size { return l.size }

// Name is the device name of the last connect, or "". Show it only in the app window.
func (l *Link) Name() string { return l.name }

// Address is the address of the last connect, or "". Show it only in the app window.
func (l *Link) Address() string {
	if len(l.known) == 0 {
		return ""
	}
	return l.known[0]
}

// Chirp plays the chirp with no frame. Its error is scrubbed.
func (l *Link) Chirp(ctx context.Context) error { return l.fresh(ctx, l.buzz) }

// buzz plays the chirp on the open link.
func (l *Link) buzz() error {
	m, err := payload.BuzzerMelody(chirp, payload.DefaultMelodyOptions())
	if err != nil {
		return err
	}
	return l.dev.Buzzer(0, m)
}

// SetVolume writes the buzzer duty v (1 to 50) into the device config and restarts the display, with the
// library helper that the opendisplay CLI "volume -set" also uses. The raw config holds the device key: it stays in memory. Its error is scrubbed.
func (l *Link) SetVolume(ctx context.Context, v int) error {
	return l.fresh(ctx, func() error {
		raw, err := l.dev.ReadConfig()
		if err != nil {
			return err
		}
		c, err := config.Parse(raw, false)
		if err != nil {
			return err
		}
		if len(c.Buzzers) == 0 {
			return errors.New("this display has no buzzer")
		}
		l.state.Invalidate()               // the restart clears the panel memory: the next frame goes full
		return l.dev.SetBuzzerVolume(c, v) // writes the config and restarts the display
	})
}

// fresh runs fn on a new link, then closes it. A held link can be stale, and these actions are rare.
func (l *Link) fresh(ctx context.Context, fn func() error) (err error) {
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

// Send shows f on the display and plays the chirp when o.Chirp. Per update, it reads the advert data over the
// link before the close, for the presses during the send.
// Every error except ErrSize is scrubbed of the address and the name.
func (l *Link) Send(ctx context.Context, f Frame, o SendOptions) (sent Sent, err error) {
	defer func() {
		if err == nil && o.Mode != "held" {
			_ = l.readMSD()
		}
		if err != nil || o.Mode != "held" {
			_ = l.release()
		}
		_ = l.listen()
		if err != ErrSize {
			err = l.scrub(err)
		}
	}()
	// Step 1: send the frame. A lost link gets one retry on a new link.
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
		sent.Refresh, err = dev.Update(f.Idx, of, &l.state, uo)
		sent.Bytes += int(dev.BytesSent() - before) // a retry adds its own bytes
		if try > 0 || !errors.Is(err, opendisplay.ErrDisconnected) && !errors.Is(err, opendisplay.ErrSessionLost) {
			break
		}
		_ = l.release()
	}
	if err != nil {
		return sent, err
	}
	// Step 2: play the chirp. Its error does not fail the send.
	l.rebooted = false
	if o.Chirp {
		sent.ChirpErr = l.scrub(l.buzz())
	}
	return sent, nil
}

// connect takes the device lock, opens the display and reads its config. It fills the battery fields of sent.
// It connects from the last scan report when that is less than 1 min old, else with ble.Open.
func (l *Link) connect(ctx context.Context, sent *Sent) error {
	// Step 1: stop the scan and take the device lock.
	l.stopScan()
	if l.lockPath != "" {
		unlock, err := lock.Try(l.lockPath)
		if errors.Is(err, lock.ErrBusy) {
			return errors.New("the display is in use by another program")
		}
		if err != nil {
			return err
		}
		l.unlock = unlock
	}
	// Step 2: connect, and refuse a display that is not the saved one.
	var dev device
	pin := l.Address() // after the first connect of the run, only that display
	found, err := l.found, error(nil)
	if found.Address != "" && time.Since(l.foundAt) < foundFor {
		dev, err = l.dial(found)
	} else {
		dev, found, err = l.open(ctx, pin)
	}
	if pin != "" && found.Address != "" && !strings.EqualFold(found.Address, pin) { // ble.Open also matches a name
		if err == nil {
			_ = dev.Close()
		}
		return errors.New("another display answered; restart stillboard to use it")
	}
	if found.Address != "" {
		// the key file name holds the address with no colons
		l.known = []string{found.Address, strings.ReplaceAll(found.Address, ":", "")}
	}
	if found.Name != "" {
		l.name = found.Name
	}
	if err != nil {
		return err
	}
	// Step 3: read the advert of the connect for the reboot flag and the battery.
	l.dev = dev
	a, aerr := advert.Parse(found.MSD)
	l.rebooted = aerr == nil && a.RebootFlag
	if aerr == nil {
		sent.MV, sent.Seen = a.BatteryMV, time.Now()
	}
	// Step 4: read the device config and set the upload options from it.
	raw, err := dev.ReadConfig()
	if err != nil {
		return err
	}
	cfg, err := config.Parse(raw, false)
	if err != nil {
		return err
	}
	caps, err := cfg.Capabilities()
	if err != nil {
		return err
	}
	if cfg.Security != nil {
		dev.SetSessionTimeout(time.Duration(cfg.Security.SessionTimeoutSeconds) * time.Second)
	}
	if cfg.Power != nil && sent.MV != 0 {
		sent.Chemistry = int(cfg.Power.CapacityEstimator)
	}
	l.index = 0
	if len(cfg.BinaryInputs) > 0 { // the buttons of one input block share one byte
		l.index = int(cfg.BinaryInputs[0].ButtonDataByteIndex)
	}
	d := cfg.Displays[0] // Capabilities checked that there is one
	l.upload = opendisplay.UploadOptions{
		Pipe: d.SupportsPipeWrite(), StreamingDecompress: d.SupportsStreamingDecompression(),
		Partial: imaging.PartialUpdateSupport(d.PartialUpdateSupport), Scheme: imaging.ColorScheme(caps.ColorScheme),
	}
	l.compress = d.SupportsZip() || d.SupportsStreamingDecompression()
	// Step 5: check the size. A new size gives ErrSize, so the caller paints again.
	s := Size{Width: int(caps.Width), Height: int(caps.Height), Rotation: caps.Rotation, Scheme: int(caps.ColorScheme),
		Buttons: len(cfg.BinaryInputs) > 0}
	if !s.valid() {
		return fmt.Errorf("the display reports a size of %d x %d px; stillboard supports 1 to 4000 px", s.Width, s.Height)
	}
	if s != l.size {
		l.size = s
		if s.Scheme == 0 { // a cached colour size would refuse every later start before a connect
			_ = SaveSize(filepath.Join(l.dir, "display.json"), s) // only a cache: the size in memory is correct
		}
		return ErrSize
	}
	return nil
}

// Close closes a held link, unlocks and stops the scan.
func (l *Link) Close() error {
	l.stopScan()
	return l.release()
}

// release closes a held link and unlocks.
func (l *Link) release() error {
	var err error
	if l.dev != nil {
		err = l.scrub(l.dev.Close())
		l.dev = nil
	}
	if l.unlock != nil {
		l.unlock()
		l.unlock = nil
	}
	return err
}

// linkAddress matches a MAC address with ":", "_" or "-" between the bytes.
var linkAddress = regexp.MustCompile(`(?i)([0-9a-f]{2}[:_-]){5}[0-9a-f]{2}`)

// scrub gives err with the known address and name, and every MAC address, as "<display>".
func (l *Link) scrub(err error) error {
	if err == nil {
		return nil
	}
	orig := err.Error()
	s := orig
	for _, k := range l.known {
		if k != "" {
			s = regexp.MustCompile("(?i)"+regexp.QuoteMeta(k)).ReplaceAllLiteralString(s, "<display>")
		}
	}
	// a short name is a common word: scrub a whole word of 4 or more characters only
	if utf8.RuneCountInString(l.name) >= 4 {
		// the edges need no word character; run twice so two names with one space between both go
		// the advert name is raw bytes: each invalid byte goes as U+FFFD, which matches that byte in the text
		re := regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}_])` + regexp.QuoteMeta(string([]rune(l.name))) + `($|[^\p{L}\p{N}_])`)
		for range 2 {
			s = re.ReplaceAllString(s, "${1}<display>${2}")
		}
	}
	s = linkAddress.ReplaceAllLiteralString(s, "<display>")
	if s == orig {
		return err // nothing to scrub: keep the chain for errors.Is
	}
	return errors.New(s)
}
