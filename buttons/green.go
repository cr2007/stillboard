package buttons

import "github.com/cr2007/stillboard/agents"

// GreenTarget picks what the green button does. When a pane needs the person, it gives that pane and
// true: the pane after last (a window id) in board order, wrapping round; the first when last is not in
// the list. Panes that need the person: urgent rows that are real panes and not limit_reached. When no
// pane needs the person, it gives false: show the next page. A lone pane that has the focus already
// counts as none.
func GreenTarget(m agents.Model, last string) (agents.Agent, bool) {
	var c []agents.Agent
	for _, r := range m.Rows {
		if r.Word == agents.NeedsYou && !r.Agent.Sub && r.Agent.State != "limit_reached" {
			c = append(c, r.Agent)
		}
	}
	if len(c) == 0 || len(c) == 1 && c[0].Focused {
		return agents.Agent{}, false
	}
	next := 0
	for i, a := range c {
		if a.Window == last {
			next = (i + 1) % len(c)
		}
	}
	return c[next], true
}
