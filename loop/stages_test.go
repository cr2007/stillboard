package loop

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/stillboard/display"
)

// stagesDisplay is a fakeDisplay whose sends take 4.1 s and give the time of each stage.
type stagesDisplay struct{ *fakeDisplay }

func (d stagesDisplay) Send(context.Context, display.Frame, display.SendOptions) (display.Sent, error) {
	time.Sleep(4100 * time.Millisecond)
	const ms = time.Millisecond
	return display.Sent{Refresh: opendisplay.UpdatedPartial, Bytes: 15285, Stages: display.Stages{Connect: 4800 * ms,
		Login: 200 * ms, Config: 100 * ms, Start: 1400 * ms, Data: 700 * ms, Panel: 1400 * ms, Close: 2100 * ms}}, nil
}

// The log line of a send gives its stages after the text that scripts/hil-check.sh reads.
func TestSendLogsStages(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.start(t, nil, stagesDisplay{r.d})
		r.at(5 * time.Second)
		want := "sent partial frame in 4.1 s, 15285 bytes (connect 4.8, login 0.2, config 0.1, start 1.4, data 0.7, panel 1.4, close 2.1)\n"
		if !strings.Contains(r.log.String(), want) {
			t.Fatalf("log:\n%s\nwant %s", r.log, want)
		}
	})
}
