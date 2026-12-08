package display

import (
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
	"github.com/cr2007/stillboard/lock"
)

// chirp is the melody of a new overlay.
var chirp = "C7:60 R:20 G7:80"

// device is what Link uses of *opendisplay.Device.
type device interface {
	ReadConfig() ([]byte, error)
	SetSessionTimeout(t time.Duration)
	Update(p *image.Paletted, f opendisplay.Frame, state *imaging.PartialState, o opendisplay.UploadOptions) (opendisplay.UpdateResult, error)
	Buzzer(instance byte, cfg payload.BuzzerActivateConfig) error
	WriteConfig(data []byte) error
	Reboot() error
	Close() error
}

// Link drives the display. It is not safe for concurrent use.
type Link struct {
	dir, lockPath string
	size          Size
	open          func(ctx context.Context) (device, ble.Found, error)

	dev      device
	unlock   func()
	known    []string // the address of the last connect, in two forms, in memory only, for scrub
	name     string   // the device name of the last connect, in memory only, for scrub
	upload   opendisplay.UploadOptions
	compress bool
	rebooted bool
	state    imaging.PartialState // in memory only: it holds pane names and the overlay text
}

// NewLink reads dir/display.json. lockPath "" means no device lock (Windows).
func NewLink(dir, lockPath string) *Link {
	l := &Link{dir: dir, lockPath: lockPath, size: LoadSize(filepath.Join(dir, "display.json"))}
	l.open = func(ctx context.Context) (device, ble.Found, error) {
		d, f, err := ble.Open(ctx, "", "")
		if err != nil {
			return nil, f, err // not a nil *Device in a non-nil interface
		}
		return d, f, nil
	}
	return l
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
func (l *Link) Chirp(ctx context.Context) error {
	return l.fresh(ctx, func() error {
		m, err := payload.BuzzerMelody(chirp, payload.DefaultMelodyOptions())
		if err != nil {
			return err
		}
		return l.dev.Buzzer(0, m)
	})
}

// SetVolume writes the buzzer duty v (1 to 50) into the device config and restarts the display, as the
// opendisplay CLI "volume -set" does. The raw config holds the device key: it stays in memory. Its error is scrubbed.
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
		for i := range c.Buzzers {
			c.Buzzers[i].DutyPercent = uint8(v)
		}
		if raw, err = config.Serialize(c); err != nil {
			return err
		}
		if err := l.dev.WriteConfig(raw); err != nil {
			return err
		}
		l.state.Invalidate() // the restart clears the panel memory: the next frame goes full
		return l.dev.Reboot()
	})
}

// fresh runs fn on a new link, then closes it. A held link can be stale, and these actions are rare.
func (l *Link) fresh(ctx context.Context, fn func() error) (err error) {
	_ = l.Close()
	defer func() {
		_ = l.Close()
		err = l.scrub(err)
	}()
	// a new size needs no frame here: the loop paints at the new size at its next pass
	if err := l.connect(ctx, &Sent{}); err != nil && err != ErrSize {
		return err
	}
	return fn()
}

// Send shows f on the display and plays the chirp when o.Chirp.
// Every error except ErrSize is scrubbed of the address and the name.
func (l *Link) Send(ctx context.Context, f Frame, o SendOptions) (sent Sent, err error) {
	defer func() {
		if err != nil || o.Mode != "held" {
			_ = l.Close()
		}
		if err != ErrSize {
			err = l.scrub(err)
		}
	}()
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
		sent.Refresh, err = l.dev.Update(f.Idx, of, &l.state, uo)
		if try > 0 || !errors.Is(err, opendisplay.ErrDisconnected) && !errors.Is(err, opendisplay.ErrSessionLost) {
			break
		}
		_ = l.Close()
	}
	if err != nil {
		return sent, err
	}
	l.rebooted = false
	if o.Chirp {
		m, cerr := payload.BuzzerMelody(chirp, payload.DefaultMelodyOptions())
		if cerr == nil {
			cerr = l.dev.Buzzer(0, m)
		}
		sent.ChirpErr = l.scrub(cerr)
	}
	return sent, nil
}

// connect takes the device lock, opens the display and reads its config. It fills the battery fields of sent.
func (l *Link) connect(ctx context.Context, sent *Sent) error {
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
	dev, found, err := l.open(ctx)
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
	l.dev = dev
	a, aerr := advert.Parse(found.MSD)
	l.rebooted = aerr == nil && a.RebootFlag
	if aerr == nil {
		sent.MV, sent.Seen = a.BatteryMV, time.Now()
	}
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
	d := cfg.Displays[0] // Capabilities checked that there is one
	l.upload = opendisplay.UploadOptions{
		Pipe: d.SupportsPipeWrite(), StreamingDecompress: d.SupportsStreamingDecompression(),
		Partial: imaging.PartialUpdateSupport(d.PartialUpdateSupport), Scheme: imaging.ColorScheme(caps.ColorScheme),
	}
	l.compress = d.SupportsZip() || d.SupportsStreamingDecompression()
	s := Size{Width: int(caps.Width), Height: int(caps.Height), Rotation: caps.Rotation, Scheme: int(caps.ColorScheme)}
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

// Close closes a held link and unlocks.
func (l *Link) Close() error {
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
		re := regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}_])` + regexp.QuoteMeta(l.name) + `($|[^\p{L}\p{N}_])`)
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
