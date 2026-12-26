// Package buttons turns the button byte of the display adverts into actions.
package buttons

import (
	"slices"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
	"github.com/cr2007/go-opendisplay/config"
)

// Action is what a press does.
type Action int

// The actions of the buttons.
const (
	PrevView Action = iota + 1 // show the view before this one
	NextView                   // show the next view
	Green                      // the green button: focus a pane that needs the person, else the next page
)

// Map gives the action of each button id.
type Map map[int]Action

// DefaultMap is the mapping of the person. Seen from the front, left to right: first white (id 2), second
// white (id 1), green (id 0). Another panel changes it here.
func DefaultMap() Map { return Map{2: PrevView, 1: NextView, 0: Green} }

// Debounce is the least time between two real presses of one button. The live test saw a bounce
// 189 ms after a press.
const Debounce = 300 * time.Millisecond

// Source says where a report came from.
type Source int

// The sources of a report.
const (
	Advert Source = iota // a scan report
	Link                 // ReadMSD over an open link
)

// Report is one reading of the advert data.
type Report struct {
	Source Source
	Advert advert.Advertisement // from advert.Parse
	At     time.Time
}

// Tracker turns reports into actions. [advert.PressTracker] finds the presses from the press count of each
// button: it takes the baseline, drops stale reports, and counts a press that shows in many reports, or in both
// sources, once. With Inputs it reads every button byte of the config ([advert.PressTrackerFor]). Tracker gives one
// action per press for a step of up to [maxStep] presses, and a debounce per button between reports, because the
// firmware counts each edge, also a bounce. A deep sleep of the panel starts the counts again, which the tracker
// reads as a new baseline.
type Tracker struct {
	Inputs []config.BinaryInputs // the binary inputs of the device config; nil: one button byte, at index 0

	presses *advert.PressTracker // for inputs
	inputs  []config.BinaryInputs
	based   bool                 // the first ReadMSD gave the baseline
	acted   map[[2]int]time.Time // the last accepted press of each button: byte index and id
}

// Feed gives the actions of one report: for each button byte, one action per press of a step of up to [maxStep].
func (t *Tracker) Feed(r Report) []Action {
	// Step 1: find the press. A new button byte starts a new baseline.
	if t.presses == nil || !slices.Equal(t.inputs, t.Inputs) {
		if t.Inputs != nil {
			t.presses = advert.PressTrackerFor(t.Inputs)
		} else {
			t.presses = advert.NewPressTracker(0)
		}
		t.inputs, t.acted, t.based = slices.Clone(t.Inputs), map[[2]int]time.Time{}, false
	}
	// The baseline comes from the first ReadMSD: BlueZ replays a cached advert of any age at a scan start and after
	// each disconnect, so an advert before it can hold a press from before the start (spec/tla rule pt2mr).
	if !t.based {
		if r.Source != Link {
			return nil
		}
		t.presses.Feed(r.Advert) // the library takes a report that comes twice as the baseline
		t.presses.Feed(r.Advert)
		t.based = true
		return nil
	}
	// Step 2: map each press to its action and drop a bounce.
	m := DefaultMap()
	var out []Action
	for _, p := range t.presses.Feed(r.Advert) { // one press per button byte: the byte holds the last-changed button
		n, key := p.Count, [2]int{p.ByteIndex, p.ButtonID}
		e := advert.DecodeButtonEvent(r.Advert.DynamicData[p.ByteIndex], p.ByteIndex)
		// A wake starts the counts again at 0, so its first press is 1 also when the scan saw no zero byte.
		restarted := e.PressCount == 1
		older := n > 8 && !restarted // 9 to 15 on in 4 bits is 7 to 1 back: an older byte
		// The release of a button held through a boot has count 0. A step of up to maxStep is real presses across a wrap.
		heldRelease := e.PressCount == 0 && !e.Pressed && n > maxStep
		if older || heldRelease {
			continue
		}
		a, ok := m[p.ButtonID]
		at, seen := t.acted[key]
		bounce := seen && r.At.Sub(at) < Debounce
		if !ok || bounce {
			continue
		}
		t.acted[key] = r.At
		if n < 2 || n > maxStep {
			n = 1 // a step of 5 to 8 comes from an old advert
		}
		out = append(out, slices.Repeat([]Action{a}, n)...)
	}
	return out
}

// maxStep is the largest press-count step that counts as that many presses: presses during one send (about 10 s)
// give a step of 2 to 4. A step of 5 to 8 comes from an advert 5 or more publishes old (docs/spec/loop.md); it gives
// one action. A step of 9 to 15 is a step back, so it gives none, except to count 1: the first press after a wake.
const maxStep = 4
