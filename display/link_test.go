package display

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/devicelock"
	"github.com/cr2007/go-opendisplay/imaging"
	"github.com/cr2007/go-opendisplay/payload"
	"github.com/cr2007/go-opendisplay/transport/ble"
)

// linkFake is the display and the Bluetooth scan in one. It records each call.
type linkFake struct {
	cfg        []byte
	found      ble.Found
	openErr    error
	cfgErr     error
	updateErrs []error // returned by Update in order; nil means success
	buzzErr    error
	volErr     error // SetBuzzerVolume writes, then gives it: the answer is lost
	closeErr   error

	opens   int
	targets []string // the target of each open
	calls   []string // "update", "buzzer", "write", "reboot", "close"
	opts    []opendisplay.UploadOptions
	sawLast []bool // state.Last() != nil at each Update
	atClose func() // runs in Close
	bytes   uint64 // BytesSent: each Update adds 100
	buzz    []byte // the instance of each Buzzer call
	written []byte // the config of the last SetBuzzerVolume

	msd     []byte         // the ReadMSD answer
	msdErr  error          // the ReadMSD error
	dials   int            // connects from a scan report
	adverts chan ble.Found // the scan reports; the fake scan gives them until its ctx ends
	scanErr error          // set: the fake scan ends at once with it
	scans   atomic.Int32   // scans started
}

func (d *linkFake) ReadMSD() ([]byte, error) {
	d.calls = append(d.calls, "msd")
	return d.msd, d.msdErr
}

func (d *linkFake) scan(ctx context.Context, fn func(ble.Found)) error {
	d.scans.Add(1)
	if d.scanErr != nil {
		return d.scanErr
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case f := <-d.adverts:
			fn(f)
		}
	}
}

func (d *linkFake) Config() (*config.Config, error) {
	if d.cfgErr != nil {
		return nil, d.cfgErr
	}
	return config.Parse(d.cfg, false)
}
func (d *linkFake) BytesSent() uint64 { return d.bytes }
func (d *linkFake) Close() error {
	d.calls = append(d.calls, "close")
	if d.atClose != nil {
		d.atClose()
	}
	return d.closeErr
}

// SetBuzzerVolume does what the library helper does: set every buzzer, write the config, restart.
func (d *linkFake) SetBuzzerVolume(c *config.Config, percent int) error {
	for i := range c.Buzzers {
		c.Buzzers[i].DutyPercent = uint8(percent)
	}
	b, err := config.Serialize(c)
	if err != nil {
		return err
	}
	d.calls = append(d.calls, "write", "reboot")
	d.written = b
	return d.volErr
}

func (d *linkFake) Update(p *image.Paletted, _ opendisplay.Frame, s *imaging.PartialState, o opendisplay.UploadOptions) (opendisplay.UpdateResult, error) {
	d.calls = append(d.calls, "update")
	d.bytes += 100
	d.opts = append(d.opts, o)
	d.sawLast = append(d.sawLast, s.Last() != nil)
	if len(d.updateErrs) > 0 {
		err := d.updateErrs[0]
		d.updateErrs = d.updateErrs[1:]
		if err != nil {
			return opendisplay.UpdatedFull, err
		}
	}
	s.Commit(1, p)
	return opendisplay.UpdatedFull, nil
}

func (d *linkFake) Buzzer(instance byte, _ payload.BuzzerActivateConfig) error {
	d.calls = append(d.calls, "buzzer")
	d.buzz = append(d.buzz, instance)
	return d.buzzErr
}

func (d *linkFake) count(call string) int {
	n := 0
	for _, c := range d.calls {
		if c == call {
			n++
		}
	}
	return n
}

// linkConfig is the raw device config of one w x h monochrome display with pipe write and streaming decompression.
func linkConfig(t *testing.T, w, h uint16) []byte {
	t.Helper()
	b, err := config.Serialize(&config.Config{
		System:       &config.SystemConfig{},
		Manufacturer: &config.ManufacturerData{},
		Power:        &config.PowerOption{CapacityEstimator: 5},
		Displays:     []config.DisplayConfig{{PixelWidth: w, PixelHeight: h, TransmissionModes: 0x11, PartialUpdateSupport: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// linkAdvert is a v1 advert with 3730 mV; status 0x03 adds the reboot flag.
func linkAdvert(status byte) []byte {
	p := make([]byte, 14)
	p[12], p[13] = 0x75, status
	return p
}

// linkHome sets a temp home folder, so that a test never reads the key files of the person.
func linkHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
}

// linkNew gives a Link in a temp folder with the fake as its display, and the lock path.
func linkNew(t *testing.T) (*Link, *linkFake, string) {
	t.Helper()
	linkHome(t)
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "run", "opendisplay-device.lock")
	d := &linkFake{cfg: linkConfig(t, 800, 480), found: ble.Found{MSD: linkAdvert(0x01)}, adverts: make(chan ble.Found, 8)}
	l := NewLink(dir, lockPath)
	l.open = func(_ context.Context, target string) (device, ble.Found, error) {
		d.opens++
		d.targets = append(d.targets, target)
		if d.openErr != nil {
			return nil, d.found, d.openErr
		}
		return d, d.found, nil
	}
	l.dial = func(context.Context, ble.Found) (device, error) { d.dials++; return d, nil }
	l.scan = d.scan
	t.Cleanup(func() { l.Close() })
	return l, d, lockPath
}

func linkFrame() Frame {
	p := image.NewPaletted(image.Rect(0, 0, 800, 480), color.Palette{color.White, color.Black})
	p.Pix[5] = 1
	return Frame{Data: []byte{1, 2, 3}, Idx: p}
}

// linkLockFree fails the test when the lock at path is held.
func linkLockFree(t *testing.T, path string) {
	t.Helper()
	release, err := devicelock.Try(path)
	if err != nil {
		t.Fatalf("the lock is not free: %v", err)
	}
	release()
}

var linkPer = SendOptions{Mode: "per_update", FullAfter: 5}
var linkHeld = SendOptions{Mode: "held", FullAfter: 5}

// The link stays open after a good send, and the next Poll closes it.
func TestPerUpdate(t *testing.T) {
	l, d, lockPath := linkNew(t)
	d.atClose = func() { linkLocked(t, lockPath) } // a connect of another program in the close gives a link that drops
	for i := range 2 {
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
			t.Fatal(err)
		}
		linkLocked(t, lockPath)
		if d.opens != i+1 || d.count("close") != i {
			t.Fatalf("send %d: %d opens, %d closes, want %d, %d", i+1, d.opens, d.count("close"), i+1, i)
		}
		hangUp(t, l)
		linkLockFree(t, lockPath)
		if d.opens != i+1 || d.count("close") != i+1 {
			t.Fatalf("send %d: %d opens, %d closes, want %d", i+1, d.opens, d.count("close"), i+1)
		}
	}
	if got := d.opts[0]; !got.Pipe || !got.StreamingDecompress || got.Partial != 1 || got.FullAfter != 5 {
		t.Errorf("UploadOptions = %+v", got)
	}
}

func TestHeld(t *testing.T) {
	l, d, lockPath := linkNew(t)
	for range 2 {
		if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err != nil {
			t.Fatal(err)
		}
	}
	if d.opens != 1 || d.count("close") != 0 {
		t.Fatalf("%d opens, %d closes, want 1, 0", d.opens, d.count("close"))
	}
	if _, err := devicelock.Try(lockPath); !errors.Is(err, devicelock.ErrBusy) {
		t.Fatalf("devicelock.Try while held = %v, want ErrBusy", err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if d.count("close") != 1 {
		t.Errorf("%d closes after Close, want 1", d.count("close"))
	}
	linkLockFree(t, lockPath)

	// an error closes a held link and unlocks
	d.updateErrs = []error{opendisplay.ErrPanelBusy}
	if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err == nil {
		t.Fatal("Send = nil, want the Update error")
	}
	if d.count("close") != 2 {
		t.Errorf("%d closes after a failed held Send, want 2", d.count("close"))
	}
	linkLockFree(t, lockPath)
}

func TestHeldToPerUpdate(t *testing.T) {
	l, d, lockPath := linkNew(t)
	if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err != nil {
		t.Fatal(err)
	}
	if err := l.Poll(); err != nil || d.count("close") != 0 {
		t.Fatalf("Poll of a held link = %v, %d closes", err, d.count("close"))
	}
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	hangUp(t, l)
	if d.opens != 1 || d.count("close") != 1 {
		t.Fatalf("%d opens, %d closes, want 1, 1", d.opens, d.count("close"))
	}
	linkLockFree(t, lockPath)
}

// A held send takes over the open link of a per update send: Poll does not close it.
func TestPerUpdateToHeld(t *testing.T) {
	l, d, lockPath := linkNew(t)
	for _, o := range []SendOptions{linkPer, linkHeld} {
		if _, err := l.Send(t.Context(), linkFrame(), o); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Poll(); err != nil || d.opens != 1 || d.count("close") != 0 {
		t.Fatalf("Poll = %v, %d opens, %d closes, want 1, 0", err, d.opens, d.count("close"))
	}
	linkLocked(t, lockPath)
}

func TestFullInvalidates(t *testing.T) {
	l, d, _ := linkNew(t)
	for _, full := range []bool{false, false, true} {
		o := linkHeld
		o.Full = full
		if _, err := l.Send(t.Context(), linkFrame(), o); err != nil {
			t.Fatal(err)
		}
	}
	if want := []bool{false, true, false}; !slices.Equal(d.sawLast, want) {
		t.Errorf("Update saw a last frame: %v, want %v", d.sawLast, want)
	}
}

func TestLostLink(t *testing.T) {
	for _, lost := range []error{opendisplay.ErrDisconnected, opendisplay.ErrSessionLost} {
		l, d, lockPath := linkNew(t)
		d.updateErrs = []error{lost}
		sent, err := l.Send(t.Context(), linkFrame(), linkPer)
		if err != nil {
			t.Fatalf("%v: Send = %v, want nil", lost, err)
		}
		if sent.Bytes != 200 { // the fake adds 100 per Update: the lost try and the retry
			t.Errorf("%v: %d bytes, want 200", lost, sent.Bytes)
		}
		hangUp(t, l)
		if want := []string{"update", "close", "update", "msd", "close"}; d.opens != 2 || !slices.Equal(d.calls, want) {
			t.Errorf("%v: %d opens, calls %v, want 2, %v", lost, d.opens, d.calls, want)
		}
		linkLockFree(t, lockPath)
	}
}

func TestSizeChanged(t *testing.T) {
	l, d, lockPath := linkNew(t)
	d.cfg = linkConfig(t, 400, 300)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != ErrSize {
		t.Fatalf("Send = %v, want ErrSize", err)
	}
	want := Size{Width: 400, Height: 300}
	if got := l.Size(); got != want {
		t.Errorf("Size() = %+v, want %+v", got, want)
	}
	if got := LoadSize(filepath.Join(l.dir, "display.json")); got != want {
		t.Errorf("display.json = %+v, want %+v", got, want)
	}
	if d.count("update") != 0 {
		t.Errorf("%d updates, want 0", d.count("update"))
	}
	linkLockFree(t, lockPath)
}

// TestColourNotCached: a colour display is refused in memory, but display.json keeps no colour size,
// so it does not refuse every later start before a connect.
func TestColourNotCached(t *testing.T) {
	l, d, _ := linkNew(t)
	b, err := config.Serialize(&config.Config{
		System: &config.SystemConfig{}, Manufacturer: &config.ManufacturerData{}, Power: &config.PowerOption{},
		Displays: []config.DisplayConfig{{PixelWidth: 800, PixelHeight: 480, ColorScheme: 3}},
	})
	if err != nil {
		t.Fatal(err)
	}
	d.cfg = b
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != ErrSize {
		t.Fatalf("Send = %v, want ErrSize", err)
	}
	if got := l.Size(); got.Scheme != 3 {
		t.Errorf("Size() = %+v, want scheme 3", got)
	}
	if _, err := os.Stat(filepath.Join(l.dir, "display.json")); !os.IsNotExist(err) {
		t.Errorf("display.json written for a colour display: %v", err)
	}
}

// TestSizeBad: a size from the device that stillboard cannot paint is an error, not a new size.
func TestSizeBad(t *testing.T) {
	l, d, _ := linkNew(t)
	d.cfg = linkConfig(t, 0, 480)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err == nil || err == ErrSize {
		t.Fatalf("Send = %v, want an error that is not ErrSize", err)
	}
	if got := l.Size(); got != DefaultSize {
		t.Errorf("Size() = %+v, want DefaultSize", got)
	}
}

func TestBusy(t *testing.T) {
	l, d, lockPath := linkNew(t)
	release, err := devicelock.Try(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("Send = %v, want \"in use\"", err)
	}
	if d.opens != 0 {
		t.Errorf("%d opens, want 0", d.opens)
	}
}

// The lock folder cannot be made: the send gives the reason and does not use the display with no lock.
func TestLockFolderFails(t *testing.T) {
	l, d, _ := linkNew(t)
	file := filepath.Join(l.dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l.lockPath = filepath.Join(file, "opendisplay-device.lock")
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err == nil || d.opens != 0 {
		t.Fatalf("Send = %v with %d opens, want an error and 0", err, d.opens)
	}
}

func TestScrub(t *testing.T) {
	l, d, lockPath := linkNew(t)
	d.openErr = errors.New("connect AA:BB:CC:DD:EE:FF: le-connection-abort-by-local")
	_, err := l.Send(t.Context(), linkFrame(), linkPer)
	if err == nil || strings.Contains(err.Error(), "AA:BB") || !strings.Contains(err.Error(), "<display>") {
		t.Errorf("open error = %v, want the address as <display>", err)
	}
	linkLockFree(t, lockPath)

	const uuid = "1A2B3C4D-0000-4000-8000-00805F9B34FB"
	l, d, _ = linkNew(t)
	d.found.Address, d.found.Name = uuid, "Board1A2B"
	d.updateErrs = []error{errors.New("write " + uuid + " (Board1A2B): " + strings.ToLower(uuid) + " gone")}
	_, err = l.Send(t.Context(), linkFrame(), linkPer)
	if err == nil || strings.Contains(strings.ToUpper(err.Error()), uuid) || strings.Contains(err.Error(), "Board1A2B") ||
		!strings.Contains(err.Error(), "<display>") {
		t.Errorf("update error = %v, want the address and the name as <display>", err)
	}

	if l.scrub(nil) != nil {
		t.Error("scrub(nil) is not nil")
	}
}

// The error of the close of a held link holds the D-Bus path, so Close scrubs it.
func TestCloseErrorScrubbed(t *testing.T) {
	l, d, _ := linkNew(t)
	d.found.Address = linkAddr
	if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err != nil {
		t.Fatal(err)
	}
	d.closeErr = errors.New("disconnect " + linkAddr + ": failed")
	if err := l.Close(); err == nil || strings.Contains(err.Error(), "AA:BB") || !strings.Contains(err.Error(), "<display>") {
		t.Fatalf("Close = %v, want the address as <display>", err)
	}
}

func TestChirp(t *testing.T) {
	l, d, _ := linkNew(t)
	o := linkPer
	o.Chirp = true
	sent, err := l.Send(t.Context(), linkFrame(), o)
	if err != nil || sent.ChirpErr != nil {
		t.Fatalf("Send = %v, ChirpErr %v", err, sent.ChirpErr)
	}
	hangUp(t, l)
	if want := []string{"update", "buzzer", "msd", "close"}; !slices.Equal(d.calls, want) || !slices.Equal(d.buzz, []byte{0}) {
		t.Errorf("calls %v, buzzer instances %v, want %v, [0]", d.calls, d.buzz, want)
	}

	// a failed chirp does not fail the send, and its error is scrubbed
	l, d, _ = linkNew(t)
	d.buzzErr = errors.New("buzzer on AA:BB:CC:DD:EE:FF failed")
	sent, err = l.Send(t.Context(), linkFrame(), o)
	if err != nil || sent.ChirpErr == nil || strings.Contains(sent.ChirpErr.Error(), "AA:BB") {
		t.Errorf("Send = %v, ChirpErr %v", err, sent.ChirpErr)
	}
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil || d.count("buzzer") != 1 {
		t.Errorf("Chirp false: Send = %v, %d buzzer calls, want 1", err, d.count("buzzer"))
	}
}

// The first connect finds the display of another person, which refuses us at the open or, on a link with no key, at the
// config read. The link is not pinned to it: the next connect takes the only display in range.
func TestNoPinOnFailedConnect(t *testing.T) {
	const other = "1A2B3C4D-0000-4000-8000-00805F9B34FB" // an address on macOS
	refusal := fmt.Errorf("open %s (Other board): %w", other, opendisplay.ErrAuthRequired)
	for _, c := range []struct {
		name            string
		openErr, cfgErr error
	}{{"open", refusal, nil}, {"config read", nil, refusal}} {
		t.Run(c.name, func(t *testing.T) {
			l, d, _ := linkNew(t)
			d.found.Address, d.found.Name = other, "Other board"
			d.openErr, d.cfgErr = c.openErr, c.cfgErr
			_, err := l.Send(t.Context(), linkFrame(), linkPer)
			if !errors.Is(err, opendisplay.ErrAuthRequired) || strings.Contains(err.Error(), other) || strings.Contains(err.Error(), "Other") {
				t.Fatalf("Send = %v, want the refusal with no address and no name", err)
			}
			if l.Address() != "" || l.Name() != "" {
				t.Fatal("the link keeps the display that refused it")
			}
			d.openErr, d.cfgErr, d.found.Address = nil, nil, linkAddr
			if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil || l.Address() != linkAddr {
				t.Fatalf("send to the own display: %v", err)
			}
		})
	}
}

// The first connect has no pin. When the key folder holds a key, a display with no key file is not the display of the
// person: it gets no frame and no pin. With no key file at all, the only display in range is taken.
func TestFirstConnectKeyRule(t *testing.T) {
	const stranger = "11:22:33:44:55:66"
	for _, c := range []struct {
		name, key, found string
		refused          bool
	}{
		{"no key files", "", stranger, false},
		{"own display with its key", linkAddr, linkAddr, false},
		{"display with no key file", linkAddr, stranger, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			l, d, lockPath := linkNew(t)
			if c.key != "" {
				if err := opendisplay.SaveKey(opendisplay.KeyPath(c.key), make([]byte, 16)); err != nil { // a dummy key
					t.Fatal(err)
				}
			}
			d.found.Address = c.found
			_, err := l.Send(t.Context(), linkFrame(), linkPer)
			if !c.refused {
				if err != nil || d.count("update") != 1 || l.Address() != c.found {
					t.Fatalf("Send = %v, %d updates", err, d.count("update"))
				}
				return
			}
			if err != errNoKey || d.count("update") != 0 || d.count("close") != 1 || l.Address() != "" {
				t.Fatalf("Send = %v, calls %v, want errNoKey, a close and no pin", err, d.calls)
			}
			linkLockFree(t, lockPath)
			d.found.Address = c.key
			if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil || l.Address() != c.key {
				t.Fatalf("send to the own display: %v", err)
			}
		})
	}
}

// The key rule is for the first connect only: a key file that comes later does not refuse the pinned display.
func TestPinnedKeylessKept(t *testing.T) {
	l, d, _ := linkNew(t)
	d.found.Address = "11:22:33:44:55:66"
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if err := opendisplay.SaveKey(opendisplay.KeyPath(linkAddr), make([]byte, 16)); err != nil { // a dummy key
		t.Fatal(err)
	}
	hangUp(t, l)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatalf("the second send = %v", err)
	}
}

func TestRebooted(t *testing.T) {
	l, d, _ := linkNew(t)
	d.found.MSD = linkAdvert(0x03)
	for range 2 {
		if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err != nil {
			t.Fatal(err)
		}
	}
	if !d.opts[0].Rebooted || d.opts[1].Rebooted {
		t.Errorf("Rebooted = %v, %v, want true, false", d.opts[0].Rebooted, d.opts[1].Rebooted)
	}
}

// The firmware clears the reboot flag at each connect, also at one that sends no frame (a chirp, a failed send). The
// link keeps the flag until a good Update: else Update takes the same frame as unchanged, and the boot screen stays.
func TestRebootedKept(t *testing.T) {
	l, d, _ := linkNew(t)
	for i := range 3 {
		hangUp(t, l)
		d.found.MSD = linkAdvert(0x01)
		if i == 1 {
			d.found.MSD = linkAdvert(0x03)
			if err := l.Chirp(t.Context()); err != nil {
				t.Fatal(err)
			}
			d.found.MSD = linkAdvert(0x01)
			d.updateErrs = []error{errors.New("panel busy")}
			if _, err := l.Send(t.Context(), linkFrame(), linkPer); err == nil {
				t.Fatal("no error")
			}
		}
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
			t.Fatal(err)
		}
	}
	var got []bool
	for _, o := range d.opts {
		got = append(got, o.Rebooted)
	}
	if want := []bool{false, true, true, false}; !slices.Equal(got, want) {
		t.Fatalf("Rebooted = %v, want %v", got, want)
	}
}

func TestBattery(t *testing.T) {
	l, _, _ := linkNew(t)
	before := time.Now()
	for i, c := range []struct {
		o      SendOptions
		mv, ch int
	}{{linkPer, 3730, 5}, {linkHeld, 3730, 5}, {linkHeld, 0, 0}} {
		sent, err := l.Send(t.Context(), linkFrame(), c.o)
		if err != nil {
			t.Fatal(err)
		}
		if sent.MV != c.mv || sent.Chemistry != c.ch || (c.mv > 0) == sent.Seen.Before(before) {
			t.Errorf("send %d (%s): MV %d, Chemistry %d, Seen %v, want %d, %d", i+1, c.o.Mode, sent.MV, sent.Chemistry, sent.Seen, c.mv, c.ch)
		}
		_ = l.Poll() // closes the per update link, keeps the held one
	}
}

// TestNoStateFile: the partial state holds pane names and the overlay text, so it stays in memory only.
func TestNoStateFile(t *testing.T) {
	l, _, _ := linkNew(t)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(l.dir, "frame.state")); !os.IsNotExist(err) {
		t.Errorf("frame.state is written: %v", err)
	}
}

// TestChemistryNeedsAdvert: no advert gives no chemistry, as the Sent comment says.
func TestChemistryNeedsAdvert(t *testing.T) {
	l, d, _ := linkNew(t)
	d.found.MSD = nil
	sent, err := l.Send(t.Context(), linkFrame(), linkPer)
	if err != nil {
		t.Fatal(err)
	}
	if sent.MV != 0 || sent.Chemistry != 0 {
		t.Errorf("MV %d, Chemistry %d, want 0, 0", sent.MV, sent.Chemistry)
	}
}

func TestScrubName(t *testing.T) {
	l, _, _ := linkNew(t)
	l.addr = "AA:BB:CC:DD:EE:FF"
	for _, c := range []struct{ name, in, want string }{
		{"Board", "write Board failed", "write <display> failed"},
		{"Board", "write board failed", "write <display> failed"},
		{"Board", "the Dashboard is gone", "the Dash<display> is gone"},
		{"Board", "key AABBCCDDEEFF.key missing", "key <display>.key missing"},
		{"Board", "xBoard", "x<display>"},
		{"Board", "Dashboard", "Dash<display>"},
		{"Board", "Board Board", "<display> <display>"},
		{"Disp+", "dev Disp+ gone", "dev <display> gone"},
		{"(Desk)", "dev (Desk) gone", "dev <display> gone"},
		{"\u00c9co1", "\u00c9co1 gone", "<display> gone"},
		{"000\x83", "dev 000\x83 gone", "dev <display> gone"}, // the advert name is raw bytes: invalid UTF-8 must not panic
		{"Tag", "a Tag here", "a <display> here"},
	} {
		l.name = c.name
		if got := l.scrub(errors.New(c.in)).Error(); got != c.want {
			t.Errorf("name %q: scrub(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

// TestKeyFileAddress: the address with no colons is scrubbed after a connect.
func TestKeyFileAddress(t *testing.T) {
	l, d, _ := linkNew(t)
	d.found.Address = "AA:BB:CC:DD:EE:FF"
	d.updateErrs = []error{errors.New("read key aabbccddeeff.key: bad")}
	_, err := l.Send(t.Context(), linkFrame(), linkPer)
	if err == nil || strings.Contains(strings.ToLower(err.Error()), "aabbcc") || !strings.Contains(err.Error(), "<display>") {
		t.Errorf("error = %v, want the key-file address as <display>", err)
	}
}

// A config that does not parse, or that has no display, gives an error (not a panic) and frees the lock.
func TestConfigErrorFreesLock(t *testing.T) {
	noDisplay, err := config.Serialize(&config.Config{System: &config.SystemConfig{}, Manufacturer: &config.ManufacturerData{},
		Power: &config.PowerOption{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, cfg := range [][]byte{{1}, noDisplay} {
		l, d, lockPath := linkNew(t)
		d.cfg = cfg
		if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err == nil || err == ErrSize {
			t.Fatalf("config %x: Send = %v, want a config error", cfg, err)
		}
		linkLockFree(t, lockPath)
	}
}

func TestSizeChangedHeld(t *testing.T) {
	l, d, lockPath := linkNew(t)
	d.cfg = linkConfig(t, 400, 300)
	if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err != ErrSize {
		t.Fatalf("Send = %v, want ErrSize", err)
	}
	if d.count("close") != 1 {
		t.Errorf("%d closes, want 1", d.count("close"))
	}
	linkLockFree(t, lockPath)
}

// TestBusyKeepsState: a busy lock must not clear the partial state in memory.
func TestBusyKeepsState(t *testing.T) {
	l, d, lockPath := linkNew(t)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	hangUp(t, l)
	release, err := devicelock.Try(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err == nil {
		t.Fatal("Send = nil, want busy")
	}
	release()
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if want := []bool{false, true}; !slices.Equal(d.sawLast, want) {
		t.Errorf("Update saw a last frame: %v, want %v", d.sawLast, want)
	}
}

// TestNameAddress: the name and the address of the last connect stay in memory for the app window.
func TestNameAddress(t *testing.T) {
	l, d, _ := linkNew(t)
	if l.Name() != "" || l.Address() != "" {
		t.Fatalf("before a connect: %q, %q", l.Name(), l.Address())
	}
	d.found.Name, d.found.Address = "Board1A2B", "AA:BB:CC:DD:EE:FF"
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if l.Name() != "Board1A2B" || l.Address() != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("Name, Address = %q, %q", l.Name(), l.Address())
	}
}

// TestNotFoundKept: an error with nothing to scrub keeps its chain, so the app can tell "not found".
func TestNotFoundKept(t *testing.T) {
	l, d, _ := linkNew(t)
	d.openErr = ble.ErrNotFound
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); !errors.Is(err, ble.ErrNotFound) {
		t.Fatalf("Send = %v, want ble.ErrNotFound", err)
	}
	if l.scanDone != nil {
		t.Fatal("a scan runs with no display to listen to")
	}
}

func TestChirpNoFrame(t *testing.T) {
	l, d, lockPath := linkNew(t)
	if err := l.Chirp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"buzzer", "close"}; !slices.Equal(d.calls, want) || !slices.Equal(d.buzz, []byte{0}) {
		t.Errorf("calls %v, buzzer instances %v, want %v, [0]", d.calls, d.buzz, want)
	}
	linkLockFree(t, lockPath)

	d.buzzErr = errors.New("buzzer on AA:BB:CC:DD:EE:FF failed")
	if err := l.Chirp(t.Context()); err == nil || strings.Contains(err.Error(), "AA:BB") {
		t.Errorf("Chirp = %v, want a scrubbed error", err)
	}
	linkLockFree(t, lockPath)
}

func TestSetVolume(t *testing.T) {
	l, d, lockPath := linkNew(t)
	b, err := config.Serialize(&config.Config{
		System: &config.SystemConfig{}, Manufacturer: &config.ManufacturerData{}, Power: &config.PowerOption{},
		Displays: []config.DisplayConfig{{PixelWidth: 800, PixelHeight: 480, TransmissionModes: 0x11, PartialUpdateSupport: 1}},
		Buzzers:  []config.PassiveBuzzer{{DutyPercent: 50}, {InstanceNumber: 1, DutyPercent: 30}},
	})
	if err != nil {
		t.Fatal(err)
	}
	d.cfg = b
	if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err != nil {
		t.Fatal(err)
	}
	if err := l.SetVolume(t.Context(), 10); err != nil {
		t.Fatal(err)
	}
	if want := []string{"update", "close", "write", "reboot", "close"}; !slices.Equal(d.calls, want) {
		t.Errorf("calls %v, want %v", d.calls, want)
	}
	c, err := config.Parse(d.written, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Buzzers) != 2 || c.Buzzers[0].DutyPercent != 10 || c.Buzzers[1].DutyPercent != 10 || len(c.Displays) != 1 {
		t.Errorf("written config %+v", c)
	}
	linkLockFree(t, lockPath)
	// the restart clears the panel memory: the next frame is full
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if want := []bool{false, false}; !slices.Equal(d.sawLast, want) {
		t.Errorf("Update saw a last frame: %v, want %v", d.sawLast, want)
	}
}

// The display can restart although the answer is lost: the panel memory is then empty, so the next frame is full.
func TestSetVolumeLostAnswer(t *testing.T) {
	l, d, lockPath := linkNew(t)
	b, err := config.Serialize(&config.Config{
		System: &config.SystemConfig{}, Manufacturer: &config.ManufacturerData{}, Power: &config.PowerOption{},
		Displays: []config.DisplayConfig{{PixelWidth: 800, PixelHeight: 480, TransmissionModes: 0x11, PartialUpdateSupport: 1}},
		Buzzers:  []config.PassiveBuzzer{{DutyPercent: 50}},
	})
	if err != nil {
		t.Fatal(err)
	}
	d.cfg, d.volErr = b, errors.New("no answer")
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if err := l.SetVolume(t.Context(), 10); err == nil {
		t.Error("a lost answer gives no error")
	}
	linkLockFree(t, lockPath)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if want := []bool{false, false}; !slices.Equal(d.sawLast, want) {
		t.Errorf("Update saw a last frame: %v, want %v", d.sawLast, want)
	}
}

func TestSetVolumeNoBuzzer(t *testing.T) {
	l, d, lockPath := linkNew(t)
	if err := l.SetVolume(t.Context(), 10); err == nil || !strings.Contains(err.Error(), "no buzzer") {
		t.Fatalf("SetVolume = %v, want \"no buzzer\"", err)
	} else if !errors.Is(err, ErrRefused) {
		t.Errorf("SetVolume = %v, want ErrRefused", err)
	}
	if d.count("write") != 0 || d.count("reboot") != 0 {
		t.Errorf("calls %v, want no write and no reboot", d.calls)
	}
	linkLockFree(t, lockPath)
}

// A display with a key file that answers as unclaimed gets the steps to fix it; other errors pass through.
func TestRefused(t *testing.T) {
	if err := refused(fmt.Errorf("open: %w", opendisplay.ErrUnclaimed)); err != errUnclaimed {
		t.Errorf("unclaimed: %v", err)
	}
	other := errors.New("no reply")
	if err := refused(other); err != other {
		t.Errorf("other: %v", err)
	}
}

// A link that is lost twice gets one retry only: Send gives the error after two updates.
func TestLostLinkTwice(t *testing.T) {
	l, d, lockPath := linkNew(t)
	d.updateErrs = []error{opendisplay.ErrDisconnected, opendisplay.ErrSessionLost}
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err == nil {
		t.Fatal("Send = nil, want the error of the retry")
	}
	if n := d.count("update"); n != 2 || d.opens != 2 {
		t.Fatalf("%d updates, %d opens, want 2 and 2; calls %v", n, d.opens, d.calls)
	}
	linkLockFree(t, lockPath)
}

// A chirp with no display gives the connect error and plays nothing.
func TestChirpNoDisplay(t *testing.T) {
	l, d, _ := linkNew(t)
	d.openErr = errors.New("no display")
	if err := l.Chirp(t.Context()); err == nil || d.count("buzzer") != 0 {
		t.Fatalf("Chirp = %v, calls %v; want the error and no buzzer", err, d.calls)
	}
}

// A chirp that the display refuses is ErrRefused; a chirp that fails on the link is not.
func TestChirpRefused(t *testing.T) {
	for text, refused := range map[string]bool{
		"buzzer command refused: this display has no buzzer": true,
		"command 0x0077 refused (0xff)":                      true,
		"no response in time":                                false,
	} {
		l, d, _ := linkNew(t)
		d.buzzErr = errors.New(text)
		if err := l.Chirp(t.Context()); err == nil || errors.Is(err, ErrRefused) != refused {
			t.Errorf("%q: Chirp = %v, want ErrRefused %v", text, err, refused)
		}
	}
}

// One rule for the device lock, also for cmd/buttontest: a held lock is ErrInUse, and no path is no lock (Windows).
func TestTryLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device.lock")
	unlock, err := TryLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := TryLock(path); !errors.Is(err, ErrInUse) {
		t.Fatalf("held lock: %v, want ErrInUse", err)
	}
	none, err := TryLock("")
	if err != nil {
		t.Fatal(err)
	}
	none()
}

// ble.Open applies the key rule itself for an empty target: the person still gets the text with no address.
func TestFirstConnectOpenRefuses(t *testing.T) {
	const stranger = "11:22:33:44:55:66"
	l, d, lockPath := linkNew(t)
	if err := opendisplay.SaveKey(opendisplay.KeyPath(linkAddr), make([]byte, 16)); err != nil { // a dummy key
		t.Fatal(err)
	}
	d.found.Address = stranger
	d.openErr = opendisplay.CheckNamed("", stranger)
	_, err := l.Send(t.Context(), linkFrame(), linkPer)
	if err != errNoKey || d.count("close") != 0 || l.Address() != "" {
		t.Fatalf("Send = %v, calls %v, want errNoKey and no pin", err, d.calls)
	}
	linkLockFree(t, lockPath)
}
