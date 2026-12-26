package buttons

import "github.com/cr2007/stillboard/agents"

// GreenTarget gives the pane that the green button focuses, and true: the [agents.Model.Overlay] pane unless it is
// last (a window id), else the next pane after last in board order that needs the person, wrapping round (the first
// when last is not listed). It gives false when no other pane needs the person: the button shows the next page.
func GreenTarget(m agents.Model, last string) (agents.Agent, bool) {
	// The overlay pane is never focused. A second press before the focus event goes on round the board.
	if o := m.Overlay; o != nil && o.Window != last {
		return *o, true
	}
	// Real panes in NEEDS YOU that are not limit_reached need the person. The search starts after last and wraps round.
	var c []agents.Agent
	for _, r := range m.Rows {
		needsPerson := r.Word == agents.NeedsYou && !r.Agent.Sub && r.Agent.State != "limit_reached"
		if needsPerson {
			c = append(c, r.Agent)
		}
	}
	start := 0
	for i, a := range c {
		if a.Window == last {
			start = i + 1
		}
	}
	for i := range c { // the focused pane stays in c, so last keeps its place in the rotation
		if a := c[(start+i)%len(c)]; !a.Focused {
			return a, true
		}
	}
	return agents.Agent{}, false
}
