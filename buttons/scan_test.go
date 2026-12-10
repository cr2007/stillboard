package buttons

import (
	"slices"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
)

// scanReport is one advert of the live scan: the time, the loop counter and the button byte.
type scanReport struct {
	ms   int
	loop int
	byt  byte
}

// liveScan is a 3 min scan of the live panel (2026-12-10 12:08). Ten presses: first white (id 2) 4 times, second
// white (id 1) 2 times, green (id 0), first white 2 times, second white. Loop 8 (a 60 s publish) is not in the
// scan. The last two reports are 60 s publishes.
var liveScan = []scanReport{
	{2230, 11, 0x0a},
	{20140, 12, 0x92}, {20300, 13, 0x12},
	{22820, 14, 0x9a}, {22870, 15, 0x1a},
	{23960, 0, 0xa2}, {24180, 1, 0x22},
	{34310, 2, 0xaa}, {37420, 3, 0x2a},
	{43370, 4, 0x89}, {43570, 5, 0x09},
	{44540, 6, 0x91}, {44690, 7, 0x11},
	{53760, 9, 0x88}, {53840, 10, 0x08},
	{64530, 11, 0xb2}, {65050, 12, 0x32},
	{75180, 13, 0xba}, {75470, 14, 0x3a},
	{75730, 15, 0x99}, {75920, 0, 0x19},
	{109150, 1, 0x19}, {167140, 2, 0x19},
}

// feedScan feeds the reports as adverts and gives all the actions.
func feedScan(tr *Tracker, rs []scanReport) []Action {
	var got []Action
	for _, r := range rs {
		data := make([]byte, 11)
		data[tr.Index] = r.byt
		a := advert.Advertisement{Format: advert.FormatV1, DynamicData: data, LoopCounter: r.loop}
		got = append(got, tr.Feed(Report{Advert, a, t0.Add(time.Duration(r.ms) * time.Millisecond)})...)
	}
	return got
}

// The whole scan: each press gives its action once, the releases and the 60 s publishes give none.
func TestLiveScan(t *testing.T) {
	want := []Action{PrevView, PrevView, PrevView, PrevView, NextView, NextView, Green, PrevView, PrevView, NextView}
	if got := feedScan(&Tracker{}, liveScan); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// The live fault: after an app restart the baseline holds id 1, and the scan sees only the releases (a quick tap
// shows down for 50 to 220 ms). The first release of id 0 and of id 2 must act. The first-press rule of
// Tracker.Feed drops them: it fails with Green and the first PrevView lost.
func TestLiveScanReleasesOnly(t *testing.T) {
	t.Skip("needs go-opendisplay: advert.PressTracker (not released; v0.10.0 has none), which counts the first " +
		"release of a new id; stillboard must add rules A and B of docs/spec/loop.md (Buttons_ptr.cfg)")
	rs := []scanReport{{44690, 7, 0x11}} // the baseline after the restart
	for _, r := range liveScan[13:] {
		if r.byt&0x80 == 0 {
			rs = append(rs, r)
		}
	}
	want := []Action{Green, PrevView, PrevView, NextView}
	if got := feedScan(&Tracker{}, rs); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
