package board

import (
	"slices"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/text/unicode/bidi"
	"golang.org/x/text/unicode/norm"
)

// Class: right-to-left text that shows wrong (see docs/bug-classes.md).
// Rule: shape only reorders the runes and swaps a letter for a presentation form of it: the text stays the same under
// NFKD, a letter that does not join keeps its form, and a number keeps its digits and separators in reading order.

// shapeRunes gives the runes of s after NFKD, sorted, with a bracket as its opening form: a right-to-left run mirrors brackets.
// NFKD, not NFKC: a reorder can put a mark next to a new letter, and NFKC would then compose them.
func shapeRunes(s string) []rune {
	rs := []rune(norm.NFKD.String(s))
	for i, r := range rs {
		if p, _ := bidi.LookupRune(r); p.IsBracket() && !p.IsOpeningBracket() {
			rs[i] = []rune(bidi.ReverseString(string(r)))[0]
		}
	}
	slices.Sort(rs)
	return rs
}

// presentation reports whether r is in an Arabic presentation forms block.
func presentation(r rune) bool { return r >= 0xFB50 && r <= 0xFDFF || r >= 0xFE70 && r <= 0xFEFF }

func FuzzShape(f *testing.F) {
	f.Add("ماء", "1")            // 59529ba: hamza does not join
	f.Add("agent علي", "1.5")    // 4b30725: the separator stays inside the number
	f.Add("agent علي", "10:30")  // 4b30725
	f.Add("سلام (1,000)", "1/2") // brackets mirror in a right-to-left run
	f.Add("لا إله", "3")         // the lam-alef ligature
	f.Fuzz(func(t *testing.T, s, digits string) {
		s = strings.ToValidUTF8(s, "")
		out := shape(s)
		if !slices.Equal(shapeRunes(out), shapeRunes(s)) {
			t.Fatalf("shape(%q) = %q: other characters", s, out)
		}
		for _, r := range out {
			if b := []rune(norm.NFKC.String(string(r))); presentation(r) && !strings.ContainsRune(s, r) && len(b) == 1 && joinType(b[0]) == 'U' {
				t.Fatalf("shape(%q) = %q: %U does not join but got the form %U", s, out, b[0], r)
			}
		}
		// a number: digits with one separator between two digits
		var n []rune
		for _, r := range digits {
			if r >= '0' && r <= '9' || len(n) > 0 && n[len(n)-1] >= '0' && n[len(n)-1] <= '9' && strings.ContainsRune(".,:/", r) {
				n = append(n, r)
			}
		}
		num := strings.TrimRight(string(n), ".,:/")
		if num == "" || !strings.ContainsFunc(s, func(r rune) bool { return class(r) == bidi.AL || class(r) == bidi.R }) ||
			strings.ContainsFunc(s, func(r rune) bool { return unicode.IsDigit(r) || class(r) == bidi.CS || class(r) == bidi.AN }) {
			return
		}
		for _, in := range []string{"agent " + s + " " + num, s + " " + num} {
			if out := shape(in); !strings.Contains(out, num) {
				t.Fatalf("shape(%q) = %q: the number %q is not in reading order", in, out, num)
			}
		}
	})
}
