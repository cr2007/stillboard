package buttons

import (
	"slices"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
	"github.com/cr2007/go-opendisplay/config"
)

var t0 = time.Unix(1_800_000_000, 0)

// b builds a press byte: id bits 0-2, count bits 3-6, down bit 7.
func b(id, count int, down bool) byte {
	v := byte(id) | byte(count)<<3
	if down {
		v |= 0x80
	}
	return v
}

// v1 gives a v1 advert with the dynamic data data.
func v1(data []byte) advert.Advertisement {
	return advert.Advertisement{Format: advert.FormatV1, DynamicData: data}
}

type step struct {
	src  Source
	byt  byte
	ms   int
	want []Action
}

// feedByte feeds a v1 report with byte b at button byte 0, loop counter loop and the reboot flag reboot.
func feedByte(tr *Tracker, src Source, loop int, reboot bool, b byte, ms int) []Action {
	data := make([]byte, 11)
	data[0] = b
	a := advert.Advertisement{Format: advert.FormatV1, LoopCounter: loop & 15, RebootFlag: reboot, DynamicData: data}
	return tr.Feed(Report{src, a, t0.Add(time.Duration(ms) * time.Millisecond)})
}

// run feeds steps with loop counter 0. The first step comes twice: the panel sends each publish in many adverts, and
// the baseline is the first report that comes twice.
func run(t *testing.T, tr *Tracker, steps []step) {
	t.Helper()
	if len(steps) > 0 { // the baseline: the first ReadMSD, as Tracker needs
		feedByte(tr, Link, 0, false, steps[0].byt, steps[0].ms)
	}
	for i, s := range steps {
		got := feedByte(tr, s.src, 0, false, s.byt, s.ms)
		if !slices.Equal(got, s.want) {
			t.Errorf("step %d (byte %#02x at %d ms): got %v, want %v", i, s.byt, s.ms, got, s.want)
		}
	}
}

func TestDefaultMap(t *testing.T) {
	m := DefaultMap()
	if m[2] != PrevView || m[1] != NextView || m[0] != Green {
		t.Fatalf("map %v", m)
	}
}

// T1 of the live test: a baseline, then first white (2), second white (1), green (0).
func TestT1Sequence(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(0, 3, false), 0, nil}, // baseline
		{Advert, b(2, 1, true), 20_000, []Action{PrevView}},
		{Advert, b(2, 1, true), 20_025, nil},  // the same press, many adverts
		{Advert, b(2, 1, false), 20_150, nil}, // release
		{Advert, b(1, 1, true), 25_000, []Action{NextView}},
		{Advert, b(1, 1, false), 25_100, nil},
		{Advert, b(0, 4, true), 30_000, []Action{Green}},
		{Advert, b(0, 4, false), 30_100, nil},
	})
}

func TestNoActionOnFirstReport(t *testing.T) {
	run(t, &Tracker{}, []step{{Advert, b(2, 5, true), 0, nil}, {Advert, b(2, 6, true), 1000, []Action{PrevView}}})
}

func TestBothSourcesGiveOneAction(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(1, 1, false), 0, nil},
		{Link, b(1, 2, true), 5000, []Action{NextView}},
		{Advert, b(1, 2, true), 9000, nil}, // late advert of the same press
		{Link, b(1, 2, true), 9500, nil},
	})
}

// Presses during one send show as one step of the count: each counts, up to maxStep. The live test on 2026-12-10
// pressed the first white button twice with a short gap, and the second press was lost when a step gave one action.
func TestCountJumpGivesEachPress(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(1, 1, false), 0, nil},
		{Link, b(1, 3, false), 5000, []Action{NextView, NextView}},
		{Link, b(1, 6, false), 9000, []Action{NextView, NextView, NextView}},
	})
}

// A step over maxStep comes from an old advert: it gives one action, not a burst.
func TestCountJumpOverMaxGivesOne(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(1, 1, false), 0, nil},
		{Link, b(1, 7, false), 5000, []Action{NextView}},
	})
}

func TestCountWrapsAround(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(1, 15, false), 0, nil},
		{Advert, b(1, 0, true), 5000, []Action{NextView}},
	})
}

func TestRestartGivesNoFalseAction(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(1, 7, false), 0, nil},
		{Advert, 0, 5000, nil}, // restart
		{Advert, 0, 5100, nil},
		{Advert, b(1, 1, true), 9000, []Action{NextView}}, // the first press after it counts
	})
}

func TestOldByteIsIgnored(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(1, 5, false), 0, nil},
		{Advert, b(1, 6, true), 5000, []Action{NextView}},
		{Advert, b(1, 5, false), 9000, nil}, // a late advert of the old data
		{Advert, b(1, 6, true), 9100, nil},
	})
}

// Three fast presses (about 3 a second) and a bounce 189 ms after the first.
func TestFastPressesWithBounce(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(1, 0, false), 0, nil},
		{Advert, b(1, 1, true), 1000, []Action{NextView}},
		{Advert, b(1, 1, false), 1060, nil},
		{Advert, b(1, 2, true), 1189, nil}, // bounce
		{Advert, b(1, 2, false), 1200, nil},
		{Advert, b(1, 3, true), 1340, []Action{NextView}},
		{Advert, b(1, 3, false), 1400, nil},
		{Advert, b(1, 4, true), 1680, []Action{NextView}},
	})
}

func TestDebounceIsPerButton(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(1, 0, false), 0, nil},
		{Advert, b(1, 1, true), 1000, []Action{NextView}},
		{Advert, b(2, 1, true), 1100, []Action{PrevView}}, // another button: no bounce
	})
}

// Reports that carry no press give no action: an id off the map, short data and a legacy advert.
func TestNoPressReports(t *testing.T) {
	tr := &Tracker{}
	run(t, tr, []step{
		{Advert, b(5, 0, false), 0, nil},
		{Advert, b(5, 1, true), 1000, nil}, // id not in the map
	})
	if got := tr.Feed(Report{Advert: v1([]byte{})}); got != nil {
		t.Fatalf("short data gave %v", got)
	}
	if got := tr.Feed(Report{Advert: advert.Advertisement{Format: advert.FormatLegacy}, At: t0.Add(time.Hour)}); got != nil {
		t.Fatalf("legacy advert gave %v", got)
	}
}

// A step of 8 is the last one that acts (once: it comes from an old advert); a step of 9 is a step back and gives none.
func TestStepLimit(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(2, 0, false), 0, nil},
		{Advert, b(2, 8, true), 1000, []Action{PrevView}},
		{Advert, b(2, 1, true), 2000, nil}, // 8 to 1 in 4 bits is a step of 9
	})
}

// A press exactly Debounce after the last accepted press acts; one just under it is a bounce.
func TestDebounceEdge(t *testing.T) {
	gap := int(Debounce / time.Millisecond)
	run(t, &Tracker{}, []step{
		{Advert, b(2, 0, false), 0, nil},
		{Advert, b(2, 1, true), 1000, []Action{PrevView}},
		{Advert, b(2, 2, true), 1000 + gap - 1, nil},
		{Advert, b(2, 3, true), 1000 + gap, []Action{PrevView}},
	})
}

// The baseline byte holds one button only. The first report of another button keeps its count, which can be 9
// or more from before the start: a press acts, and a release acts too (the scan can miss the press).
func TestUnknownButtonHighCount(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Advert, b(0, 3, false), 0, nil}, // baseline: the green button
		{Advert, b(2, 10, true), 5000, []Action{PrevView}},
		{Advert, b(2, 11, true), 9000, []Action{PrevView}},
		{Advert, b(1, 12, false), 12_000, []Action{NextView}}, // only the release of the press came
		{Advert, b(1, 13, true), 15_000, []Action{NextView}},
	})
}

// feedData feeds a v1 report with the given dynamic data, loop counter loop, at ms.
func feedData(tr *Tracker, src Source, loop int, data []byte, ms int) []Action {
	a := advert.Advertisement{Format: advert.FormatV1, LoopCounter: loop & 15, DynamicData: data}
	return tr.Feed(Report{src, a, t0.Add(time.Duration(ms) * time.Millisecond)})
}

// Two input blocks on two button bytes: a report with a press on each gives both actions.
func TestInputsTwoBytes(t *testing.T) {
	tr := &Tracker{Inputs: []config.BinaryInputs{{ButtonDataByteIndex: 0}, {InstanceNumber: 1, ButtonDataByteIndex: 1}}}
	data := func(x, y byte) []byte { return []byte{x, y, 0, 0, 0, 0, 0, 0, 0, 0, 0} }
	feedData(tr, Link, 0, data(b(0, 0, false), b(1, 0, false)), 0) // the baseline
	if got := feedData(tr, Advert, 1, data(b(0, 1, true), b(1, 1, true)), 1000); !slices.Equal(got, []Action{Green, NextView}) {
		t.Fatalf("got %v, want [Green NextView]", got)
	}
	if got := feedData(tr, Advert, 2, data(b(0, 1, false), b(2, 1, true)), 2000); !slices.Equal(got, []Action{PrevView}) {
		t.Fatalf("got %v, want [PrevView]: only byte 1 changed", got)
	}
}

// An ADC ladder (input type 3) counts all its buttons in one count: a press of another button is one step, not the
// whole count of that button.
func TestInputsLadder(t *testing.T) {
	tr := &Tracker{Inputs: []config.BinaryInputs{{InputType: 3, ButtonDataByteIndex: 2}}}
	data := func(x byte) []byte { return []byte{0, 0, x, 0, 0, 0, 0, 0, 0, 0, 0} }
	feedData(tr, Link, 0, data(b(1, 0, false)), 0) // the baseline
	if got := feedData(tr, Advert, 1, data(b(1, 1, true)), 1000); !slices.Equal(got, []Action{NextView}) {
		t.Fatalf("got %v, want [NextView]", got)
	}
	if got := feedData(tr, Advert, 2, data(b(0, 2, true)), 2000); !slices.Equal(got, []Action{Green}) {
		t.Fatalf("got %v, want one Green: the shared count went up by 1", got)
	}
	if got := feedData(tr, Advert, 3, data(b(1, 3, true)), 3000); !slices.Equal(got, []Action{NextView}) {
		t.Fatalf("got %v, want one NextView: one count for all buttons, not 1 to 3 for id 1", got)
	}
}
