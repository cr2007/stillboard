package board

import (
	"slices"
	"strings"
	"unicode"

	"github.com/rivo/uniseg"
	"golang.org/x/text/unicode/bidi"
)

// shape gives each Arabic letter of s its joined presentation form, with the required lam-alef ligatures,
// and puts s in visual order (Unicode bidi algorithm, paragraph direction from the first strong character).
// It returns s unchanged if s has no right-to-left character.
func shape(s string) string {
	// Step 1: find the paragraph level. Stop when s has no right-to-left text.
	base, rtl := -1, false // base is the paragraph level
	for _, r := range s {
		switch class(r) {
		case bidi.R, bidi.AL:
			rtl = true
			if base < 0 {
				base = 1
			}
		case bidi.L:
			if base < 0 {
				base = 0
			}
		}
	}
	if !rtl {
		return s
	}
	// Step 2: join the Arabic letters and get the level of each rune.
	rs := join([]rune(s))
	// shape draws one line: a paragraph separator in it (such as "\r") would start a new paragraph in x/text and
	// turn the numbers after it. It gets its levels as a space.
	line := slices.Clone(rs)
	for i, r := range line {
		if class(r) == bidi.B {
			line[i] = ' '
		}
	}
	var p bidi.Paragraph
	if _, err := p.SetString(string(line)); err != nil {
		return s
	}
	o, err := p.Order()
	if err != nil {
		return s
	}
	lv := make([]int, len(rs))
	for i := range o.NumRuns() {
		run := o.Run(i)
		from, to := run.Pos()
		for k := from; k <= to; k++ {
			lv[k] = 2 * base // a left-to-right run is at level 0, or at level 2 in a right-to-left paragraph
			if run.Direction() == bidi.RightToLeft {
				lv[k] = 1
			}
		}
	}
	// Step 2.1: raise the numbers after right-to-left text in a left-to-right paragraph.
	if base == 0 {
		// shortcut: x/text gives only the direction of a run. In a left-to-right paragraph, digits after
		// right-to-left text are at level 2 (rules W2, W7, I1). This finds them and a common separator between
		// them (rule W4), but not other weak types. Upgrade if mixed names show in the wrong order.
		strong := bidi.L
		for k, r := range rs {
			switch c := class(r); {
			case c == bidi.L || c == bidi.R || c == bidi.AL:
				strong = c
			case lv[k] == 0 && (c == bidi.AN || c == bidi.EN && strong != bidi.L || c == bidi.NSM && k > 0 && lv[k-1] == 2):
				lv[k] = 2
			}
		}
		// rule W4: "1.5" stays one number
		for k := 1; k+1 < len(rs); k++ {
			if lv[k] == 0 && lv[k-1] == 2 && lv[k+1] == 2 && class(rs[k]) == bidi.CS {
				lv[k] = 2
			}
		}
	}

	// Step 3: reorder the grapheme clusters for display.
	type cluster struct {
		s  string
		lv int
	}
	var cl []cluster
	k := 0
	for g := uniseg.NewGraphemes(string(rs)); g.Next(); {
		cl = append(cl, cluster{g.Str(), lv[k]})
		k += len(g.Runes())
	}
	// rule L2: from the highest level down to 1, reverse each sequence of clusters at that level or higher
	for top := 2; top > 0; top-- {
		for i := 0; i < len(cl); i++ {
			j := i
			for j < len(cl) && cl[j].lv >= top {
				j++
			}
			slices.Reverse(cl[i:j])
			i = j
		}
	}
	var b strings.Builder
	for _, c := range cl {
		if c.lv%2 == 1 && !isEmoji(c.s) {
			// Reverse the runes too: Unifont draws an Arabic mark to the right of the pen, so the mark goes
			// before its base. ReverseString also mirrors brackets.
			c.s = bidi.ReverseString(c.s)
		}
		b.WriteString(c.s)
	}
	return b.String()
}

// class gives the bidi class of r.
func class(r rune) bidi.Class {
	p, _ := bidi.LookupRune(r)
	return p.Class()
}

// joinType gives the Arabic Joining_Type of r.
func joinType(r rune) byte {
	if t, ok := arabicJoin[r]; ok {
		return t
	}
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 'T'
	}
	return 'U'
}

// near gives the index of the first rune from i in steps of d that is not transparent, or -1.
func near(rs []rune, i, d int) int {
	for i += d; i >= 0 && i < len(rs); i += d {
		if joinType(rs[i]) != 'T' {
			return i
		}
	}
	return -1
}

// join gives each Arabic letter of rs, in logical order, its presentation form and makes the lam-alef ligatures.
// It makes no optional ligatures.
func join(rs []rune) []rune {
	out := make([]rune, 0, len(rs))
	for i := 0; i < len(rs); i++ {
		// Step 1: a rune with no forms stays as it is.
		forms, ok := arabicForms[rs[i]]
		if !ok || joinType(rs[i]) == 'U' { // HarfBuzz keeps a non-joining letter (hamza) as it is
			out = append(out, rs[i])
			continue
		}
		// Step 2: the form from the joins with the letters before and after it.
		t, p, n := joinType(rs[i]), near(rs, i, -1), near(rs, i, 1)
		f := 0 // the index in forms: isolated, final, initial, medial
		if p >= 0 && strings.IndexByte("RDC", t) >= 0 && strings.IndexByte("LDC", joinType(rs[p])) >= 0 {
			f = 1
		}
		if n >= 0 && strings.IndexByte("LDC", t) >= 0 && strings.IndexByte("RDC", joinType(rs[n])) >= 0 {
			f += 2
		}
		// Step 3: a lam and the alef after it make one ligature.
		if rs[i] == 0x0644 && n >= 0 {
			if lig, ok := lamAlef[rs[n]]; ok {
				out = append(out, lig[f&1])     // final if the lam joins the letter before it
				out = append(out, rs[i+1:n]...) // marks between the lam and the alef
				i = n
				continue
			}
		}
		// Step 4: else the letter in that form, or as it is when it has no such form.
		if forms[f] == 0 {
			out = append(out, rs[i])
		} else {
			out = append(out, forms[f])
		}
	}
	return out
}
