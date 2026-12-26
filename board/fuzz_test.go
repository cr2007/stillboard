package board

import (
	"strings"
	"testing"
)

func FuzzWrap2(f *testing.F) {
	for _, s := range fitSeeds {
		f.Add(s, 30)
		f.Add(s, 120)
		f.Add(s, 400)
	}
	f.Add("Which database should I migrate first, the orders one?", 200)
	f.Fuzz(func(t *testing.T, s string, w int) {
		w = (w%601 + 601) % 601
		l1, l2 := wrap2(valueSmall, s, w)
		if textWidth(valueSmall, l1) > w || textWidth(valueSmall, l2) > w {
			t.Errorf("wrap2(%q, %d) = %q, %q: a line is too wide", s, w, l1, l2)
		}
		// l2 may end in "..." that Fit adds; the rest must come from the input, in order
		in := clean(s)
		if !strings.HasPrefix(in, l1) {
			t.Errorf("wrap2(%q, %d): l1 %q is not the start of the input", s, w, l1)
			return
		}
		after := strings.TrimPrefix(in, l1)
		from := strings.TrimPrefix(after, " ") // the break space is dropped
		cut, dots := strings.CutSuffix(l2, "...")
		if l2 != "" && l2 != from && l2 != after && !(dots && (strings.HasPrefix(from, cut) || strings.HasPrefix(after, cut)) && len(cut) < len(after)) {
			t.Errorf("wrap2(%q, %d): l2 %q is not the input after %q", s, w, l2, l1)
		}
	})
}
