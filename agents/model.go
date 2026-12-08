package agents

import (
	"fmt"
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
	State string // the state text when it is not StateWord: "working", or "N subagents"
	Child bool   // drawn under its lead with a tree line
	More  int    // the "+N" of the row: the other child panes of a folded row, or subagents with no row

	subs []Agent // a lead row: a row agent for each listed running subagent, oldest first (see Fit)
	subN int     // a lead row: its running subagents, with the ones tuios does not list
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
	wa, wb := word(a), word(b)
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
	children []Agent // child panes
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

// word is the board word of a pane: WordOf, but a quiet pane with running subagents is working.
func word(a Agent) Word {
	if w := WordOf(a); w != Idle || running(a) == 0 {
		return w
	}
	return Working
}

// running is the count of running subagents of a, with the ones tuios does not list (it lists at most 16).
func running(a Agent) int {
	n := 0
	for _, s := range a.SubagentList {
		if s.State == "running" {
			n++
		}
	}
	return max(a.Subagents, n)
}

// rowOf gives the row of a pane. A lead row keeps its subagents for Fit. A child pane row shows their count:
// as its state word when it is working, else as its "+N". So a subagent shows only under the pane that owns it.
func rowOf(a Agent, child bool) Row {
	r := Row{Agent: a, Word: word(a), Child: child}
	n := running(a)
	if n == 0 {
		return r
	}
	s := subs(a)
	if WordOf(a) == Idle {
		r.State = "working"
		if len(s) > 0 {
			r.Agent.StateAt = s[0].StateAt // the row age: the time since its first subagent started
		}
	}
	switch {
	case !child:
		r.subs, r.subN = s, n
	case r.Word == Working:
		r.State = count(n, "subagent")
	default:
		r.More = n
	}
	return r
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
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
			trees = append(trees, &tree{lead: a})
			continue
		}
		t.children = append(t.children, a)
	}
	for _, t := range trees {
		sort.SliceStable(t.children, func(i, j int) bool { return less(t.children[i], t.children[j]) })
	}
	sort.SliceStable(trees, func(i, j int) bool { return less(trees[i].best(), trees[j].best()) })
	for _, t := range trees {
		m.Rows = append(m.Rows, rowOf(t.lead, false))
		switch n := len(t.children); {
		case n >= 3: // the "+N" counts the other child panes only
			c := rowOf(t.children[0], true)
			c.More = n - 1
			m.Rows = append(m.Rows, c)
		default:
			for _, c := range t.children {
				m.Rows = append(m.Rows, rowOf(c, true))
			}
		}
	}

	m.dup = map[string]int{}
	var unknown *Agent // an eligible needs_input agent with no time, used only when no known one passes
	eligible := 0
	for i := range list {
		a := &list[i]
		m.dup[a.label()]++
		if w := word(*a); w != Idle {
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

// subs gives a child row agent for each running subagent of a, oldest first. These agents are display only:
// Build does not count them, and they give no overlay and no Last.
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
	sort.SliceStable(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

// Fit picks the rows to draw in slots. Each listed running subagent of a lead gets a row under it while the
// rows fit. When they do not fit, the largest group gets smaller first: some rows and a last row "N more
// subagents", then one row "N subagents", then no row and the count on the lead row. Only then do panes go:
// the last slot says "+N more".
func Fit(rows []Row, slots int) (shown []Row, more int) {
	k := make([]int, len(rows)) // subagent rows of each lead
	total := len(rows)
	for i, r := range rows {
		k[i] = len(r.subs)
		if r.subN > len(r.subs) {
			k[i]++ // the "N more subagents" row
		}
		total += k[i]
	}
	for ; total > slots; total-- {
		big := -1
		for i, r := range rows {
			if k[i] > 0 && (big < 0 || k[i] > k[big] || k[i] == k[big] && r.subN > rows[big].subN) {
				big = i
			}
		}
		if big < 0 {
			break
		}
		k[big]--
	}
	for i, r := range rows {
		shown = append(shown, r.withSubs(k[i])...)
	}
	if len(shown) <= slots {
		return shown, 0
	}
	if slots < 1 {
		return nil, 0
	}
	for _, r := range shown[slots-1:] {
		more += 1 + r.More
	}
	return shown[:slots-1], more
}

// withSubs gives r and k rows for its subagents: a row each, or some rows and "N more subagents", or with k 1
// one row "N subagents". With k 0, the count is the state word of a working row, else its "+N".
func (r Row) withSubs(k int) []Row {
	if r.subN == 0 {
		return []Row{r}
	}
	if k == 0 {
		if r.Word == Working {
			r.State = count(r.subN, "subagent")
		} else {
			r.More = r.subN
		}
		return []Row{r}
	}
	out := []Row{r}
	d := k - 1 // subagent rows with a description
	if k == len(r.subs) && k == r.subN {
		d = k
	}
	for _, a := range r.subs[:d] {
		out = append(out, Row{Agent: a, Word: Working, Child: true})
	}
	if d < k {
		name := count(r.subN-d, "subagent")
		if d > 0 {
			name = count(r.subN-d, "more subagent")
		}
		var at int64 // the oldest subagent of the row; unknown when tuios does not list one
		if d < len(r.subs) {
			at = r.subs[d].StateAt
		}
		out = append(out, Row{Agent: Agent{Window: r.Agent.Window + "/more", Name: name, State: "working", StateAt: at,
			Root: &Ref{Window: r.Agent.Window}, Sub: true}, Word: Working, Child: true})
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
