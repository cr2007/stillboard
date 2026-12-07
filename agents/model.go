package agents

import (
	"sort"
	"time"
)

// Hold is how long an agent must wait before it can fill the overlay.
const Hold = 20 * time.Second

// Row is one line of the board.
type Row struct {
	Agent Agent
	Word  Word
	Child bool // drawn under its lead with a tree line
	More  int  // collapsed row: the number of other children it stands for
}

// Model is everything the board painter needs.
type Model struct {
	Working, Active int    // "N of M agents working": Working = WORKING, Active = all not idle
	Counts          [4]int // index NeedsYou, Blocked, Done, Working
	Rows            []Row  // in draw order
	Overlay         *Agent // the needs_input agent to show, nil for none
	MoreNeedYou     int    // other agents that pass the overlay rule
	Last            *Agent // the agent with the newest StateAt, nil when the list is empty
}

func less(a, b Agent) bool {
	if wa, wb := WordOf(a), WordOf(b); wa != wb {
		return wa < wb
	}
	if a.StateAt != b.StateAt {
		return a.StateAt < b.StateAt
	}
	return a.Window < b.Window
}

type tree struct {
	lead     Agent
	children []Agent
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
			trees = append(trees, t)
			continue
		}
		t.children = append(t.children, a)
	}
	for _, t := range trees {
		sort.SliceStable(t.children, func(i, j int) bool { return less(t.children[i], t.children[j]) })
	}
	sort.SliceStable(trees, func(i, j int) bool { return less(trees[i].best(), trees[j].best()) })
	for _, t := range trees {
		m.Rows = append(m.Rows, Row{Agent: t.lead, Word: WordOf(t.lead)})
		switch n := len(t.children); {
		case n >= 3:
			c := t.children[0]
			m.Rows = append(m.Rows, Row{Agent: c, Word: WordOf(c), Child: true, More: n - 1})
		default:
			for _, c := range t.children {
				m.Rows = append(m.Rows, Row{Agent: c, Word: WordOf(c), Child: true})
			}
		}
	}

	for i := range list {
		a := &list[i]
		if w := WordOf(*a); w != Idle {
			m.Active++
			m.Counts[w]++
		}
		if a.State == "needs_input" && !a.Focused && now.UnixNano()-a.StateAt >= int64(Hold) {
			if m.Overlay == nil {
				m.Overlay = a
			} else {
				m.MoreNeedYou++
				if a.StateAt < m.Overlay.StateAt {
					m.Overlay = a
				}
			}
		}
		if m.Last == nil || a.StateAt > m.Last.StateAt {
			m.Last = a
		}
	}
	m.Working = m.Counts[Working]
	return m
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
