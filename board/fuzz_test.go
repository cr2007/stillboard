package board

import (
	"strings"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
)

func FuzzFitInter(f *testing.F) {
	for _, s := range fitSeeds {
		f.Add(s, 30)
	}
	f.Fuzz(func(t *testing.T, s string, w int) {
		w = (w%601 + 601) % 601
		if got := Fit(screen.ValueSmall, s, w); textWidth(screen.ValueSmall, got) > w {
			t.Errorf("Fit(%q, %d) = %q: %d px", s, w, got, textWidth(screen.ValueSmall, got))
		}
		if got := FitMiddle(screen.ValueSmall, s, w); textWidth(screen.ValueSmall, got) > w {
			t.Errorf("FitMiddle(%q, %d) = %q: %d px", s, w, got, textWidth(screen.ValueSmall, got))
		}
	})
}

func FuzzWrap2(f *testing.F) {
	for _, s := range fitSeeds {
		f.Add(s, 30)
	}
	f.Add("Which database should I migrate first, the orders one?", 200)
	f.Fuzz(func(t *testing.T, s string, w int) {
		w = (w%601 + 601) % 601
		l1, l2 := Wrap2(screen.ValueSmall, s, w)
		if textWidth(screen.ValueSmall, l1) > w || textWidth(screen.ValueSmall, l2) > w {
			t.Errorf("Wrap2(%q, %d) = %q, %q: a line is too wide", s, w, l1, l2)
		}
		// l2 may end in "..." that Fit adds; the rest must come from the input, in order
		in := clean(s)
		rest := strings.TrimSuffix(l2, "...")
		if !strings.HasPrefix(in, l1) {
			t.Errorf("Wrap2(%q, %d): l1 %q is not the start of the input", s, w, l1)
		} else if after := strings.TrimPrefix(in, l1); !strings.HasPrefix(after, rest) && !strings.HasPrefix(strings.TrimPrefix(after, " "), rest) { // the break space is dropped
			t.Errorf("Wrap2(%q, %d): l2 %q is not from the input after %q", s, w, l2, l1)
		}
	})
}
