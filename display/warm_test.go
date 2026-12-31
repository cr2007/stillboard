package display

import (
	"cmp"
	"context"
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

// soon is the due time of a frame at the start of its early connect.
func soon() time.Time { return time.Now().Add(10 * time.Second) }

// linkLocked fails the test when the lock at path is free.
func linkLocked(t *testing.T, path string) {
	t.Helper()
	if _, err := devicelock.Try(path); !errors.Is(err, devicelock.ErrBusy) {
		t.Fatalf("devicelock.Try with an open link = %v, want ErrBusy", err)
	}
}

// Warm connects one time. The next Send uses that link and gives the stages of its connect. It reads the battery again:
// the reading of Warm can be from less than 2 min after the last upload, and then the loop refuses it.
func TestWarm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, lockPath := warmable(t)
		defer l.Close()
		for range 2 {
			if err := l.Warm(t.Context(), soon()); err != nil {
				t.Fatal(err)
			}
		}
		linkLocked(t, lockPath)
		time.Sleep(3 * time.Second)
		d.msd = linkAdvert(0x01)
		d.msd[12]-- // 10 mV less than at the connect
		seen := time.Now()
		sent, err := l.Send(t.Context(), linkFrame(), linkPer)
		if err != nil || d.dials != 1 || d.opens != 0 {
			t.Fatalf("Send = %v, %d dials, %d opens, want one dial of Warm", err, d.dials, d.opens)
		}
		if !d.sawLast[len(d.sawLast)-1] {
			t.Error("the frame over the early link does not know the last frame: it goes in full")
		}
		if sent.MV != 3720 || sent.Chemistry != 5 || !sent.Seen.Equal(seen) {
			t.Errorf("MV %d, Chemistry %d, Seen %v, want 3720 mV at the start of Send, %v", sent.MV, sent.Chemistry, sent.Seen, seen)
		}
		want := Stages{slowConnect, slowLogin, slowConfig, slowStart, slowData, slowPanel, slowClose}
		if sent.Stages != want {
			t.Errorf("stages %+v, want %+v", sent.Stages, want)
		}
		// the reading goes out one time
		if sent, err = l.Send(t.Context(), linkFrame(), linkPer); err != nil || sent.MV != 0 || sent.Stages.Connect != 0 {
			t.Errorf("the next Send over the link: %v, MV %d, stages %+v", err, sent.MV, sent.Stages)
		}
	})
}

// Warm does nothing with no fresh scan report, with a panel that sleeps (also with the gate off) and with a held link:
// no connect, no stop of the scan, no lock.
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
				l, d, lockPath := warmable(t)
				defer l.Close()
				c.set(t, l)
				dev, until := l.dev, l.until
				d.calls, d.dials = nil, 0
				scans, scan := d.scans.Load(), l.scanDone
				if err := l.Warm(t.Context(), soon()); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if d.opens+d.dials+len(d.calls) != 0 || d.scans.Load() != scans || l.scanDone != scan {
					t.Fatalf("%d opens, %d dials, calls %v, %d new scans", d.opens, d.dials, d.calls, d.scans.Load()-scans)
				}
				if l.dev != dev || l.until != until {
					t.Fatal("Warm changed the open link")
				}
				if dev == nil {
					linkLockFree(t, lockPath)
				}
			})
		})
	}
	l, d, _ := linkNew(t) // no display is known
	if err := l.Warm(t.Context(), soon()); err != nil || d.opens+d.dials != 0 {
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
			l.dial = func(context.Context, ble.Found) (device, error) { return nil, secret }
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
				err := l.Warm(t.Context(), soon())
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
			if err := l.Warm(t.Context(), soon()); err != nil {
				t.Fatal(err)
			}
			if in == "poll" {
				d.msdErr = opendisplay.ErrDisconnected
				if err := l.Poll(); err == nil || l.dev != nil {
					t.Fatalf("Poll = %v, want an error and a close", err)
				}
			} else {
				d.msdErr, d.updateErrs = opendisplay.ErrDisconnected, []error{opendisplay.ErrDisconnected}
			}
			sent, err := l.Send(t.Context(), linkFrame(), linkPer)
			if err != nil || d.dials != 2 || sent.MV != 3730 {
				t.Fatalf("%s: Send = %v, %d dials, want 2, MV %d", in, err, d.dials, sent.MV)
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
		if err := l.Warm(t.Context(), soon()); err != nil || l.Size() != (Size{Width: 480, Height: 800}) {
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

// The link of a Warm with no Send closes at the first Poll that comes 5 s after the due time, or after a connect that
// ends later, with a read before it. A Warm for a later due time keeps it open, also when a send opened it. Its reading
// and its stages do not go out with a later Send, which connects again.
func TestWarmWithNoSend(t *testing.T) {
	const up = slowConnect + slowLogin + slowConfig
	for _, c := range []struct {
		name string
		sent bool            // a good per update send opened the link
		dues []time.Duration // the due time of each Warm, since the start of the first one
		open time.Duration   // from the first Warm to the start of the close, at a poll each 1 s after its end
	}{
		{"one frame", false, []time.Duration{10 * time.Second}, up + 10*time.Second},
		{"slow connect", false, []time.Duration{3 * time.Second}, up + 5*time.Second},
		{"later frame", false, []time.Duration{10 * time.Second, 20 * time.Second}, up + 20*time.Second},
		{"earlier frame", false, []time.Duration{20 * time.Second, 10 * time.Second}, up + 20*time.Second},
		{"link of a send", true, []time.Duration{10 * time.Second}, 15 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l, d, lockPath := warmable(t)
				defer l.Close()
				if c.sent {
					if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
						t.Fatal(err)
					}
				}
				begin, scans := time.Now(), d.scans.Load()
				for _, due := range c.dues {
					if err := l.Warm(t.Context(), begin.Add(due)); err != nil {
						t.Fatal(err)
					}
				}
				for l.dev != nil && time.Since(begin) < time.Minute {
					linkLocked(t, lockPath)
					time.Sleep(time.Second)
					if err := l.Poll(); err != nil {
						t.Fatal(err)
					}
				}
				if open := time.Since(begin) - slowClose; open != c.open || d.dials != 1 {
					t.Fatalf("the link closes after %v, want %v; %d dials, want 1", open, c.open, d.dials)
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
		})
	}
}

// Warm reads the last report while the scan writes it: the race detector checks this.
func TestWarmDuringScan(t *testing.T) {
	l, d, _ := linkKnown(t)
	l.dial = func(context.Context, ble.Found) (device, error) { return nil, errors.New("connect failed") }
	for range 50 {
		select {
		case d.adverts <- ble.Found{Address: linkAddr, MSD: linkAdvert(0x01), Cached: true}:
		case <-time.After(time.Second):
			t.Fatal("no scan runs after a failed Warm")
		}
		_ = l.Warm(t.Context(), soon())
	}
}

// A chirp closes the link of the last send. It reads the buttons first, so a press since the send is not lost. A failed
// read does not stop the chirp.
func TestChirpReadsOpenLink(t *testing.T) {
	for _, readErr := range []error{nil, opendisplay.ErrDisconnected} {
		l, d, _ := linkKnown(t)
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
			t.Fatal(err)
		}
		d.calls, d.msd, d.msdErr = nil, pressAdvert(0x11), readErr
		if err := l.Chirp(t.Context()); err != nil {
			t.Fatalf("read error %v: Chirp = %v", readErr, err)
		}
		if want := []string{"msd", "close", "buzzer", "close"}; !slices.Equal(d.calls, want) {
			t.Fatalf("read error %v: calls %v, want %v", readErr, d.calls, want)
		}
		if readErr != nil {
			continue
		}
		if r := next(t, l); r.Source != buttons.Link || r.Advert.DynamicData[0] != 0x11 {
			t.Fatalf("report %+v", r)
		}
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

// The scan report before an early connect has the reboot flag. A good Send clears it in the link, also with no new
// report: else the loop sends the board in full one more time.
func TestRebootedUntilSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := warmable(t)
		defer l.Close()
		d.adverts <- ble.Found{Address: linkAddr, MSD: linkAdvert(0x03)}
		synctest.Wait()
		if err := l.Warm(t.Context(), soon()); err != nil || !l.Rebooted() {
			t.Fatalf("Warm = %v, Rebooted %v, want true", err, l.Rebooted())
		}
		if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil || l.Rebooted() {
			t.Fatalf("Send = %v, Rebooted %v, want false", err, l.Rebooted())
		}
	})
}

// The Poll that closes the link of a send gives the error of its read: a press can be lost, and the log must say why.
func TestClosingPollError(t *testing.T) {
	l, d, _ := linkKnown(t)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
		t.Fatal(err)
	}
	d.msdErr = opendisplay.ErrDisconnected
	if err := l.Poll(); !errors.Is(err, opendisplay.ErrDisconnected) || l.dev != nil {
		t.Fatalf("Poll = %v, open link %t, want the read error and a close", err, l.dev != nil)
	}
}

// A connect from a scan report can take 12 s. The read of the button baseline must live through it.
func TestBaselineSlowConnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := linkKnown(t)
		defer l.Close()
		advertise(d, false)
		<-l.Buttons()
		l.size.Buttons, d.msd = true, pressAdvert(0x11)
		l.dial = func(ctx context.Context, _ ble.Found) (device, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(12 * time.Second):
				return d, nil
			}
		}
		if err := l.Poll(); err != nil || !l.based {
			t.Fatalf("Poll = %v, baseline %t, want the baseline", err, l.based)
		}
	})
}

// The connect of a real Link names the display by its address, so a key file of another display does not refuse it. It
// times the link apart from the login, ends with its ctx, and tells the person how to claim a display again.
func TestLogin(t *testing.T) {
	linkHome(t)
	defer func(f func(context.Context, ble.Found, ble.OpenOptions) (ble.Opened, error)) { openWith = f }(openWith)
	synctest.Test(t, func(t *testing.T) {
		var openErr error
		openWith = func(ctx context.Context, f ble.Found, o ble.OpenOptions) (ble.Opened, error) {
			if o.Target != f.Address {
				t.Errorf("target %q, want the address", o.Target)
			}
			time.Sleep(slowConnect)
			o.Connected(nil)
			time.Sleep(slowLogin)
			return ble.Opened{Device: &opendisplay.Device{}}, cmp.Or(ctx.Err(), openErr)
		}
		l, begin := NewLink(t.TempDir(), ""), time.Now()
		if _, err := l.dial(t.Context(), ble.Found{Address: linkAddr}); err != nil || l.linked.Sub(begin) != slowConnect {
			t.Errorf("dial = %v, link after %v, want %v", err, l.linked.Sub(begin), slowConnect)
		}
		openErr = opendisplay.ErrUnclaimed
		if _, err := l.dial(t.Context(), ble.Found{Address: linkAddr}); err != errUnclaimed {
			t.Errorf("dial = %v, want %v", err, errUnclaimed)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := l.dial(ctx, ble.Found{Address: linkAddr}); !errors.Is(err, context.Canceled) {
			t.Errorf("dial after a quit = %v, want the end of the ctx", err)
		}
	})
}
