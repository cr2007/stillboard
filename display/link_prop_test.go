package display

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/devicelock"
	"github.com/cr2007/go-opendisplay/imaging"
	"github.com/cr2007/go-opendisplay/transport/ble"
	"pgregory.net/rapid"
)

// Class: a link that goes to the wrong display or leaves state behind (see docs/bug-classes.md).
// Rule: for any order of sends, polls, early connects, lost links, refusals, scan reports and answers from another
// display, the link keeps the address of its first connect, sends no frame to another display, holds the device lock
// only while a link is open, and writes no file but display.json. A send that fails closes the link at once, a good
// per update send at the next Poll.

// addrDev is the fake display that answered at addr. It records the address of each frame in got.
type addrDev struct {
	*linkFake
	addr string
	got  *[]string
}

func (a addrDev) Update(p *image.Paletted, f opendisplay.Frame, s *imaging.PartialState, o opendisplay.UploadOptions) (opendisplay.UpdateResult, error) {
	*a.got = append(*a.got, a.addr)
	return a.linkFake.Update(p, f, s, o)
}

func TestLinkProp(t *testing.T) {
	linkHome(t)
	cfg := linkConfig(t, 800, 480)
	addrs := []string{"AA:BB:CC:DD:EE:FF", "11:22:33:44:55:66"}
	rapid.Check(t, func(rt *rapid.T) {
		dir, err := os.MkdirTemp("", "stillboard-link-prop-")
		if err != nil {
			rt.Fatal(err)
		}
		defer os.RemoveAll(dir)
		lockPath := filepath.Join(dir, "run", "opendisplay-device.lock")
		d := &linkFake{cfg: cfg, found: ble.Found{Address: addrs[0], MSD: linkAdvert(0x01)}, adverts: make(chan ble.Found, 8)}
		l := NewLink(dir, lockPath)
		var got []string // the address of the display of each frame
		l.open = func(_ context.Context, target string) (device, ble.Found, error) {
			d.opens++
			if d.openErr != nil {
				return nil, d.found, d.openErr
			}
			return addrDev{d, d.found.Address, &got}, d.found, nil
		}
		l.dial = func(_ context.Context, f ble.Found) (device, error) {
			d.dials++
			return addrDev{d, f.Address, &got}, nil
		}
		l.scan = d.scan
		defer l.Close()
		pin, over := "", false // over: the next Poll closes the link
		rt.Repeat(map[string]func(*rapid.T){
			"": func(rt *rapid.T) {
				release, err := devicelock.Try(lockPath)
				if err == nil {
					release()
				}
				if locked := err != nil; locked != (l.dev != nil) {
					rt.Fatalf("lock held %v with an open link %v", locked, l.dev != nil)
				}
			},
			"poll": func(rt *rapid.T) {
				_ = l.Poll()
				if over && l.dev != nil {
					rt.Fatal("the link of a per update send is open after a Poll")
				}
				over = false
			},
			"warm": func(rt *rapid.T) {
				_ = l.Warm(context.Background(), time.Now().Add(10*time.Second))
				over = false // it keeps the open link for the next frame
				if pin == "" {
					pin = l.Address()
				}
			},
			"send": func(rt *rapid.T) {
				o := rapid.SampledFrom([]SendOptions{linkPer, linkHeld}).Draw(rt, "mode")
				_, err := l.Send(context.Background(), linkFrame(), o)
				if pin == "" {
					pin = l.Address()
				}
				for _, a := range got {
					if !strings.EqualFold(a, pin) {
						rt.Fatalf("a frame went to %s, not to the first display %s", a, pin)
					}
				}
				if l.Address() != pin {
					rt.Fatalf("address %q, want the first one %q", l.Address(), pin)
				}
				if err != nil && l.dev != nil {
					rt.Fatalf("send (%v, %s): the link is open", err, o.Mode)
				}
				over = err == nil && o.Mode != "held"
				es, _ := os.ReadDir(dir)
				for _, e := range es {
					if e.Name() != "display.json" && e.Name() != "run" {
						rt.Fatalf("the link wrote %s", e.Name())
					}
				}
			},
			"other": func(rt *rapid.T) { d.found.Address = rapid.SampledFrom(addrs).Draw(rt, "answers") },
			"report": func(rt *rapid.T) { // a fresh scan report: the next connect dials it
				l.stopScan()
				l.found, l.foundAt = ble.Found{Address: rapid.SampledFrom(addrs).Draw(rt, "reported"), MSD: linkAdvert(0x01)}, time.Now()
			},
			"stale": func(rt *rapid.T) { l.stopScan(); l.foundAt = time.Time{} },
			"lose":  func(rt *rapid.T) { d.updateErrs = append(d.updateErrs, opendisplay.ErrDisconnected) },
			"refuse": func(rt *rapid.T) {
				d.openErr = rapid.SampledFrom([]error{nil, errors.New("le-connection-abort-by-local"), errUnclaimed}).Draw(rt, "openErr")
			},
		})
	})
}
