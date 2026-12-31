package display

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"pgregory.net/rapid"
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
	l.dial = func(context.Context, ble.Found) (device, error) {
		d.dials++
		time.Sleep(8 * time.Second)
		return d, nil
	}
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

// The age of a fresh advert counts a suspend: the monotonic clock stops in one, so the stored time must carry no
// monotonic reading. No synctest: its clock cannot show the difference.
func TestSleepAwakeCountsSuspend(t *testing.T) {
	l := &Link{sleep: time.Minute}
	l.sawAwake()
	if at := *l.seen.Load(); at != at.Round(0) {
		t.Fatalf("seen %v has a monotonic reading: an advert stays fresh after a suspend", at)
	}
}

// Only a battery panel with a deep sleep time sleeps.
func TestSleepTime(t *testing.T) {
	for _, c := range []struct {
		mode uint8
		secs uint16
		want time.Duration
	}{{1, 120, 2 * time.Minute}, {0, 120, 0}, {1, 0, 0}, {2, 120, 0}, {3, 120, 0}} {
		l, d, _ := linkNew(t)
		d.cfg = sleepConfig(t, c.mode, c.secs)
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
			t.Fatal(err)
		}
		hangUp(t, l) // an open link is awake
		if got := l.SleepTime(); got != c.want || c.want == 0 && !l.Awake() {
			t.Errorf("mode %d, %d s: SleepTime %v, Awake %v, want %v", c.mode, c.secs, got, l.Awake(), c.want)
		}
	}
}

// display.json keeps the sleep time with the size; a config that stops the sleep clears it.
func TestSleepCache(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := linkNew(t)
		path := filepath.Join(l.dir, "display.json")
		d.cfg = sleepConfig(t, 1, 120)
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil { // the size is the default: only the sleep is new
			t.Fatal(err)
		}
		if got := NewLink(l.dir, "").SleepTime(); got != 2*time.Minute || LoadSize(path) != DefaultSize {
			t.Fatalf("after a restart: SleepTime %v, size %+v", got, LoadSize(path))
		}
		d.cfg = sleepConfig(t, 1, 0)
		l.sawAwake()
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
			t.Fatal(err)
		}
		if got, _ := LoadSleep(path); got != 0 || l.SleepTime() != 0 {
			t.Fatalf("LoadSleep = %v after the sleep is off", got)
		}
	})
}

func TestLoadSleep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "display.json")
	if got, _ := LoadSleep(path); got != 0 {
		t.Errorf("missing file: %v", got)
	}
	for _, c := range []struct {
		file string
		want time.Duration
	}{
		{`{"sleep_s":1}`, time.Second}, {`{"sleep_s":65535}`, 65535 * time.Second}, {`{"sleep_s":65536}`, 0},
		{`{"sleep_s":-1}`, 0}, {`{"sleep_s":"120"}`, 0}, {`{"sleep_s":120`, 0}, {`{}`, 0}, {`{"sleep_s":1,"hold_ms":65536}`, 0},
	} {
		if err := os.WriteFile(path, []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, _ := LoadSleep(path); got != c.want {
			t.Errorf("LoadSleep(%s) = %v, want %v", c.file, got, c.want)
		}
	}
}

// display.json keeps the awake hold (sleep_timeout_ms) too, and a new one is saved.
func TestSleepHoldCache(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := linkNew(t)
		for _, ms := range []uint16{15000, 40000} {
			c, err := config.Parse(sleepConfig(t, 1, 120), false)
			if err != nil {
				t.Fatal(err)
			}
			c.Power.SleepTimeoutMs = ms
			if d.cfg, err = config.Serialize(c); err != nil {
				t.Fatal(err)
			}
			l.sawAwake()
			if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
				t.Fatal(err)
			}
			want := 2*(120*time.Second+time.Duration(ms)*time.Millisecond) + time.Minute
			if got := NewLink(l.dir, "").silentAfter(); got != want || l.silentAfter() != want {
				t.Fatalf("hold %d ms: silentAfter %v and %v, want %v", ms, got, l.silentAfter(), want)
			}
		}
	})
}

// The first connect of a run with a cached sleeping panel waits for a fresh advert, then keeps the key rule and pins
// only after the config read.
func TestSleepFirstConnect(t *testing.T) {
	const stranger = "11:22:33:44:55:66"
	synctest.Test(t, func(t *testing.T) {
		linkHome(t)
		if err := opendisplay.SaveKey(opendisplay.KeyPath(linkAddr), make([]byte, 16)); err != nil { // a dummy key
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := SaveSize(filepath.Join(dir, "display.json"), DefaultSize, 2*time.Minute, 0); err != nil {
			t.Fatal(err)
		}
		d := &linkFake{cfg: sleepConfig(t, 1, 120), adverts: make(chan ble.Found)}
		l := NewLink(dir, "")
		defer l.Close()
		var target string
		l.scan = d.scan
		l.open = func(context.Context, string) (device, ble.Found, error) { d.opens++; return d, ble.Found{}, nil }
		l.dial = func(_ context.Context, f ble.Found) (device, error) { d.dials++; target = f.Address; return d, nil }
		send := func() error {
			_, err := l.Send(t.Context(), linkFrame(), linkPer)
			synctest.Wait()
			return err
		}
		report := func(addr string, cached bool) {
			d.adverts <- ble.Found{Address: addr, MSD: linkAdvert(0x01), Cached: cached}
			synctest.Wait()
		}
		if err := send(); !errors.Is(err, ErrAsleep) || d.scans.Load() != 1 {
			t.Fatalf("Send = %v with %d scans, want ErrAsleep and a scan for any display", err, d.scans.Load())
		}
		report(linkAddr, true)
		if err := send(); !errors.Is(err, ErrAsleep) {
			t.Fatalf("after a cached report: %v", err)
		}
		report(stranger, false)
		if err := send(); !errors.Is(err, errNoKey) || l.Address() != "" || d.count("update") != 0 {
			t.Fatalf("a display with no key: %v, address %q", err, l.Address())
		}
		report(linkAddr, false)
		report(stranger, true) // a cached report of another display does not replace the fresh one
		d.cfgErr = opendisplay.ErrAuthRequired
		if err := send(); !errors.Is(err, opendisplay.ErrAuthRequired) || l.Address() != "" || target != linkAddr {
			t.Fatalf("a failed config read: %v, address %q, dialed %q", err, l.Address(), target)
		}
		d.cfgErr = nil
		report(linkAddr, false)
		if err := send(); err != nil || l.Address() != linkAddr || d.opens != 0 {
			t.Fatalf("Send = %v, address %q, %d opens", err, l.Address(), d.opens)
		}
	})
}

// The silent limit of a sleeping panel is max(3 min, 2 x (sleep + awake hold) + 1 min); it also runs from the start
// of a run.
func TestSleepSilentLimit(t *testing.T) {
	for _, c := range []struct {
		sleep, hold, limit time.Duration
		text               string
	}{
		{30 * time.Second, 0, 3 * time.Minute, "no advert for 3 min"},
		{2 * time.Minute, 15 * time.Second, 330 * time.Second, "no advert for 5 min"},
		{2 * time.Minute, 65535 * time.Millisecond, 431070 * time.Millisecond, "no advert for 7 min"},
	} {
		synctest.Test(t, func(t *testing.T) {
			linkHome(t)
			dir := t.TempDir()
			if err := SaveSize(filepath.Join(dir, "display.json"), DefaultSize, c.sleep, c.hold); err != nil {
				t.Fatal(err)
			}
			d := &linkFake{adverts: make(chan ble.Found)}
			l := NewLink(dir, "")
			defer l.Close()
			l.scan = d.scan
			time.Sleep(c.limit)
			if err := l.Poll(); err != nil {
				t.Fatalf("sleep %v: Poll at the limit = %v", c.sleep, err)
			}
			time.Sleep(time.Millisecond)
			if err := l.Poll(); !errors.Is(err, ble.ErrNotFound) || !strings.Contains(err.Error(), c.text) {
				t.Fatalf("sleep %v: Poll after %v = %v, want %q", c.sleep, c.limit, err, c.text)
			}
			synctest.Wait()
		})
	}
}

// One missed wake is no alarm, over the full range of the config: the gap between the adverts of two wakes around a
// missed one is at most 2 x (sleep + hold).
func TestSilentLimitMissedWake(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		l := &Link{sleep: time.Duration(rapid.IntRange(1, 65535).Draw(rt, "sleep")) * time.Second,
			hold: time.Duration(rapid.IntRange(0, 65535).Draw(rt, "hold")) * time.Millisecond}
		if gap := 2 * (l.sleep + l.hold); l.silentAfter() <= gap || l.silentAfter() < silentFor {
			rt.Fatalf("silentAfter %v, gap %v", l.silentAfter(), gap)
		}
	})
}

// Poll counts no baseline read while the panel is asleep. After one at a wake, the panel still counts as awake, so a
// frame can follow.
func TestSleepPollReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := linkNew(t)
		c, err := config.Parse(sleepConfig(t, 1, 120), false)
		if err != nil {
			t.Fatal(err)
		}
		c.BinaryInputs = []config.BinaryInputs{{}} // the panel has buttons, so the read at a wake gives no ErrSize
		if d.cfg, err = config.Serialize(c); err != nil {
			t.Fatal(err)
		}
		d.found.Address = linkAddr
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
		if err := l.Poll(); err != nil {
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

// A panel that does not sleep and was never heard raises no alarm at the start of a run.
func TestNoSilentClockAtStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		linkHome(t)
		l := NewLink(t.TempDir(), "")
		defer l.Close()
		time.Sleep(time.Hour)
		if err := l.Poll(); err != nil || !l.Awake() {
			t.Fatalf("Poll = %v, Awake %v", err, l.Awake())
		}
	})
}

// The kill switch: with the sleep gate off, a send connects to a sleeping panel with no fresh advert.
func TestSleepGateOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := sleeper(t)
		l.SetSleepGate(false)
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil || d.opens+d.dials != 1 {
			t.Fatalf("Send = %v with %d opens, %d dials", err, d.opens, d.dials)
		}
		l.SetSleepGate(true)
		time.Sleep(10 * time.Second)
		if l.Awake() {
			t.Fatal("the gate stays off")
		}
	})
}
