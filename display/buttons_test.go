package display

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/buttons"
)

const linkAddr = "AA:BB:CC:DD:EE:FF"

// pressAdvert is a v1 advert with byte b at dynamic byte 0.
func pressAdvert(b byte) []byte {
	p := linkAdvert(0x01)
	p[0] = b
	return p
}

// next gives the next report of l, or fails the test after 2 s.
func next(t *testing.T, l *Link) buttons.Report {
	t.Helper()
	select {
	case r := <-l.Buttons():
		return r
	case <-time.After(2 * time.Second):
		t.Fatal("no report")
	}
	return buttons.Report{}
}

// none fails the test when l has a report.
func none(t *testing.T, l *Link) {
	t.Helper()
	select {
	case r := <-l.Buttons():
		t.Fatalf("report %+v, want none", r)
	default:
	}
}

// linkKnown gives a Link that sent one frame per update and closed its link, so it knows the display and scans.
func linkKnown(t *testing.T) (*Link, *linkFake, string) {
	t.Helper()
	l, d, lockPath := linkNew(t)
	d.found.Address = linkAddr
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	hangUp(t, l)
	none(t, l) // the read before the close failed: the fake has no data
	return l, d, lockPath
}

// scans waits up to 2 s until d started n scans, and fails the test when it started another count.
func scans(t *testing.T, d *linkFake, n int32) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); d.scans.Load() < n && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if got := d.scans.Load(); got != n {
		t.Fatalf("%d scans, want %d", got, n)
	}
}

// No scan runs before the first connect: the display is not known yet.
func TestNoScanBeforeConnect(t *testing.T) {
	l, d, _ := linkNew(t)
	if err := l.Poll(); err != nil || d.scans.Load() != 0 {
		t.Fatalf("Poll = %v with %d scans, want nil and 0", err, d.scans.Load())
	}
}

// The scan gives each new advert data of the display twice. Other displays and more RSSI changes give nothing.
func TestScanReports(t *testing.T) {
	l, d, _ := linkKnown(t)
	d.adverts <- ble.Found{Address: linkAddr, MSD: pressAdvert(0x09), RSSI: -60}
	if r := next(t, l); r.Source != buttons.Advert || r.Advert.DynamicData[0] != 0x09 || r.At.IsZero() {
		t.Fatalf("report %+v", r)
	}
	d.adverts <- ble.Found{Address: linkAddr, MSD: pressAdvert(0x09), RSSI: -70} // the same data: once again
	if r := next(t, l); r.Advert.DynamicData[0] != 0x09 {
		t.Fatalf("report %+v, want byte 0x09 again", r)
	}
	d.adverts <- ble.Found{Address: linkAddr, MSD: pressAdvert(0x09), RSSI: -80} // the same data: no more
	d.adverts <- ble.Found{Address: "11:22:33:44:55:66", MSD: pressAdvert(0x0a)} // another display
	d.adverts <- ble.Found{Address: linkAddr, MSD: []byte{1, 2}}                 // not readable
	d.adverts <- ble.Found{Address: linkAddr, MSD: pressAdvert(0x89)}
	if r := next(t, l); r.Advert.DynamicData[0] != 0x89 {
		t.Fatalf("report %+v, want byte 0x89", r)
	}
	if err := l.Poll(); err != nil {
		t.Fatal(err)
	}
	scans(t, d, 1) // the scan runs: Poll starts no other
}

// A send stops the scan and connects from its last report, with no second scan. After the close the scan runs again.
func TestConnectFromScan(t *testing.T) {
	l, d, lockPath := linkKnown(t)
	d.adverts <- ble.Found{Address: linkAddr, MSD: pressAdvert(0x09)}
	next(t, l)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if d.opens != 1 || d.dials != 1 {
		t.Fatalf("%d opens, %d dials, want 1, 1", d.opens, d.dials)
	}
	hangUp(t, l)
	scans(t, d, 2)
	linkLockFree(t, lockPath)
	// a report 60 s old or older: ble.Open scans again
	l.stopScan()
	// the age is wall time: the monotonic clock stops in a suspend, so an old report looked fresh after a wake
	if strings.Contains(l.foundAt.String(), "m=") {
		t.Fatalf("foundAt %v has a monotonic reading", l.foundAt)
	}
	l.foundAt = l.foundAt.Add(-time.Minute)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if d.opens != 2 || d.dials != 1 {
		t.Fatalf("%d opens, %d dials, want 2, 1", d.opens, d.dials)
	}
}

// After the first connect, a connect with a stale report asks ble.Open for the saved display only, and refuses another
// display that answers: it gets no frame, is closed and does not replace the saved address.
func TestReconnectKeepsTheDisplay(t *testing.T) {
	l, d, _ := linkKnown(t)
	l.stopScan()
	l.foundAt = time.Time{} // no fresh report: ble.Open scans
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if got := d.targets; len(got) != 2 || got[0] != "" || got[1] != linkAddr {
		t.Fatalf("open targets %q, want first \"\" then the saved address", got)
	}
	hangUp(t, l)
	l.stopScan()
	l.foundAt = time.Time{}
	d.found.Address = "11:22:33:44:55:66"
	before := len(d.calls)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err == nil || !strings.Contains(err.Error(), "another display") {
		t.Fatalf("send to another display: %v", err)
	}
	if slices.Contains(d.calls[before:], "update") {
		t.Fatalf("the other display got a frame: %v", d.calls[before:])
	}
	if !slices.Contains(d.calls[before:], "close") {
		t.Fatalf("calls %v, want a close of the other display", d.calls[before:])
	}
	if l.Address() != linkAddr {
		t.Fatalf("address %q, want the saved one", l.Address())
	}
}

// Per update: one read over the link before each close catches the presses during and after the send.
func TestPerUpdateReadsBeforeClose(t *testing.T) {
	l, d, _ := linkKnown(t)
	d.calls, d.msd = nil, pressAdvert(0x11)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	hangUp(t, l)
	if want := []string{"update", "msd", "close"}; !slices.Equal(d.calls, want) {
		t.Fatalf("calls %v, want %v", d.calls, want)
	}
	if r := next(t, l); r.Source != buttons.Link || r.Advert.DynamicData[0] != 0x11 {
		t.Fatalf("report %+v", r)
	}
	// a failed send reads nothing
	d.calls, d.updateErrs = nil, []error{errors.New("busy")}
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err == nil || slices.Contains(d.calls, "msd") {
		t.Fatalf("Send = %v, calls %v: want an error and no read", err, d.calls)
	}
}

// The read over the link of the first send fails: the buttons have no baseline and do nothing. Poll connects and reads
// again at once, then each minute, 3 times for a send.
func TestPollReadsAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, lockPath := linkNew(t)
		defer l.Close()
		b, err := config.Serialize(&config.Config{
			System: &config.SystemConfig{}, Manufacturer: &config.ManufacturerData{}, Power: &config.PowerOption{},
			Displays:     []config.DisplayConfig{{PixelWidth: 800, PixelHeight: 480}},
			BinaryInputs: []config.BinaryInputs{{}},
		})
		if err != nil {
			t.Fatal(err)
		}
		d.cfg, d.found.Address, d.msdErr = b, linkAddr, errors.New("no answer")
		send := func() {
			t.Helper()
			if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil && err != ErrSize {
				t.Fatal(err)
			}
		}
		polls := func(want int) { // 150 s of polls
			t.Helper()
			d.calls = nil
			for range 150 {
				_ = l.Poll()
				time.Sleep(time.Second)
			}
			if n := d.count("msd"); n != want {
				t.Fatalf("%d reads, want %d", n, want)
			}
			linkLockFree(t, lockPath)
		}
		send() // ErrSize
		send()
		polls(1 + 3) // one over the link of the send, then the new connects
		polls(0)
		send() // it gives 3 new tries
		polls(1 + 3)
		send()
		d.msdErr, d.msd = nil, pressAdvert(0x11)
		polls(1)
		if r := next(t, l); r.Source != buttons.Link || r.Advert.DynamicData[0] != 0x11 {
			t.Fatalf("report %+v", r)
		}
	})
}

// Held: Poll reads over the link and runs no scan. A failed read closes the link and starts the scan.
func TestHeldPoll(t *testing.T) {
	l, d, lockPath := linkNew(t)
	d.found.Address, d.msd = linkAddr, pressAdvert(0x0a)
	if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err != nil {
		t.Fatal(err)
	}
	if err := l.Poll(); err != nil {
		t.Fatal(err)
	}
	if r := next(t, l); r.Source != buttons.Link || r.Advert.DynamicData[0] != 0x0a || d.scans.Load() != 0 {
		t.Fatalf("report %+v with %d scans", r, d.scans.Load())
	}
	d.msdErr = errors.New("no answer from " + linkAddr)
	err := l.Poll()
	if err == nil || strings.Contains(err.Error(), "AA:BB") {
		t.Fatalf("Poll = %v, want a scrubbed error", err)
	}
	if d.count("close") != 1 {
		t.Fatalf("%d closes, want 1", d.count("close"))
	}
	scans(t, d, 1)
	linkLockFree(t, lockPath)
}

// Each read over a held link is a sign of the display: after a dropped link it is not "not found" at once.
func TestHeldReadIsHeard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := linkNew(t)
		defer l.Close()
		d.found.Address, d.msd = linkAddr, pressAdvert(0x0a)
		if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err != nil {
			t.Fatal(err)
		}
		time.Sleep(silentFor + time.Second)
		if err := l.Poll(); err != nil {
			t.Fatal(err)
		}
		d.msdErr = errors.New("no answer")
		if err := l.Poll(); err == nil {
			t.Fatal("Poll = nil, want the read error")
		}
		if err := l.Poll(); err != nil {
			t.Fatalf("Poll just after the drop = %v", err)
		}
	})
}

// A scan that ends by itself gives its error to the next Poll, which starts it again.
func TestScanEnds(t *testing.T) {
	l, d, _ := linkNew(t)
	d.found.Address, d.scanErr = linkAddr, errors.New("bluetooth is off")
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	hangUp(t, l)
	<-l.scanDone
	if err := l.Poll(); err == nil || !strings.Contains(err.Error(), "bluetooth is off") {
		t.Fatalf("Poll = %v, want the scan error", err)
	}
	scans(t, d, 2)
}

// A display that sends no advert for 3 min is not in reach, with the cause when the scan ends by itself. Its next advert
// ends that. An advert from the BlueZ cache is no sign of it.
func TestPollSilentDisplay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := linkKnown(t)
		defer l.Close()
		poll := func(after time.Duration, want string) {
			t.Helper()
			time.Sleep(after)
			synctest.Wait()
			err := l.Poll()
			if errors.Is(err, ble.ErrNotFound) != (want != "") || err != nil && !strings.Contains(err.Error(), want) {
				t.Fatalf("Poll = %v, want %q", err, want)
			}
		}
		poll(silentFor, "")
		d.adverts <- ble.Found{Address: linkAddr, MSD: pressAdvert(0x09), Cached: true}
		poll(time.Second, "no advert for 3 min")
		d.adverts <- ble.Found{Address: linkAddr, MSD: pressAdvert(0x09)}
		poll(0, "")
		if err := l.stopScan(); err != nil {
			t.Fatal(err)
		}
		d.scanErr = errors.New("bluetooth is off")
		_ = l.Poll()
		poll(silentFor+time.Second, "bluetooth is off")
	})
}

// Close stops the scan.
func TestCloseStopsScan(t *testing.T) {
	l, _, _ := linkKnown(t)
	done := l.scanDone
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	default:
		t.Fatal("the scan runs after Close")
	}
}

// The button bytes come from the device config: its binary inputs, nil when none.
func TestButtonInputs(t *testing.T) {
	l, d, _ := linkNew(t)
	b, err := config.Serialize(&config.Config{
		System: &config.SystemConfig{}, Manufacturer: &config.ManufacturerData{}, Power: &config.PowerOption{},
		Displays:     []config.DisplayConfig{{PixelWidth: 800, PixelHeight: 480}},
		BinaryInputs: []config.BinaryInputs{{ButtonDataByteIndex: 3}},
	})
	if err != nil {
		t.Fatal(err)
	}
	d.cfg = b
	// The buttons are part of the panel description: a change gives ErrSize, so the caller paints again.
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != ErrSize || !l.Size().Buttons {
		t.Fatalf("Send = %v, Buttons %v; want ErrSize and true", err, l.Size().Buttons)
	}
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	if in := l.ButtonInputs(); len(in) != 1 || in[0].ButtonDataByteIndex != 3 {
		t.Fatalf("ButtonInputs() = %+v, want one input on byte 3", in)
	}
	hangUp(t, l)
	d.cfg = linkConfig(t, 800, 480)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != ErrSize || l.Size().Buttons || l.ButtonInputs() != nil {
		t.Fatalf("Send = %v, Buttons %v, ButtonInputs() = %+v; want ErrSize, false and nil with no binary inputs", err,
			l.Size().Buttons, l.ButtonInputs())
	}
}

// A report that BlueZ held from before the scan (Found.Cached) is a connect target, but it gives no button report:
// its press count can be of any age.
func TestScanSkipsCached(t *testing.T) {
	l, d, _ := linkKnown(t)
	d.adverts <- ble.Found{Address: linkAddr, MSD: pressAdvert(0x91), Cached: true}
	d.adverts <- ble.Found{Address: linkAddr, MSD: pressAdvert(0x89)}
	if r := next(t, l); r.Advert.DynamicData[0] != 0x89 {
		t.Fatalf("report %+v, want byte 0x89: the cached report must not come", r)
	}
	if l.found.Address != linkAddr {
		t.Fatalf("found %q, want the display as the connect target", l.found.Address)
	}
}

// A scan that never ends makes stopScan, Close and a connect give an error, and the scan stays known.
func TestStopScanHung(t *testing.T) {
	old := scanStopLimit
	scanStopLimit = 20 * time.Millisecond
	t.Cleanup(func() { scanStopLimit = old })
	l, _, _ := linkKnown(t)
	_ = l.stopScan() // end the real scan
	hung := make(chan struct{})
	l.scanStop, l.scanDone = func() {}, hung
	if err := l.stopScan(); err == nil || l.scanDone != hung {
		t.Fatalf("stopScan = %v, want an error and the scan kept", err)
	}
	if err := l.connect(context.Background(), &Sent{}); err == nil {
		t.Fatal("connect with a hung scan gave no error")
	}
	if err := l.Close(); err == nil {
		t.Fatal("Close with a hung scan gave no error")
	}
	close(hung)
	if err := l.stopScan(); err != nil || l.scanDone != nil {
		t.Fatalf("stopScan after the end = %v", err)
	}
}
