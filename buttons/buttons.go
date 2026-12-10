// Package buttons turns the button byte of the display adverts into actions.
package buttons

import (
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
// sources, once. Tracker adds one action per report and a debounce per button, because the firmware counts each
// edge, also a bounce.
type Tracker struct {
	Index    int           // the button byte: binary_inputs[].button_data_byte_index (0 when the config has none)
	Map      Map           // nil: DefaultMap
	Debounce time.Duration // 0: the package Debounce

	presses *advert.PressTracker // for index
	index   int
	acted   map[int]time.Time // the last accepted press of each button id
}

// Feed gives the actions of one report: one at most, also when the count shows more than one press.
func (t *Tracker) Feed(r Report) []Action {
	// Step 1: find the press. A new button byte starts a new baseline.
	if t.presses == nil || t.index != t.Index {
		t.presses, t.index, t.acted = advert.NewPressTracker(t.Index), t.Index, map[int]time.Time{}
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
	id := ps[0].ButtonID // one button byte: one press
	a, ok := m[id]
	if at, seen := t.acted[id]; !ok || seen && r.At.Sub(at) < gap {
		return nil
	}
	t.acted[id] = r.At
	return []Action{a}
}
