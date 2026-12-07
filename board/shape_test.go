package board

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
)

// TestShapeMatchesHarfBuzz compares shape with the hb-shape output in testdata/arabic-shape.txt.
func TestShapeMatchesHarfBuzz(t *testing.T) {
	f, err := os.Open("testdata/arabic-shape.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	n := 0
	for sc := bufio.NewScanner(f); sc.Scan(); {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		in, hex, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("bad line %q", line)
		}
		var want []rune
		for _, h := range strings.Fields(hex) {
			r, err := strconv.ParseUint(h, 16, 32)
			if err != nil {
				t.Fatalf("bad code point %q in %q", h, line)
			}
			want = append(want, rune(r))
		}
		if got := shape(in); got != string(want) {
			t.Errorf("shape(%q) = %U, want %U", in, []rune(got), want)
		}
		n++
	}
	if n < 8 {
		t.Errorf("only %d oracle lines", n)
	}
}

func TestShape(t *testing.T) {
	cases := []struct{ in, want string }{
		// lam, fatha, alef: hb-shape --features=-liga gives the ligature with the mark before it
		{"\u0644\u064E\u0627", "\u064E\uFEFB"},
		// seen, lam, fatha, alef, meem: hb-shape gives U+FEE1 U+064E U+FEFC U+FEB3
		{"\u0633\u0644\u064E\u0627\u0645", "\uFEE1\u064E\uFEFC\uFEB3"},
		// zero width non-joiner stops the join
		{"\u0645\u200C\u0645", "\uFEE1\u200C\uFEE1"},
		// tatweel joins on both sides
		{"\u0645\u0640\u0645", "\uFEE2\u0640\uFEE3"},
	}
	for _, c := range cases {
		if got := shape(c.in); got != c.want {
			t.Errorf("shape(%q) = %U, want %U", c.in, []rune(got), []rune(c.want))
		}
	}
}

func TestShapeKeepsLTR(t *testing.T) {
	for _, s := range []string{
		"", "agent-1 (main) [x] {y}", "caf\u00E9 q\u0307\u0323", "\u4E2D\u6587 \uD55C\uAD6D\uC5B4", family + " ok",
		"\u0663\u0664", "bad \xff utf8",
	} {
		if got := shape(s); got != s {
			t.Errorf("shape(%q) = %q, want it unchanged", s, got)
		}
	}
}

func TestShapeEmoji(t *testing.T) {
	w1, w2 := "\u0646\u0648\u0631", "\u0627\u0644\u0647\u062F\u0649"
	s := w1 + " " + family + " " + w2
	if got, want := shape(s), shape(w2)+" "+family+" "+shape(w1); got != want {
		t.Errorf("shape(%q) = %U, want %U", s, []rune(got), []rune(want))
	}
}

func TestTextShapes(t *testing.T) {
	st := screen.LabelBase
	// lam and alef draw as one ligature glyph
	if got, want := textWidth(st, "\u0644\u0627"), st.Width("\uFEFB"); got != want {
		t.Errorf("textWidth lam-alef = %d, want %d", got, want)
	}
	c := screen.NewSize(200, 40, false)
	if got := drawText(c, 10, 10, st, "\u0644\u0627"); got != st.Width("\uFEFB") {
		t.Errorf("drawText lam-alef advance = %d, want %d", got, st.Width("\uFEFB"))
	}
}

func TestFitArabicLogical(t *testing.T) {
	st := screen.LabelBase
	s := strings.Repeat("\u0633\u0644\u0627\u0645 ", 20) + "agent"
	for w := 0; w <= textWidth(st, s); w += 7 {
		got := Fit(st, s, w)
		if got != "" && !strings.HasPrefix(s, strings.TrimSuffix(got, "...")) || textWidth(st, got) > w {
			t.Errorf("Fit(%d) = %q: not a logical start of s, or too wide", w, got)
		}
		// the name is right-to-left, so the "..." at its logical end shows at the left
		if got != "" && got != s && !strings.HasPrefix(shape(got), "...") {
			t.Errorf("shape(Fit(%d)) = %q, want it to start with \"...\"", w, shape(got))
		}
	}
}
