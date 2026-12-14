package loop

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/stillboard/display"
)

// noAdvertDisplay is a fakeDisplay whose sends after the first have no battery reading (MV 0), as a send with
// no advert does.
type noAdvertDisplay struct{ *fakeDisplay }

func (d noAdvertDisplay) Send(ctx context.Context, f display.Frame, o display.SendOptions) (display.Sent, error) {
	d.mu.Lock()
	first := len(d.sends) == 0
	d.mu.Unlock()
	sent, err := d.fakeDisplay.Send(ctx, f, o)
	if !first {
		sent.MV = 0
	}
	return sent, err
}

// A send with no battery reading keeps the last reading: no "battery" log line and no change of the status.
func TestSendWithNoBatteryReading(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.hooked()
		r.start(t, nil, noAdvertDisplay{r.d})
		r.at(5 * time.Second)
		r.tu.add(ag("b", "working", 0))
		r.fire()
		r.at(2 * time.Minute)
		if n := len(r.sends()); n < 2 {
			t.Fatalf("%d sends, want 2 or more", n)
		}
		if n := strings.Count(r.log.String(), "battery "); n != 1 {
			t.Fatalf("%d battery lines, want 1\nlog:\n%s", n, r.log)
		}
		if b := r.last(t).Battery; b.MV != 3730 {
			t.Fatalf("status battery %+v, want 3730 mV", b)
		}
	})
}
