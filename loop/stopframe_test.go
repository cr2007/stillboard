package loop

import (
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
)

// SendStop is the crash watchdog path: one full frame with no chirp, a log line, and d stays open.
func TestSendStop(t *testing.T) {
	t.Parallel()
	c := config.Default()
	at := time.Date(2026, 12, 10, 14, 32, 0, 0, time.Local)
	d := &fakeDisplay{t0: time.Now(), size: display.DefaultSize}
	var b logBuf
	if err := SendStop(context.Background(), d, c, at, log.New(&b, "", 0)); err != nil {
		t.Fatalf("SendStop = %v", err)
	}
	if len(d.sends) != 1 || !d.sends[0].o.Full || d.sends[0].o.Chirp || d.sends[0].o.Mode != c.Display.Mode {
		t.Fatalf("sends %+v, want one full send in mode %q and no chirp", d.sends, c.Display.Mode)
	}
	if d.closed != 0 || b.String() != "stop frame sent\n" {
		t.Fatalf("closed %d, log %q", d.closed, b.String())
	}

	// A failed send gives its error and logs it.
	d = &fakeDisplay{t0: time.Now(), size: display.DefaultSize, err: errors.New("the link is lost")}
	b = logBuf{}
	if err := SendStop(context.Background(), d, c, at, log.New(&b, "", 0)); err == nil || !strings.Contains(b.String(), "stop frame failed") {
		t.Fatalf("SendStop = %v, log %q", err, b.String())
	}
}
