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
// through a boot.
func TestWakeZeroGivesNoAction(t *testing.T) {
	for n := 1; n <= 14; n++ {
		run(t, &Tracker{}, []step{
			{Link, b(1, n, false), 0, nil},
			{Advert, 0, 130_000, nil},
			{Advert, b(1, 1, true), 140_000, []Action{NextView}},
		})
		run(t, &Tracker{}, []step{
			{Link, b(1, n, false), 0, nil},
			{Advert, b(1, 0, false), 130_000, nil},
			{Advert, b(1, 1, true), 140_000, []Action{NextView}},
		})
	}
}

// The model of the panel and of what the scan sees of it. Each publish adds 1 to the loop counter, also an unseen
// one. seen, last and recent say what the library tracker knows, to tell its losses from faults.
type panel struct {
	tr     Tracker
	counts [3]int // the press count of each button in RAM
	loop   int
	reboot bool
	last   byte     // the last new byte that the tracker saw
	seen   [3]int   // the last count of each button that the tracker saw
	recent [][2]int // its last 8 reports: loop counter (plus 16 with the reboot flag) and byte
	report Report   // its last report
	ms     int
	got    []Action
	want   []Action
}

func newPanel() *panel {
	p := &panel{recent: [][2]int{{0, 0}}}
	feedByte(&p.tr, Link, 0, false, 0, 0)
	return p
}

// publish sends data as one advert and, if the scan sees it, feeds it. It is true when the advert shows a press
// that the tracker can know: not a report that the library drops, and not the bytes that it has.
func (p *panel) publish(data byte, sees bool) bool {
	p.loop++
	p.ms += 400
	if !sees {
		return false
	}
	p.report = Report{Advert, advert.Advertisement{Format: advert.FormatV1, LoopCounter: p.loop & 15, RebootFlag: p.reboot,
		DynamicData: append([]byte{data}, make([]byte, 10)...)}, t0.Add(time.Duration(p.ms) * time.Millisecond)}
	p.got = append(p.got, p.tr.Feed(p.report)...)
	key := [2]int{p.loop & 15, int(data)}
	if p.reboot {
		key[0] += 16
	}
	// The library drops a replay of one of its last 8 reports, and a report 1 to 4 loop steps behind the last one. The
	// loop counter has 4 bits, so both can drop a new report after unseen or dropped ones (its limit, without a sleep
	// too). A new reboot flag skips the second rule.
	last := p.recent[len(p.recent)-1]
	replay := last != key && slices.Contains(p.recent, key)
	behind := (last[0] - key[0]) & 15
	rebooted := p.reboot && last[0] < 16
	if replay || !rebooted && behind >= 1 && behind <= 4 {
		return false
	}
	p.recent = append(p.recent, key)
	p.recent = p.recent[max(0, len(p.recent)-8):]
	id, count := int(data&7), int(data>>3)&15
	news := data != 0 && (count != p.seen[id] || data&0x80 != 0 && p.last == data&0x7f)
	p.last = data
	if data == 0 {
		p.seen = [3]int{}
	} else {
		p.seen[id] = count
	}
	return news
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

// apply does one operation. It is false when the operation gave an action and no press of the person did.
func (p *panel) apply(kind, id int) bool {
	before := len(p.got)
	switch kind {
	case opPress:
		// At most 12 presses of one button in a window: from 13 the count wraps back into reach of a click.
		if p.counts[id] == 12 {
			return true
		}
		p.ms += 1000
		p.press(id)
		return true
	case opTimerWake:
		p.counts, p.ms = [3]int{}, p.ms+120_000
		p.publish(0, true)
	case opSeenWake, opBlindWake:
		p.counts, p.ms = [3]int{}, p.ms+30_000
		p.publish(0, kind == opSeenWake)
		p.publish(0, kind == opSeenWake)
		woke := len(p.got) == before
		p.press(id) // the synthetic click stands for the press that woke the panel
		return woke
	case opReboot:
		// The loop counter goes on: a restart at 0 can also make the library drop a later report as stale.
		p.counts, p.reboot, p.ms = [3]int{}, true, p.ms+10_000
		p.publish(0, true)
		p.publish(0, true)
		p.reboot = false
	case opRepeat:
		if p.report.Advert.Format != "" {
			p.got = append(p.got, p.tr.Feed(p.report)...)
		}
	case opRefresh:
		p.publish(p.last, true)
	}
	return len(p.got) == before
}

// press publishes the two edges of one press of id. It wants one action, unless the library cannot know the press.
func (p *panel) press(id int) {
	p.counts[id] = (p.counts[id] + 1) & 15
	down := p.publish(b(id, p.counts[id], true), true)
	up := p.publish(b(id, p.counts[id], false), true)
	if down || up {
		p.want = append(p.want, DefaultMap()[id])
	}
}

// check does one operation and gives its fault, or "": after each one the actions are the presses of the person.
func check(p *panel, kind, id int) string {
	switch {
	case !p.apply(kind, id):
		return "an action without a press"
	case !slices.Equal(p.got, p.want):
		return "not the presses of the person"
	}
	return ""
}

// TestPropertyPressesAcrossSleeps checks that the actions are the presses of the person through sleeps, wakes,
// reboots and repeated adverts.
func TestPropertyPressesAcrossSleeps(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := newPanel()
		for i, c := range rapid.SliceOfN(rapid.Byte(), 0, 60).Draw(t, "script") {
			if fault := check(p, int(c)%opKinds, int(c)/opKinds%3); fault != "" {
				t.Fatalf("op %d (kind %d, button %d): %s: got %v, want %v", i, int(c)%opKinds, int(c)/opKinds%3, fault, p.got, p.want)
			}
		}
	})
}

// FuzzPressesAcrossSleeps checks the invariants of the property on scripts from the fuzzer, and that the repeated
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
			if fault := check(p, kind, id); fault != "" {
				t.Fatalf("op %d (kind %d, button %d): %s: got %v, want %v", i, kind, id, fault, p.got, p.want)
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

// A wrap to count 0 is still a press: the release of the 16th press, and two presses across the wrap.
func TestWakeGuardKeepsWrap(t *testing.T) {
	run(t, &Tracker{}, []step{{Link, b(1, 15, false), 0, nil}, {Advert, b(1, 0, false), 5000, []Action{NextView}}})
	run(t, &Tracker{}, []step{
		{Link, b(1, 14, false), 0, nil},
		{Advert, b(1, 0, true), 5000, []Action{NextView, NextView}},
	})
}
