// Package alert holds the chirp rules of the spec, section "Alerts".
package alert

import (
	"time"

	"github.com/cr2007/stillboard/agents"
)

// Rule is the chirp setting: alerts.chirp and alerts.gap_min.
type Rule struct {
	On  bool
	Gap time.Duration
}

// Chirps remembers the overlay agents it decided for and the time of the last chirp.
type Chirps struct {
	last time.Time
	seen map[string]int64 // window to StateAt; one small entry per window, not pruned
}

// Decide says whether to chirp for the overlay agent of a new frame.
// An agent is new when its StateAt differs from the one seen. Every new agent
// is recorded, also when the answer is false. A chirp that the gap blocks is dropped.
func (c *Chirps) Decide(r Rule, overlay *agents.Agent, now time.Time) bool {
	// An unknown-start entry lives only while its window stays the overlay.
	for w, at := range c.seen {
		if at == 0 && (overlay == nil || w != overlay.Window) {
			delete(c.seen, w)
		}
	}
	if overlay == nil {
		return false
	}
	prev, ok := c.seen[overlay.Window]
	if ok && prev == overlay.StateAt {
		return false
	}
	if ok && prev == 0 {
		c.seen[overlay.Window] = overlay.StateAt // the same wait, now with a known start
		return false
	}
	if c.seen == nil {
		c.seen = map[string]int64{}
	}
	c.seen[overlay.Window] = overlay.StateAt
	if !r.On || (!c.last.IsZero() && now.Sub(c.last) < r.Gap) {
		return false
	}
	c.last = now
	return true
}
