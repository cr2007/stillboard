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

// Tracker turns reports into actions. The press count of each button is the state, so a press that shows
// in many reports, or in both sources, gives one action.
type Tracker struct {
	Index    int           // the button byte: binary_inputs[].button_data_byte_index (0 when the config has none)
	Map      Map           // nil: DefaultMap
	Debounce time.Duration // 0: the package Debounce

	started bool
	count   map[int]int       // the last press count seen for each button id
	acted   map[int]time.Time // the last accepted press of each button id
}

// Feed gives the actions of one report.
func (t *Tracker) Feed(r Report) []Action {
	// Step 1: read the button byte, and set the baseline after a start or a restart.
	e, ok := r.Advert.ButtonEvent(t.Index)
	if !ok {
		return nil
	}
	if e.Raw == 0 { // the display restarted: new baseline
		t.started = true
		t.count, t.acted = map[int]int{}, map[int]time.Time{}
		return nil
	}
	id, n := e.ButtonID, e.PressCount
	if !t.started { // the first report after the start: baseline, no action
		t.started = true
		t.count, t.acted = map[int]int{id: n}, map[int]time.Time{}
		return nil
	}
	// Step 2: find a new press from the change of the press count.
	if old, seen := t.count[id]; !seen { // the first report of a button: its count can be from before the start
		t.count[id] = n
		if !e.Pressed {
			return nil
		}
	} else if d := (n - old) & 15; d == 0 || d > 8 { // same press or release; d > 8 is an older byte (shortcut: 16 counts cannot tell)
		return nil
	}
	// Step 3: map the button to its action and drop a bounce.
	t.count[id] = n
	m, gap := t.Map, t.Debounce
	if m == nil {
		m = DefaultMap()
	}
	if gap == 0 {
		gap = Debounce
	}
	a, ok := m[id]
	if at, seen := t.acted[id]; !ok || seen && r.At.Sub(at) < gap {
		return nil
	}
	t.acted[id] = r.At
	return []Action{a}
}
