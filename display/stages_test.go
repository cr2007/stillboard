package display

import (
	"context"
	"image"
	"testing"
	"testing/synctest"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/imaging"
	"github.com/cr2007/go-opendisplay/transport/ble"
)

// The time of each call of a slowDev. Update gives its first progress call after slowStart, and each later one slowData
// after the one before it.
const (
	slowConnect = 4800 * time.Millisecond
	slowLogin   = 200 * time.Millisecond
	slowConfig  = 100 * time.Millisecond
	slowStart   = 1400 * time.Millisecond
	slowData    = 700 * time.Millisecond
	slowPanel   = 1400 * time.Millisecond
	slowClose   = 2100 * time.Millisecond
)

// slowDev is a linkFake that takes a known time in each stage. sent holds the progress calls of an Update.
type slowDev struct {
	*linkFake
	sent []int
}

func (d *slowDev) Config() (*config.Config, error) {
	time.Sleep(slowConfig)
	return d.linkFake.Config()
}

func (d *slowDev) Update(p *image.Paletted, f opendisplay.Frame, s *imaging.PartialState, o opendisplay.UploadOptions) (opendisplay.UpdateResult, error) {
	wait := slowStart
	for _, n := range d.sent {
		time.Sleep(wait)
		wait = slowData
		o.Progress(n, 100)
	}
	time.Sleep(slowPanel)
	return d.linkFake.Update(p, f, s, o)
}

func (d *slowDev) Close() error {
	time.Sleep(slowClose)
	return d.linkFake.Close()
}

// slowLink gives a Link in a synctest bubble whose display is a slowDev with the progress calls sent.
func slowLink(t *testing.T, sent ...int) (*Link, *linkFake, string) {
	t.Helper()
	l, d, lockPath := linkNew(t)
	d.found.Address = linkAddr
	up := func() device {
		time.Sleep(slowConnect)
		l.linked = time.Now()
		time.Sleep(slowLogin)
		return &slowDev{d, sent}
	}
	l.open = func(context.Context, string) (device, ble.Found, error) { d.opens++; return up(), d.found, nil }
	l.dial = func(context.Context, ble.Found) (device, error) { d.dials++; return up(), nil }
	return l, d, lockPath
}

// Send gives the time of each stage. The data goes from the first to the last progress call, also when it goes backwards:
// a refused partial goes full. With no progress call, all of the Update time is the panel. A retry adds its stages. The close is
// the last one before the return of Send: for a send with no retry, that of the send before it.
func TestStages(t *testing.T) {
	one := Stages{Connect: slowConnect, Login: slowLogin, Config: slowConfig, Start: slowStart, Data: slowData,
		Panel: slowPanel, Close: slowClose}
	for _, c := range []struct {
		name string
		sent []int
		errs []error
		want Stages
	}{
		{"one try", []int{50, 100}, nil, one},
		{"progress goes backwards", []int{100, 10}, nil, one},
		{"no progress", nil, nil, Stages{one.Connect, one.Login, one.Config, 0, 0, one.Panel, one.Close}},
		{"retry", []int{50, 100}, []error{opendisplay.ErrDisconnected},
			Stages{2 * one.Connect, 2 * one.Login, 2 * one.Config, 2 * one.Start, 2 * one.Data, 2 * one.Panel, one.Close}},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l, d, _ := slowLink(t, c.sent...)
				defer l.Close()
				if _, err := l.Send(t.Context(), linkFrame(), linkPer); err != nil {
					t.Fatal(err)
				}
				hangUp(t, l)
				d.updateErrs = c.errs
				sent, err := l.Send(t.Context(), linkFrame(), linkPer)
				if err != nil || sent.Stages != c.want {
					t.Fatalf("Send = %v, stages %+v, want %+v", err, sent.Stages, c.want)
				}
			})
		})
	}
}

// A stage that did not run is 0: a send over the open link has no connect and does not give an old close again.
func TestStagesOpenLink(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, d, _ := slowLink(t, 50, 100)
		defer l.Close()
		d.updateErrs = []error{opendisplay.ErrDisconnected}
		for i, want := range []Stages{{Close: slowClose}, {}} {
			sent, err := l.Send(t.Context(), linkFrame(), linkHeld)
			if err != nil {
				t.Fatal(err)
			}
			got := sent.Stages
			if got.Close != want.Close || i > 0 && got.Connect+got.Login+got.Config != 0 {
				t.Fatalf("send %d: stages %+v", i+1, got)
			}
		}
	})
}
