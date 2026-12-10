package buttons

import (
	"slices"
	"testing"
)

// The whole live scan with each down byte dropped: the scan saw only the releases. Each press must act once.
func TestLiveScanAllReleasesOnly(t *testing.T) {
	var rs []scanReport
	for _, r := range liveScan {
		if r.byt&0x80 == 0 {
			rs = append(rs, r)
		}
	}
	want := []Action{PrevView, PrevView, PrevView, PrevView, NextView, NextView, Green, PrevView, PrevView, NextView}
	if got := feedScan(&Tracker{}, rs); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// stepLoop is one report with its loop counter and the actions it must give.
type stepLoop struct {
	src    Source
	loop   int
	reboot bool
	b      byte
	want   []Action
}

// runLoops feeds steps to a new tracker, 200 ms apart. The baseline is the first report that comes twice.
func runLoops(t *testing.T, steps []stepLoop) {
	t.Helper()
	tr := &Tracker{}
	for i, s := range steps {
		if got := feedByte(tr, s.src, s.loop, s.reboot, s.b, i*200); !slices.Equal(got, s.want) {
			t.Errorf("report %d (%v, loop %d, byte %#02x): got %v, want %v", i, s.src, s.loop, s.b, got, s.want)
		}
	}
}

// When the scan starts, BlueZ can give the last advert of the last scan first: at the app start, and after a link
// closes. A cached first report is no baseline. An old advert (loop counter 1 to 4 behind) gives nothing, also for a
// button id not seen yet.
func TestStaleReplayAtScanStart(t *testing.T) {
	runLoops(t, []stepLoop{
		{Advert, 2, false, 0x88, nil}, // the app start: a replay of a press of id 0 from before the start
		{Link, 5, false, 0x09, nil},   // the ReadMSD of the first send: baseline, id 1 count 1
		{Link, 5, false, 0x09, nil},   // the ReadMSD of the first send: baseline, id 1 count 1
		{Advert, 2, false, 0x88, nil}, // the old advert again
		{Advert, 6, false, 0x92, []Action{PrevView}},
		{Link, 7, false, 0x91, []Action{NextView}}, // a press over the link during a send
		{Link, 8, false, 0x11, nil},
		{Advert, 6, false, 0x92, nil}, // the scan starts again: the last advert before the link
		{Advert, 8, false, 0x11, nil},
		{Advert, 9, false, 0x9a, []Action{PrevView}}, // the next press: id 2 count 3
	})
}

// Two old adverts in a row: the second is compared with the last fresh report, not with the first old one.
func TestTwoStaleAdvertsInARow(t *testing.T) {
	runLoops(t, []stepLoop{
		{Link, 5, false, 0x09, nil},
		{Link, 5, false, 0x09, nil},
		{Advert, 2, false, 0x88, nil},
		{Advert, 3, false, 0x08, nil},
		{Advert, 4, false, 0x88, nil},
		{Advert, 6, false, 0x92, []Action{PrevView}},
	})
}

// An old advert from before a restart is stale, also with the reboot flag on after the first one.
func TestRebootThenStale(t *testing.T) {
	runLoops(t, []stepLoop{
		{Link, 9, false, 0x3a, nil},
		{Link, 9, false, 0x3a, nil},
		{Advert, 0, true, 0x0a, []Action{PrevView}}, // the restart: the wake click of id 2
		{Advert, 1, true, 0x0a, nil},
		{Advert, 15, true, 0x0a, nil}, // old
		{Advert, 2, true, 0x12, []Action{PrevView}},
	})
}

// TLC counterexample pt2m: a press before the start, then a cached advert of it comes twice. With the advert as the
// baseline, the first ReadMSD showed green count 1, an unknown count, and it acted. The baseline now comes from the
// first ReadMSD, so the cached advert does nothing and only the next real press acts.
func TestCachedAdvertIsNoBaseline(t *testing.T) {
	runLoops(t, []stepLoop{
		{Advert, 0, false, 0x72, nil}, // id 2 count 14: cached, from before the start
		{Advert, 0, false, 0x72, nil}, // the same replay again
		{Link, 1, false, 0x08, nil},   // the first ReadMSD: green count 1 is the baseline, not a press
		{Advert, 2, false, 0x90, []Action{Green}},
	})
}
