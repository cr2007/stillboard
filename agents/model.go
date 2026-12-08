package agents

import (
	"sort"
	"strings"
	"time"
)

// Hold is how long an agent must wait before it can fill the overlay.
const Hold = 20 * time.Second

// Row is one line of the board.
type Row struct {
	Agent Agent
	Word  Word
	Child bool // drawn under its lead with a tree line
	More  int  // the "+N" of the row: the other children of a collapsed row, or subagents with no row
}

// Model is everything the board painter needs.
type Model struct {
	Working, Active int       // "N of M agents working": Working = WORKING, Active = all not idle
	Waiting         int       // needs_input agents, focused or not
	Counts          [3]int    // index NeedsYou, Done, Working
	Rows            []Row     // in draw order
	Overlay         *Agent    // the needs_input agent to show, nil for none
	MoreNeedYou     int       // other agents that pass the overlay rule
	Last            *Agent    // the agent with the newest known StateAt, nil when there is none
	NextHold        time.Time // the earliest time a held agent passes Hold; zero when no agent waits for it

	dup map[string]int // how many agents use each label
}

func less(a, b Agent) bool {
	wa, wb := WordOf(a), WordOf(b)
	if wa != wb {
		return wa < wb
	}
	if wa == NeedsYou {
		if na, nb := a.State == "needs_input", b.State == "needs_input"; na != nb {
			return na
		}
	}
	if (a.StateAt == 0) != (b.StateAt == 0) {
		return b.StateAt == 0
	}
	if a.StateAt != b.StateAt {
		return a.StateAt < b.StateAt
	}
	return a.Window < b.Window
}

type tree struct {
	lead     Agent
	children []Agent
	leadMore int // subagents of the lead with no row: "+N" after the lead name
	unlisted int // running subagents that tuios counts but does not list: "+N" on the last child row
}

// addSubs adds a child for each running subagent of a, a member of t.
func (t *tree) addSubs(a Agent) {
	switch s := subs(a); {
	case len(s) > 0:
		t.children = append(t.children, s...)
		t.unlisted += max(0, a.Subagents-len(s)) // tuios lists at most 16
	case a.Window == t.lead.Window:
		t.leadMore = a.Subagents
	}
}

// best is the most urgent member of the tree.
func (t tree) best() Agent {
	b := t.lead
	for _, c := range t.children {
		if less(c, b) {
			b = c
		}
	}
	return b
}

// Build sorts the agents into rows and counts them.
func Build(list []Agent, now time.Time) Model {
	var m Model
	present := map[string]bool{}
	for _, a := range list {
		present[a.Window] = true
	}
	var trees []*tree
	byLead := map[string]*tree{}
	var kids []Agent
	for _, a := range list {
		if a.Root != nil && a.Root.Window != a.Window && present[a.Root.Window] {
			kids = append(kids, a)
			continue
		}
		t := &tree{lead: a}
		t.addSubs(a)
		trees = append(trees, t)
		byLead[a.Window] = t
	}
	for _, a := range kids {
		t := byLead[a.Root.Window]
		if t == nil { // the root is itself a child: sit flat under its own root
			t = byLead[rootOf(list, a.Root.Window)]
		}
		if t == nil { // root cycle: show as a lead
			t = &tree{lead: a}
			t.addSubs(a)
			trees = append(trees, t)
			continue
		}
		t.children = append(t.children, a)
		t.addSubs(a)
	}
	for _, t := range trees {
		sort.SliceStable(t.children, func(i, j int) bool { return less(t.children[i], t.children[j]) })
	}
	sort.SliceStable(trees, func(i, j int) bool { return less(trees[i].best(), trees[j].best()) })
	for _, t := range trees {
		m.Rows = append(m.Rows, Row{Agent: t.lead, Word: WordOf(t.lead), More: t.leadMore})
		switch n := len(t.children); {
		case n >= 3:
			c := t.children[0]
			m.Rows = append(m.Rows, Row{Agent: c, Word: WordOf(c), Child: true, More: n - 1})
		default:
			for _, c := range t.children {
				m.Rows = append(m.Rows, Row{Agent: c, Word: WordOf(c), Child: true})
			}
		}
		m.Rows[len(m.Rows)-1].More += t.unlisted
	}

	m.dup = map[string]int{}
	var unknown *Agent // an eligible needs_input agent with no time, used only when no known one passes
	eligible := 0
	for i := range list {
		a := &list[i]
		m.dup[a.label()]++
		w := WordOf(*a)
		if w == Idle && a.Subagents > 0 { // a pane at rest while its subagents run is working
			w = Working
		}
		if w != Idle {
			m.Active++
			m.Counts[w]++
		}
		if a.State == "needs_input" {
			m.Waiting++
		}
		waits, held := needsInput(*a, now)
		if waits && !held {
			eligible++
			switch {
			case a.StateAt == 0:
				if unknown == nil || a.Window < unknown.Window {
					unknown = a
				}
			case m.Overlay == nil || a.StateAt < m.Overlay.StateAt:
				m.Overlay = a
			}
		}
		if held {
			if t := time.Unix(0, a.StateAt).Add(Hold); m.NextHold.IsZero() || t.Before(m.NextHold) {
				m.NextHold = t
			}
		}
		if a.StateAt != 0 && (m.Last == nil || a.StateAt > m.Last.StateAt) {
			m.Last = a
		}
	}
	if m.Overlay == nil {
		m.Overlay = unknown
	}
	if eligible > 0 {
		m.MoreNeedYou = eligible - 1
	}
	m.Working = m.Counts[Working]
	return m
}

// subs gives a child row agent for each running subagent of a. These agents are display only: Build does not
// count them, and they give no overlay and no Last.
func subs(a Agent) []Agent {
	var out []Agent
	for _, s := range a.SubagentList {
		if s.State != "running" {
			continue
		}
		name := Mask(s.Description)
		if strings.TrimSpace(name) == "" {
			name = "subagent"
		}
		out = append(out, Agent{Window: a.Window + "/" + s.ID, Name: name, State: "working", StateAt: s.StartedAt,
			Root: &Ref{Window: a.Window}, Sub: true})
	}
	return out
}

// rootOf follows Root links from a window to the top lead.
func rootOf(list []Agent, win string) string {
	for range list {
		var next *Ref
		for _, a := range list {
			if a.Window == win {
				next = a.Root
			}
		}
		if next == nil || next.Window == win {
			return win
		}
		win = next.Window
	}
	return win
}

// Label gives the name to show for an agent: the name, else the folder, else the short id.
// A label that more than one agent has gets the short id added.
func (m Model) Label(a Agent) string {
	l := a.label()
	if m.dup[l] > 1 {
		l += " " + a.ShortID()
	}
	return l
}

// label is the name, else the folder, else the short id.
func (a Agent) label() string {
	switch {
	case a.Name != "":
		return a.Name
	case a.Folder() != "":
		return a.Folder()
	}
	return a.ShortID()
}

// needsInput says if an agent counts for the overlay (needs_input, not focused) and if it is
// held (a known time less than Hold old). Both Build rules use it, so they cannot drift.
func needsInput(a Agent, now time.Time) (waits, held bool) {
	waits = a.State == "needs_input" && !a.Focused
	return waits, waits && a.StateAt != 0 && now.UnixNano()-a.StateAt < int64(Hold)
}
