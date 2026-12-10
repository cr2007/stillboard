// Package buttons turns the button byte of the display adverts into actions.
package buttons

import (
	"slices"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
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
// sources, once. Tracker gives one action per press for a step of up to [maxStep] presses, and a debounce per
// button between reports, because the firmware counts each edge, also a bounce.
type Tracker struct {
	Index    int           // the button byte: binary_inputs[].button_data_byte_index (0 when the config has none)
	Map      Map           // nil: DefaultMap
	Debounce time.Duration // 0: the package Debounce

	presses *advert.PressTracker // for index
	index   int
	based   bool              // the first ReadMSD gave the baseline
	acted   map[int]time.Time // the last accepted press of each button id
}

// Feed gives the actions of one report: one at most, also when the count shows more than one press.
func (t *Tracker) Feed(r Report) []Action {
	// Step 1: find the press. A new button byte starts a new baseline.
	if t.presses == nil || t.index != t.Index {
		t.presses, t.index, t.acted, t.based = advert.NewPressTracker(t.Index), t.Index, map[int]time.Time{}, false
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
	ps := t.presses.Feed(r.Advert)
	if len(ps) == 0 {
		return nil
	}
	// Step 2: map the press to its action and drop a bounce.
	m, gap := t.Map, t.Debounce
	if m == nil {
		m = DefaultMap()
	}
	if gap == 0 {
		gap = Debounce
	}
	id, n := ps[0].ButtonID, ps[0].Count // one button byte: one button
	if n > 8 {
		return nil // 9 to 15 on in 4 bits is 7 to 1 back: an older byte, not new presses
	}
	a, ok := m[id]
	if at, seen := t.acted[id]; !ok || seen && r.At.Sub(at) < gap {
		return nil
	}
	t.acted[id] = r.At
	if n < 2 || n > maxStep {
		n = 1 // a step of 5 to 8 comes from an old advert
	}
	return slices.Repeat([]Action{a}, n)
}

// maxStep is the largest press-count step that counts as that many presses: presses during one send (about 10 s)
// give a step of 2 to 4. A step of 5 to 8 comes from an advert 5 or more publishes old (docs/spec/loop.md); it gives
// one action. A step of 9 to 15 is a step back, so it gives none.
const maxStep = 4
