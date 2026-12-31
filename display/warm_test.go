package display

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/devicelock"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"github.com/cr2007/stillboard/buttons"
)

// hangUp runs the Poll that closes the per update link of the last send.
func hangUp(t *testing.T, l *Link) {
	t.Helper()
	_ = l.Poll()
	if l.dev != nil {
		t.Fatal("the link is open after the Poll")
	}
}

// warmable gives a slowLink that sent one frame, closed its link and has a fresh scan report. Its counters are 0.
func warmable(t *testing.T) (*Link, *linkFake, string) {
	t.Helper()
	l, d, lockPath := slowLink(t, 50, 100)
	d.found.Name = "Board1A2B"
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	hangUp(t, l)
	advertise(d, false)
	<-l.Buttons()
	d.calls, d.opens, d.dials = nil, 0, 0
	return l, d, lockPath
}

// linkLocked fails the test when the lock at path is free.
func linkLocked(t *testing.T, path string) {
	t.Helper()
	if _, err := devicelock.Try(path); !errors.Is(err, devicelock.ErrBusy) {
		t.Fatalf("devicelock.Try with an open link = %v, want ErrBusy", err)
	}
}

// Warm connects one time. The next Send uses that link, and gives the battery reading and the stages of its connect.
func TestWarm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, lockPath := warmable(t)
		defer l.Close()
		begin := time.Now()
		for range 2 {
			if err := l.Warm(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		linkLocked(t, lockPath)
		seen := begin.Add(slowConnect + slowLogin)
		time.Sleep(3 * time.Second)
		sent, err := l.Send(t.Context(), linkFrame(), linkPer)
		if err != nil || d.dials != 1 || d.opens != 0 {
			t.Fatalf("Send = %v, %d dials, %d opens, want one dial of Warm", err, d.dials, d.opens)
		}
		if sent.MV != 3730 || sent.Chemistry != 5 || !sent.Seen.Equal(seen) {
			t.Errorf("MV %d, Chemistry %d, Seen %v, want the reading of Warm at %v", sent.MV, sent.Chemistry, sent.Seen, seen)
		}
		want := Stages{slowConnect, slowLogin, slowConfig, 1400 * time.Millisecond, slowPanel, slowClose}
		if sent.Stages != want {
			t.Errorf("stages %+v, want %+v", sent.Stages, want)
		}
		// the reading goes out one time
		if sent, err = l.Send(t.Context(), linkFrame(), linkPer); err != nil || sent.MV != 0 || sent.Stages.Connect != 0 {
			t.Errorf("the next Send over the link: %v, MV %d, stages %+v", err, sent.MV, sent.Stages)
		}
	})
}

// Warm does nothing with no fresh scan report, with a panel that sleeps (also with the gate off) and with an open
// link: no connect, no stop of the scan, no lock.
func TestWarmDoesNothing(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(t *testing.T, l *Link)
	}{
		{"report 1 min old", func(*testing.T, *Link) { time.Sleep(foundFor) }},
		{"sleeping panel", func(_ *testing.T, l *Link) { l.sleep = time.Minute }},
		{"sleeping panel, gate off", func(_ *testing.T, l *Link) { l.sleep = time.Minute; l.SetSleepGate(false) }},
		{"held link", func(t *testing.T, l *Link) {
			if _, err := l.Send(t.Context(), linkFrame(), linkHeld); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l, d, _ := warmable(t)
				defer l.Close()
				c.set(t, l)
				dev, until := l.dev, l.until
				d.calls, d.dials = nil, 0
				scans, scan := d.scans.Load(), l.scanDone
				if err := l.Warm(t.Context()); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if d.opens+d.dials+len(d.calls) != 0 || d.scans.Load() != scans || l.scanDone != scan {
					t.Fatalf("%d opens, %d dials, calls %v, %d new scans", d.opens, d.dials, d.calls, d.scans.Load()-scans)
				}
				if l.dev != dev || l.until != until {
					t.Fatal("Warm changed the open link")
				}
			})
		})
	}
	l, d, _ := linkNew(t) // no display is known
	if err := l.Warm(t.Context()); err != nil || d.opens+d.dials != 0 {
		t.Fatalf("Warm with no display = %v, %d connects", err, d.opens+d.dials)
	}
}

// A failed Warm gives a scrubbed error, frees the lock and starts the scan. The next Send connects again and gives
// only its own stages.
func TestWarmFails(t *testing.T) {
	secret := errors.New("no answer from Board1A2B at " + linkAddr) // the scan report has no name: only l.scrub knows it
	for _, c := range []struct {
		name string
		set  func(l *Link, d *linkFake) (undo func())
	}{
		{"connect", func(l *Link, _ *linkFake) func() {
			dial := l.dial
			l.dial = func(ble.Found) (device, error) { return nil, secret }
			return func() { l.dial = dial }
		}},
		{"config read", func(_ *Link, d *linkFake) func() {
			d.cfgErr = secret
			return func() { d.cfgErr = nil }
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l, d, lockPath := warmable(t)
				defer l.Close()
				undo, scans := c.set(l, d), d.scans.Load()
				err := l.Warm(t.Context())
				synctest.Wait()
				if err == nil || err.Error() != "no answer from <display> at <display>" || l.dev != nil || d.scans.Load() != scans+1 {
					t.Fatalf("Warm = %v, %d new scans, want a scrubbed error and a scan", err, d.scans.Load()-scans)
				}
				linkLockFree(t, lockPath)
				undo()
				sent, err := l.Send(t.Context(), linkFrame(), linkPer)
				if err != nil || sent.Stages.Connect != slowConnect || sent.Stages.Config != slowConfig {
					t.Fatalf("Send = %v, stages %+v", err, sent.Stages)
				}
			})
		})
	}
}

// The link of Warm drops before the frame: Send connects again at once, also when the drop comes to light in its upload.
func TestWarmLinkDrops(t *testing.T) {
	for _, in := range []string{"poll", "send"} {
		synctest.Test(t, func(t *testing.T) {
			l, d, _ := warmable(t)
			defer l.Close()
			if err := l.Warm(t.Context()); err != nil {
				t.Fatal(err)
			}
			if in == "poll" {
				d.msdErr = opendisplay.ErrDisconnected
				if err := l.Poll(); err == nil || l.dev != nil {
					t.Fatalf("Poll = %v, want an error and a close", err)
				}
			} else {
				d.updateErrs = []error{opendisplay.ErrDisconnected}
			}
			if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil || d.dials != 2 {
				t.Fatalf("%s: Send = %v, %d dials, want 2", in, err, d.dials)
			}
		})
	}
}

// A new size is no error of Warm: the caller paints at it, and the frame goes in full over the open link.
func TestWarmNewSize(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := warmable(t)
		defer l.Close()
		d.cfg = linkConfig(t, 480, 800)
		if err := l.Warm(t.Context()); err != nil || l.Size() != (Size{Width: 480, Height: 800}) {
			t.Fatalf("Warm = %v, size %+v", err, l.Size())
		}
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil || d.dials != 1 || d.count("update") != 1 {
			t.Fatalf("Send = %v, %d dials, calls %v", err, d.dials, d.calls)
		}
		if d.sawLast[len(d.sawLast)-1] {
			t.Error("the frame at the new size went as a change of the old one")
		}
	})
}

// The link of a Warm with no Send closes at the first Poll after warmFor, with a read before it. Its reading and its
// stages do not go out with a later Send, which connects again.
func TestWarmWithNoSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, lockPath := warmable(t)
		defer l.Close()
		if err := l.Warm(t.Context()); err != nil {
			t.Fatal(err)
		}
		opened, scans := time.Now(), d.scans.Load()
		for l.dev != nil && time.Since(opened) < time.Minute {
			linkLocked(t, lockPath)
			time.Sleep(time.Second)
			if err := l.Poll(); err != nil {
				t.Fatal(err)
			}
		}
		if open := time.Since(opened) - slowClose; open != warmFor {
			t.Fatalf("the link was open for %v, want %v", open, warmFor)
		}
		synctest.Wait()
		end := d.calls[max(len(d.calls)-2, 0):]
		if !slices.Equal(end, []string{"msd", "close"}) || d.scans.Load() != scans+1 {
			t.Fatalf("calls %v, %d new scans", d.calls, d.scans.Load()-scans)
		}
		linkLockFree(t, lockPath)
		d.adverts <- ble.Found{Address: linkAddr} // the next connect has no reading
		synctest.Wait()
		sent, err := l.Send(t.Context(), linkFrame(), linkPer)
		if err != nil || d.dials != 2 || sent.MV != 0 || sent.Stages.Connect != slowConnect {
			t.Fatalf("Send = %v, %d dials, MV %d, stages %+v", err, d.dials, sent.MV, sent.Stages)
		}
	})
}

// Warm reads the last report while the scan writes it: the race detector checks this.
func TestWarmDuringScan(t *testing.T) {
	l, d, _ := linkKnown(t)
	l.dial = func(ble.Found) (device, error) { return nil, errors.New("connect failed") }
	for range 50 {
		select {
		case d.adverts <- ble.Found{Address: linkAddr, MSD: linkAdvert(0x01), Cached: true}:
		case <-time.After(time.Second):
			t.Fatal("no scan runs after a failed Warm")
		}
		_ = l.Warm(t.Context())
	}
}

// A chirp closes the link of the last send. It reads the buttons first, so a press since the send is not lost. A failed
// read does not stop the chirp.
func TestChirpReadsOpenLink(t *testing.T) {
	l, d, _ := linkKnown(t)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	d.calls, d.msd = nil, pressAdvert(0x11)
	if err := l.Chirp(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"msd", "close", "buzzer", "close"}; !slices.Equal(d.calls, want) {
		t.Fatalf("calls %v, want %v", d.calls, want)
	}
	if r := next(t, l); r.Source != buttons.Link || r.Advert.DynamicData[0] != 0x11 {
		t.Fatalf("report %+v", r)
	}
}

// A per update send to a panel that sleeps reads the buttons and closes the link itself: an open link keeps the panel
// awake.
func TestSleepClosesInSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, lockPath := sleeper(t)
		advertise(d, false)
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
			t.Fatal(err)
		}
		if want := []string{"update", "msd", "close"}; !slices.Equal(d.calls, want) {
			t.Fatalf("calls %v, want %v", d.calls, want)
		}
		linkLockFree(t, lockPath)
	})
}
