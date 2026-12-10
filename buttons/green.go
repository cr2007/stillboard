package buttons

import "github.com/cr2007/stillboard/agents"

// GreenTarget picks what the green button does. When a pane needs the person, it gives that pane and
// true: the pane of the NEEDS YOU overlay, which names the button; else the pane after last (a window id)
// in board order, wrapping round, or the first when last is not in the list. Panes that need the person:
// urgent rows that are real panes and not limit_reached. A pane that has the focus already is skipped, so
// a press always moves the focus. When no other pane needs the person, it gives false: show the next page.
func GreenTarget(m agents.Model, last string) (agents.Agent, bool) {
	// The overlay pane is never focused. A second press before the focus event goes on round the board.
	if o := m.Overlay; o != nil && o.Window != last {
		return *o, true
	}
	var c []agents.Agent
	for _, r := range m.Rows {
		if r.Word == agents.NeedsYou && !r.Agent.Sub && r.Agent.State != "limit_reached" {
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
