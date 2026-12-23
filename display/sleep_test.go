package display

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/transport/ble"
)

// sleepConfig is linkConfig with the power mode and deep sleep time of a panel.
func sleepConfig(t *testing.T, mode uint8, secs uint16) []byte {
	t.Helper()
	b, err := config.Serialize(&config.Config{
		System:       &config.SystemConfig{},
		Manufacturer: &config.ManufacturerData{},
		Power:        &config.PowerOption{PowerMode: mode, DeepSleepTimeSeconds: secs, CapacityEstimator: 5},
		Displays:     []config.DisplayConfig{{PixelWidth: 800, PixelHeight: 480, TransmissionModes: 0x11, PartialUpdateSupport: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// sleeper gives a Link that has sent one frame to a panel that sleeps 120 s, then saw nothing for 10 s.
func sleeper(t *testing.T) (*Link, *linkFake, string) {
	t.Helper()
	l, d, lockPath := linkNew(t)
	d.cfg, d.found.Address = sleepConfig(t, 1, 120), linkAddr
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Second)
	synctest.Wait()
	d.calls, d.opens, d.dials = nil, 0, 0
	return l, d, lockPath
}

// advertise gives the scan one report of the panel.
func advertise(d *linkFake, cached bool) {
	d.adverts <- ble.Found{Address: linkAddr, MSD: linkAdvert(0x01), Cached: cached}
	synctest.Wait()
}

// slowDial makes each connect from a report take 8 s: longer than a fresh advert stays good.
func slowDial(l *Link, d *linkFake) {
	l.dial = func(ble.Found) (device, error) { d.dials++; time.Sleep(8 * time.Second); return d, nil }
}

// No dial and no scan stop while the panel is asleep; only a fresh advert under 5 s old lets a send through.
func TestSleepGate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, lockPath := sleeper(t)
		refused := func(when string) {
			t.Helper()
			scans := d.scans.Load()
			if _, err := l.Send(t.Context(), linkFrame(), linkPer); !errors.Is(err, ErrAsleep) || l.Awake() {
				t.Fatalf("%s: Send = %v, Awake %v, want ErrAsleep and false", when, err, l.Awake())
			}
			if err := l.Chirp(t.Context()); !errors.Is(err, ErrAsleep) {
				t.Fatalf("%s: Chirp = %v", when, err)
			}
			synctest.Wait()
			if d.opens+d.dials != 0 || len(d.calls) != 0 || d.scans.Load() != scans {
				t.Fatalf("%s: %d opens, %d dials, calls %v, %d new scans", when, d.opens, d.dials, d.calls, d.scans.Load()-scans)
			}
			linkLockFree(t, lockPath)
		}
		refused("asleep")
		advertise(d, true)
		refused("cached advert")
		advertise(d, false)
		if !l.Awake() {
			t.Fatal("a fresh advert does not wake")
		}
		time.Sleep(5*time.Second - time.Nanosecond)
		if !l.Awake() {
			t.Fatal("asleep before 5 s")
		}
		time.Sleep(time.Nanosecond)
		refused("advert 5 s old")
		advertise(d, false)
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil || d.dials != 1 || d.opens != 0 {
			t.Fatalf("Send = %v, %d dials, %d opens, want a dial from the advert", err, d.dials, d.opens)
		}
	})
}

// Only a battery panel with a deep sleep time sleeps.
func TestSleepTime(t *testing.T) {
	for _, c := range []struct {
		mode uint8
		secs uint16
		want time.Duration
	}{{1, 120, 2 * time.Minute}, {1, 0, 0}, {2, 120, 0}, {3, 120, 0}} {
		l, d, _ := linkNew(t)
		d.cfg = sleepConfig(t, c.mode, c.secs)
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
			t.Fatal(err)
		}
		if got := l.SleepTime(); got != c.want || c.want == 0 && !l.Awake() {
			t.Errorf("mode %d, %d s: SleepTime %v, Awake %v, want %v", c.mode, c.secs, got, l.Awake(), c.want)
		}
	}
}

// Poll counts no baseline read while the panel is asleep. After one at a wake, the panel still counts as awake, so a
// frame can follow.
func TestSleepPollReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := linkNew(t)
		d.cfg, d.found.Address = sleepConfig(t, 1, 120), linkAddr
		l.size.Buttons, l.addr, l.sleep = true, linkAddr, 2*time.Minute
		for range 5 {
			if err := l.Poll(); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
		}
		if l.reads != 0 || d.opens+d.dials != 0 {
			t.Fatalf("asleep: %d reads, %d connects", l.reads, d.opens+d.dials)
		}
		synctest.Wait()
		advertise(d, false)
		slowDial(l, d)
		if err := l.Poll(); err != nil && !errors.Is(err, ErrSize) {
			t.Fatal(err)
		}
		if l.reads != 1 || d.dials != 1 || !l.Awake() {
			t.Fatalf("awake: %d reads, %d dials, Awake %v", l.reads, d.dials, l.Awake())
		}
	})
}

// A held link is open, so the panel is awake: a chirp closes it and connects again. A link lost in an upload also
// connects again at once, and so does the resend after ErrSize.
func TestSleepReconnects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := sleeper(t)
		advertise(d, false)
		if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Hour)
		if !l.Awake() {
			t.Fatal("an open link is awake")
		}
		if err := l.Chirp(t.Context()); err != nil || d.count("buzzer") != 1 {
			t.Fatalf("Chirp on a held panel = %v", err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := sleeper(t)
		advertise(d, false)
		slowDial(l, d)
		d.updateErrs = []error{opendisplay.ErrDisconnected}
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil || d.count("update") != 2 {
			t.Fatalf("lost link: %v, calls %v", err, d.calls)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := sleeper(t)
		advertise(d, false)
		slowDial(l, d)
		l.size = Size{Width: 400, Height: 300}
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != ErrSize {
			t.Fatal(err)
		}
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
			t.Fatalf("the resend after ErrSize: %v", err)
		}
	})
}
