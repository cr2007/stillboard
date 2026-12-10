package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
)

// Kinds of a change in one dynamic byte of the advert.
const (
	start   = "start"   // the first report: no action
	press   = "press"   // a new press count or a new button: one action
	release = "release" // the same button and count, the press bit went off: no action
	down    = "down"    // the same button and count, the press bit went on: not expected from the firmware
	reset   = "reset"   // the byte went to 0, as after a restart of the display: no action
)

// bounceGap marks a press this soon after the last press of the same button. The firmware has no
// debounce for digital buttons: each edge counts.
const bounceGap = 300 * time.Millisecond

// change is one changed dynamic byte, decoded as button data.
type change struct {
	advert.ButtonEvent
	Kind   string
	Bounce time.Duration // a press under bounceGap after the last press of this button at this byte; else 0
}

// String gives c as one line of the printout.
func (c change) String() string {
	state := "up"
	if c.Pressed {
		state = "down"
	}
	s := fmt.Sprintf("byte %2d  button %d  count %2d  %-4s  %s", c.ByteIndex, c.ButtonID, c.PressCount, state, c.Kind)
	if c.Bounce > 0 {
		s += fmt.Sprintf(" (bounce: %d ms after the last press)", c.Bounce.Milliseconds())
	}
	return s
}

// shown says whether to print c: a start of a zero byte tells nothing.
func shown(c change) bool { return c.Kind != start || c.Raw != 0 }

// tracker turns the dynamic bytes of a stream of adverts into changes. One press shows in many adverts
// (the firmware advertises every 20 to 30 ms for 3 s after a press): the byte joins them, because it holds
// the button id and the press count of that button.
type tracker struct {
	last  map[int]byte         // the last byte at each index
	press map[[2]int]time.Time // the last press of each button id at each index
}

// newTracker gives an empty tracker.
func newTracker() *tracker { return &tracker{last: map[int]byte{}, press: map[[2]int]time.Time{}} }

// feed gives the changes of a against the last feed. A legacy or unconfigured advert gives none.
func (t *tracker) feed(a advert.Advertisement, now time.Time) []change {
	var out []change
	for _, e := range a.ButtonEvents() {
		prev, seen := t.last[e.ByteIndex]
		t.last[e.ByteIndex] = e.Raw
		c := change{ButtonEvent: e}
		switch {
		case !seen:
			c.Kind = start
		case e.Raw == prev:
			continue
		case e.Raw == 0:
			c.Kind = reset
		case e.Raw&0x7f == prev&0x7f:
			c.Kind = release
			if e.Pressed {
				c.Kind = down
			}
		default:
			c.Kind = press
			k := [2]int{e.ByteIndex, e.ButtonID}
			if at, ok := t.press[k]; ok && now.Sub(at) < bounceGap {
				c.Bounce = now.Sub(at)
			}
			t.press[k] = now
		}
		out = append(out, c)
	}
	return out
}

// volts keeps the battery voltage of the last 5 publishes of the advert data. The firmware publishes
// every 60 s and on each button edge; each publish has its own loop counter.
type volts struct {
	mv   []int
	loop int
}

// add keeps the voltage of a when a is a new publish.
func (v *volts) add(a advert.Advertisement) {
	if len(v.mv) > 0 && a.LoopCounter == v.loop {
		return
	}
	v.loop = a.LoopCounter
	v.mv = append(v.mv, a.BatteryMV)
	if len(v.mv) > 5 {
		v.mv = v.mv[1:]
	}
}

// median gives the median voltage and the number of publishes it comes from.
func (v *volts) median() (mv, n int) {
	if len(v.mv) == 0 {
		return 0, 0
	}
	s := slices.Sorted(slices.Values(v.mv))
	return s[len(s)/2], len(s)
}
