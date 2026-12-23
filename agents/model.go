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
	Note  string // a lead row: its subagent count, when fit cut the "N subagents" row of an urgent lead

	subs []Agent // a lead row: a row agent for each listed running subagent, oldest first (see fit)
	subN int     // a lead row: its running subagents, with the ones tuios does not list
}

// Model is everything the board painter needs.
type Model struct {
	Working, Active int       // "N of M agents working": Working = WORKING, Active = all not idle
	Waiting         int       // needs_input agents, focused or not
	Counts          [3]int    // index NeedsYou, Done, Working
	Rows            []Row     // in draw order
	Overlay         *Agent    // the needs_input agent to show, nil for none
	MoreNeedYou     int       // the other agents in Counts[NeedsYou] when there is an overlay: the line matches the tile
	Last            *Agent    // the agent with the newest known StateAt, nil when there is none
	NextHold        time.Time // the earliest time a held agent passes Hold; zero when no agent waits for it
	Page            int       // the board page to show, 0 for page 1; the painter wraps it round (see Page)

	dup map[string]int // how many agents use each label
}

// less orders agents for the board: by [word], then needs_input before other urgent states, then the oldest
// known StateAt first (an unknown time last), then by window.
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

// tree is a lead pane and its child panes.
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

// rowOf gives the row of a pane. A lead row keeps its subagents for fit. A working child pane row shows their
// count as its state word; an urgent child pane keeps its word. So a subagent shows only under its own pane.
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
	}
	return r
}

// count gives "1 noun" or "N nouns".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// Build sorts the agents into rows and counts them.
func Build(list []Agent, now time.Time) Model {
	var m Model
	// Step 1: put each agent in a tree. An agent whose root window is in the list is a child pane.
	present := map[string]bool{}
	roots := map[string]*Ref{} // the last entry of a window wins, as in the list scan before
	for _, a := range list {
		present[a.Window] = true
		roots[a.Window] = a.Root
	}
	memo := map[string]string{}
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
			t = byLead[rootOf(roots, memo, len(list), a.Root.Window)]
		}
		if t == nil { // root cycle: show as a lead
			trees = append(trees, &tree{lead: a})
			continue
		}
		t.children = append(t.children, a)
	}
	// Step 2: sort the children in each tree, and the trees by their most urgent member. Then make the rows.
	for _, t := range trees {
		sort.SliceStable(t.children, func(i, j int) bool { return less(t.children[i], t.children[j]) })
	}
	sort.SliceStable(trees, func(i, j int) bool { return less(trees[i].best(), trees[j].best()) })
	for _, t := range trees {
		m.Rows = append(m.Rows, rowOf(t.lead, false))
		var idle []Row // every child pane gets a row, the idle ones last; fit folds them when they do not fit
		for _, c := range t.children {
			if r := rowOf(c, true); r.Word == Idle {
				idle = append(idle, r)
			} else {
				m.Rows = append(m.Rows, r)
			}
		}
		m.Rows = append(m.Rows, idle...)
	}

	// Step 3: count the agents and pick the overlay agent, Last and NextHold.
	m.dup = map[string]int{}
	var unknown *Agent // an eligible needs_input agent with no time, used only when no known one passes
	for i := range list {
		a := &list[i]
		m.dup[a.label()]++
		if w := word(*a); w != Idle {
			m.Active++
			if w < Unknown {
				m.Counts[w]++
			}
		}
		if a.State == "needs_input" {
			m.Waiting++
		}
		waits, held := needsInput(*a, now)
		if waits && !held {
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
	if m.Overlay != nil {
		m.MoreNeedYou = m.Counts[NeedsYou] - 1 // the same count as the tile, so the line changes only with the tile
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

// fitTree is a lead and its child panes, with the rows fit gives each part.
type fitTree struct {
	lead        Row
	busy, idle  []Row // child panes that are not idle, and idle child panes
	k, kb, keep int   // rows for the subagents, the busy child panes and the idle child panes
	cut         bool  // the tree is off the board
}

// rows gives the board rows of t.
func (t *fitTree) rows() int { return 1 + t.k + t.kb + t.keep }

// Page gives the rows and the "N more agents" count of board page k (0 is page 1, k wraps round) and the page
// count. A page exists only when fit cuts whole trees at the end: page k+1 is fit on the trees that page k cut,
// with the same slots. Idle child panes that a page folds or drops stay off: their lead is on that page.
func Page(rows []Row, slots, k int) (shown []Row, more, pages int) {
	type page struct {
		shown []Row
		more  int
	}
	var all []page
	for {
		s, m, cut := fit(rows, slots)
		all = append(all, page{s, m})
		if len(cut) == 0 || len(cut) == len(rows) { // all fit, or no room for one tree: no next page
			break
		}
		rows = cut
	}
	p := all[k%len(all)]
	return p.shown, p.more, len(all)
}

// fit picks the rows to draw in slots, the most detail that fits, by the five rules of "Most detail that fits" in
// docs/superpowers/specs/2026-12-07-stillboard-design.md. It gives the rows, the panes off the board (for "N more
// agents" in the last slot) and the rows of the trees that it cut at the end.
func fit(rows []Row, slots int) (shown []Row, more int, cut []Row) {
	if slots < 1 {
		return nil, 0, nil
	}
	// Step 1: group the rows into trees.
	var ts []*fitTree
	for _, r := range rows {
		switch {
		case !r.Child || len(ts) == 0:
			t := &fitTree{lead: r, k: len(r.subs)}
			if r.subN > len(r.subs) {
				t.k++ // the "N more subagents" row
			}
			ts = append(ts, t)
		case r.Word == Idle:
			ts[len(ts)-1].idle = append(ts[len(ts)-1].idle, r)
		default:
			ts[len(ts)-1].busy = append(ts[len(ts)-1].busy, r)
		}
	}
	// Step 2: start with every row, then shrink the trees by the fit rules 1 to 4, the largest first.
	total := 0
	for _, t := range ts {
		t.kb, t.keep = len(t.busy), len(t.idle)
		total += t.rows()
	}
	limit := func() int { // a pane off the board needs the last slot for "N more agents"
		if more > 0 {
			return slots - 1
		}
		return slots
	}
	// shrink calls lower on the tree with the largest size that ok allows (ties: more subagents), until the rows fit.
	shrink := func(size func(*fitTree) int, ok func(*fitTree) bool, lower func(*fitTree)) {
		for total > limit() {
			var b *fitTree
			for _, t := range ts {
				if !t.cut && ok(t) && (b == nil || size(t) > size(b) || size(t) == size(b) && t.lead.subN > b.lead.subN) {
					b = t
				}
			}
			if b == nil {
				return
			}
			n := b.rows()
			lower(b)
			total -= n - b.rows()
		}
	}
	keep := func(t *fitTree) int { return t.keep }
	subRows := func(t *fitTree) int { return t.k }
	// Step 2.1: rule 1: the idle child panes of a lead fold into one row "N idle panes".
	shrink(keep, func(t *fitTree) bool { return t.keep > 1 }, func(t *fitTree) { t.keep = 1 })
	// Step 2.2: rule 2: a group of subagent rows gets smaller: some rows and "N more subagents", then "N subagents".
	shrink(subRows, func(t *fitTree) bool { return t.k > 1 }, func(t *fitTree) { t.k-- })
	// Step 2.3: rule 3: a working lead takes the subagent count as its state word.
	shrink(subRows, func(t *fitTree) bool { return t.k == 1 && t.lead.Word == Working }, func(t *fitTree) { t.k = 0 })
	// Step 2.4: rule 4: idle child panes go off the board.
	shrink(keep, func(t *fitTree) bool { return t.keep > 0 }, func(t *fitTree) { more += len(t.idle); t.keep = 0 })
	// Step 3: rule 5: an idle tree at the end goes; else an urgent subagent row, a pane fold, then the last tree.
	for total > limit() {
		var last, urgent, panes *fitTree
		for _, t := range ts {
			if t.cut {
				continue
			}
			last = t
			if t.k > 0 {
				urgent = t
			}
			if t.kb > 1 && (panes == nil || t.kb > panes.kb) {
				panes = t
			}
		}
		if last.lead.Word != Idle || len(last.busy) > 0 { // running work at the end: make room above it first
			if urgent != nil { // the subagent row of the lowest urgent lead goes; the lead keeps the count in Row.Note
				total -= urgent.k
				urgent.k = 0
				continue
			}
			if panes != nil { // the largest group of busy child panes folds one more row
				panes.kb--
				total--
				continue
			}
		}
		total -= last.rows()
		more += 1 + len(last.busy) // rule 4 counted its idle panes
		last.cut = true
	}
	// Step 4: make the rows of the trees that stay, with the fold rows.
	for _, t := range ts {
		if t.cut {
			cut = append(append(append(cut, t.lead), t.busy...), t.idle...)
			continue
		}
		shown = append(shown, t.lead.withSubs(t.k)...)
		if t.kb == len(t.busy) {
			shown = append(shown, t.busy...)
		} else {
			d := t.kb - 1 // child pane rows before the fold row
			name := count(len(t.busy)-d, "pane")
			if d > 0 {
				name = count(len(t.busy)-d, "more pane")
			}
			shown = append(append(shown, t.busy[:d]...), foldRow(t.busy[d:], name))
		}
		switch t.keep {
		case len(t.idle):
			shown = append(shown, t.idle...)
		case 1:
			shown = append(shown, foldRow(t.idle, count(len(t.idle), "idle pane")))
		}
	}
	return shown, more, cut
}

// foldRow is one row for child panes: the name, and the word and age of the first, the most urgent.
func foldRow(rows []Row, name string) Row {
	f := rows[0]
	a := Agent{Window: f.Agent.Window + "/fold", Name: name, StateAt: f.Agent.StateAt, Root: f.Agent.Root, Sub: true}
	return Row{Agent: a, Word: f.Word, State: f.Word.String(), Child: true}
}

// withSubs gives r and k rows for its subagents: a row each, or some rows and "N more subagents", or with k 1
// one row "N subagents". With k 0, the count is the state word of a working row; a row with an urgent word keeps it.
func (r Row) withSubs(k int) []Row {
	if r.subN == 0 {
		return []Row{r}
	}
	// Step 1: no subagent row: the count goes in the state word or the note.
	if k == 0 {
		if r.Word == Working {
			r.State = count(r.subN, "subagent")
		} else {
			r.Note = count(r.subN, "subagent")
		}
		return []Row{r}
	}
	// Step 2: a row for each subagent with a description, then one count row for the rest.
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

// rootOf follows Root links from a window to the top lead, at most n steps (a cycle). memo keeps the top lead of
// each window on the way, so a long chain costs linear time, not cubic.
func rootOf(roots map[string]*Ref, memo map[string]string, n int, win string) string {
	var path []string
	for range n {
		if top, ok := memo[win]; ok {
			win = top
			break
		}
		next := roots[win]
		if next == nil || next.Window == win {
			break
		}
		path = append(path, win)
		win = next.Window
	}
	for _, p := range path {
		memo[p] = win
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
		return Mask(a.Name)
	case a.Folder() != "":
		return a.Folder()
	}
	return a.ShortID()
}

// needsInput says if an agent counts for the overlay (needs_input, not focused, no question of a quiet pane) and if it is
// held (a known time less than Hold old, and not in the future). Both Build rules use it, so they cannot drift.
func needsInput(a Agent, now time.Time) (waits, held bool) {
	waits = a.State == "needs_input" && !a.Focused && !(a.Quiet && a.BlockedBy == "question")
	age := now.UnixNano() - a.StateAt // a start in the future (the clock stepped back) counts as passed
	return waits, waits && a.StateAt != 0 && age >= 0 && age < int64(Hold)
}
