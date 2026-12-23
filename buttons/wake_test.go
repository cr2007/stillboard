package buttons

import (
	"slices"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
	"pgregory.net/rapid"
)

// The button byte around a deep sleep, from the OpenDisplay firmware. The byte is id | count<<3 | down<<7
// (device_control.cpp:668-670). Counts are in RAM, so each wake starts them at 0 (main.h:118, device_control.cpp:880,930);
// the loop counter and the reboot flag stay (main.h:106,113).
//
//	moment                     bytes                            reboot  firmware
//	before sleep               last edge: id|n<<3               0       device_control.cpp:663-674, main.cpp:614
//	timer wake                 0x00                             0       main.cpp:259-264,294
//	button wake                0x00, then 0x80|1<<3|id,         0       main.cpp:294-299,
//	                           80 ms later 1<<3|id                      device_control.cpp:677-698
//	held through a boot        release: id|0<<3, no count       0       device_control.cpp:803,930
//	reboot                     0x00                             1       main.cpp:264
//
// A held wake button gets no release until the finger lifts (device_control.cpp:691-696). The synthetic click
// stands for the press that woke the panel, so it is one action.

// A wake that the scan sees only by its click: the count goes back to 1.
func TestWakeClickAfterHigherCount(t *testing.T) {
	for n := 2; n <= 8; n++ {
		run(t, &Tracker{}, []step{
			{Link, b(1, n, false), 0, nil}, // before sleep
			{Advert, b(1, 1, true), 200_000, []Action{NextView}},
			{Advert, b(1, 1, false), 200_100, nil},
			{Advert, b(1, 2, true), 205_000, []Action{NextView}}, // a real press after the wake
		})
	}
}

// The click is 80 ms long: the scan can see only its release.
func TestWakeClickSeenByRelease(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Link, b(2, 5, false), 0, nil},
		{Advert, b(2, 1, false), 200_000, []Action{PrevView}},
	})
}

// A count that drops to 0 after a wake is a new baseline: the zero byte of a wake, and the release of a button held
// through a boot, up to count 11 (see TestCountZeroAmbiguity for 12 to 15).
func TestWakeZeroGivesNoAction(t *testing.T) {
	for n := 1; n <= 14; n++ {
		run(t, &Tracker{}, []step{
			{Link, b(1, n, false), 0, nil},
			{Advert, 0, 130_000, nil},
			{Advert, b(1, 1, true), 140_000, []Action{NextView}},
		})
		if n > 11 {
			continue
		}
		run(t, &Tracker{}, []step{
			{Link, b(1, n, false), 0, nil},
			{Advert, b(1, 0, false), 130_000, nil},
			{Advert, b(1, 1, true), 140_000, []Action{NextView}},
		})
	}
}

// The model of the panel. Each publish adds 1 to the loop counter, also an unseen one. lib is a second library tracker
// without the guard of Tracker: it says which presses the scan can know at all. Its losses (replays, and reports that
// its 4-bit loop counter reads as stale) are not faults of the guard.
type panel struct {
	tr     Tracker
	lib    *advert.PressTracker
	counts [3]int // the press count of each button in RAM
	loop   int
	reboot bool
	last   byte           // the last byte that the scan saw
	report Report         // the last report that the scan saw
	made   map[Action]int // the presses of the person
	ms     int
	got    []Action
}

func newPanel() *panel {
	p := &panel{lib: advert.NewPressTracker(0), made: map[Action]int{}}
	feedByte(&p.tr, Link, 0, false, 0, 0)
	a := advert.Advertisement{Format: advert.FormatV1, DynamicData: make([]byte, 11)}
	p.lib.Feed(a) // a report that comes twice is the baseline
	p.lib.Feed(a)
	return p
}

// publish sends data as one advert and, if the scan sees it, feeds it. It is true when lib reads a press from it.
func (p *panel) publish(data byte, sees bool) bool {
	p.loop++
	p.ms += 400
	if !sees {
		return false
	}
	p.last = data
	p.report = Report{Advert, advert.Advertisement{Format: advert.FormatV1, LoopCounter: p.loop & 15, RebootFlag: p.reboot,
		DynamicData: append([]byte{data}, make([]byte, 10)...)}, t0.Add(time.Duration(p.ms) * time.Millisecond)}
	return p.replay()
}

// replay feeds the last report to both trackers. It is true when lib reads a press from it.
func (p *panel) replay() bool {
	p.got = append(p.got, p.tr.Feed(p.report)...)
	lp := p.lib.Feed(p.report.Advert)
	// A step back is an older byte, except to count 1. So a count of 2 or more that is lower than the last one that the
	// scan saw gives none: it did not see the click of the wake.
	return len(lp) > 0 && (lp[0].Count <= 8 || p.report.Advert.DynamicData[0]>>3&15 == 1)
}

// The operations on the panel. A script byte gives one: the kind is the byte modulo opKinds, the button the rest.
const (
	opPress     = iota // one press of a button: two edges
	opTimerWake        // a wake by the timer: the zero byte
	opSeenWake         // a wake by a button, the scan sees the zero byte
	opBlindWake        // a wake by a button, the scan sees only the click
	opReboot           // a reboot, then the connect of the host
	opRepeat           // the last report again, as BlueZ replays it
	opRefresh          // the same bytes with a new loop counter, as each 60 s
	opKinds
)

// apply does one operation and gives its fault, or "": never more actions for a button than the person pressed it, none
// from a wake, a reboot or a repeat alone, and a press that lib reads gives an action of its button. A refresh can give
// the action of a press that the library dropped before.
func (p *panel) apply(kind, id int) string {
	before, known := len(p.got), false
	switch kind {
	case opPress:
		// At most 12 presses of one button in a window: from 13 the count wraps back into reach of a click.
		if p.counts[id] == 12 {
			return ""
		}
		p.ms += 1000
		known = p.press(id)
	case opTimerWake:
		p.counts, p.ms = [3]int{}, p.ms+120_000
		p.publish(0, true)
	case opSeenWake, opBlindWake:
		p.counts, p.ms = [3]int{}, p.ms+30_000
		p.publish(0, kind == opSeenWake)
		p.publish(0, kind == opSeenWake)
		if len(p.got) != before {
			return "an action from a wake alone"
		}
		known = p.press(id) // the synthetic click stands for the press that woke the panel
	case opReboot:
		// The loop counter goes on: a restart at 0 can also make the library drop a later report as stale.
		p.counts, p.reboot, p.ms = [3]int{}, true, p.ms+10_000
		p.publish(0, true)
		p.publish(0, true)
		p.reboot = false
	case opRepeat:
		if p.report.Advert.Format != "" {
			p.replay()
		}
	case opRefresh:
		p.publish(p.last, true)
	}
	isPress := kind == opPress || kind == opSeenWake || kind == opBlindWake
	made := map[Action]int{}
	for _, a := range p.got {
		made[a]++
		if made[a] > p.made[a] {
			return "more actions than presses"
		}
	}
	added := p.got[before:]
	switch {
	case !isPress && kind != opRefresh && len(added) > 0:
		return "an action without a press"
	case known && !slices.Contains(added, DefaultMap()[id]):
		return "a lost press"
	}
	return ""
}

// press publishes the two edges of one press of id. It is true when lib reads it.
func (p *panel) press(id int) bool {
	p.made[DefaultMap()[id]]++
	p.counts[id] = (p.counts[id] + 1) & 15
	down := p.publish(b(id, p.counts[id], true), true)
	up := p.publish(b(id, p.counts[id], false), true)
	return down || up
}

// TestPropertyPressesAcrossSleeps checks the rules of apply through sleeps, wakes, reboots and repeated adverts.
func TestPropertyPressesAcrossSleeps(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := newPanel()
		for i, c := range rapid.SliceOfN(rapid.Byte(), 0, 60).Draw(t, "script") {
			if fault := p.apply(int(c)%opKinds, int(c)/opKinds%3); fault != "" {
				t.Fatalf("op %d (kind %d, button %d): %s: got %v", i, int(c)%opKinds, int(c)/opKinds%3, fault, p.got)
			}
		}
	})
}

// FuzzPressesAcrossSleeps checks the rules of apply on scripts from the fuzzer, and that the repeated
// adverts change nothing: the script without them gives the same actions. The seeds are the rows of the byte table.
func FuzzPressesAcrossSleeps(f *testing.F) {
	op := func(kind, id int) byte { return byte(kind + opKinds*id) }
	f.Add([]byte{op(opPress, 1), op(opPress, 1), op(opTimerWake, 0), op(opPress, 1)})                         // timer wake
	f.Add([]byte{op(opPress, 2), op(opPress, 2), op(opBlindWake, 2), op(opRepeat, 0), op(opPress, 2)})        // button wake
	f.Add([]byte{op(opPress, 0), op(opSeenWake, 1), op(opRefresh, 0), op(opSeenWake, 0)})                     // zero seen
	f.Add([]byte{op(opPress, 1), op(opReboot, 0), op(opRepeat, 0), op(opPress, 1), op(opBlindWake, 1)})       // reboot
	f.Add([]byte{op(opBlindWake, 2), op(opBlindWake, 0), op(opPress, 2), op(opBlindWake, 0), op(opPress, 0)}) // losses
	f.Fuzz(func(t *testing.T, script []byte) {
		p, plain := newPanel(), newPanel()
		for i, c := range script[:min(len(script), 200)] {
			kind, id := int(c)%opKinds, int(c)/opKinds%3
			if fault := p.apply(kind, id); fault != "" {
				t.Fatalf("op %d (kind %d, button %d): %s: got %v", i, kind, id, fault, p.got)
			}
			if kind != opRepeat {
				plain.apply(kind, id)
			}
			if !slices.Equal(p.got, plain.got) {
				t.Fatalf("op %d: the repeated adverts changed the actions: %v, without them %v", i, p.got, plain.got)
			}
		}
	})
}

// A wrap to count 0 is still a press: 1 to 4 presses that end at count 0, seen by the last release or the last press.
func TestWakeGuardKeepsWrap(t *testing.T) {
	for n := 1; n <= 4; n++ {
		for _, down := range []bool{false, true} {
			run(t, &Tracker{}, []step{
				{Link, b(1, 16-n, false), 0, nil},
				{Advert, b(1, 0, down), 5000, slices.Repeat([]Action{NextView}, n)},
			})
		}
	}
}

// The firmware sends the same bytes for two histories here, so the rule takes the real presses across a wrap. A button
// held through a boot after 12 to 15 presses gives 4 to 1 actions, and a wake click after 13 to 15 presses 4 to 2.
func TestCountZeroAmbiguity(t *testing.T) {
	for n := 13; n <= 15; n++ {
		run(t, &Tracker{}, []step{
			{Link, b(1, n, false), 0, nil},
			{Advert, b(1, 1, true), 200_000, slices.Repeat([]Action{NextView}, 17-n)},
		})
	}
}
