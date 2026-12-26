package board

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cr2007/go-opendisplay/screen"
)

// Class: text that does not fit its box (see docs/bug-classes.md).
// Rule: a cut text keeps a start (Fit) or a start and an end (fitMiddle) of the input, cut between clusters, with no
// space cluster next to the "...", and it fits in w px.

// spaceEdge reports whether the cluster at the end (end true) or the start of s is only white space.
func spaceEdge(s string, end bool) bool {
	b := bounds(s)
	if len(b) < 2 {
		return false
	}
	c := s[:b[1]]
	if end {
		c = s[b[len(b)-2]:]
	}
	return strings.TrimSpace(c) == ""
}

// fitCutOK checks one cut out of in: whole, empty, or kept parts of in around "..." with no space at the dots.
func fitCutOK(in, out string, middle bool) bool {
	if out == "" || out == in {
		return true
	}
	for i := strings.Index(out, "..."); i >= 0; {
		l, r := out[:i], out[i+3:]
		if strings.HasPrefix(in, l) && !spaceEdge(l, true) && (!middle && r == "" || middle && strings.HasSuffix(in, r) && !spaceEdge(r, false)) {
			return true
		}
		j := strings.Index(out[i+1:], "...")
		if j < 0 {
			break
		}
		i += 1 + j
	}
	return false
}

func FuzzFitCut(f *testing.F) {
	st := screen.LabelBase
	f.Add("ab    cdefgh", textWidth(st, "ab    ...")) // 535c81e: Fit gave "ab ..."
	f.Add("    cdefgh", textWidth(st, "    ..."))
	for w := 40; w < 300; w += 7 { // c647d6b: fitMiddle gave a space next to the dots
		f.Add("/work/app/src routes/settings/members dir/page.tsx", w)
	}
	f.Add("\x9b00000000ݛ0000000,   ́", 28) // 2cf3795: a space with a mark is not a space cluster
	f.Add("a 　　bcdefghijklmnopqrstuvwxyz", 60)
	for _, s := range fitSeeds {
		f.Add(s, 30)
	}
	f.Fuzz(func(t *testing.T, s string, w int) {
		w = (w%601 + 601) % 601
		in := clean(s)
		check := func(name string, st screen.Style, out string, middle bool) {
			fits := textWidth(st, out) <= w
			wholeClusters := utf8.ValidString(out) && cutAtClusters(in, out)
			if !fits || !wholeClusters || !fitCutOK(in, out, middle) {
				t.Errorf("%s(%q, %d) = %q", name, s, w, out)
			}
		}
		for _, st := range []screen.Style{screen.LabelBase, bold21, valueSmall} {
			check("Fit", st, Fit(st, s, w), false)
			check("fitMiddle", st, fitMiddle(st, s, w), true)
		}
	})
}
