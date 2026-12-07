package board

import (
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/rivo/uniseg"
	"golang.org/x/text/unicode/norm"
)

func TestCoarse(t *testing.T) {
	cases := map[time.Duration]string{
		-time.Minute: "1m", 0: "1m", 59 * time.Second: "1m", 4 * time.Minute: "4m",
		59*time.Minute + 59*time.Second: "59m", time.Hour: "1h", 150 * time.Minute: "2h", 26 * time.Hour: "26h",
	}
	for d, want := range cases {
		if got := Coarse(d); got != want {
			t.Errorf("Coarse(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestFit(t *testing.T) {
	st := screen.LabelBase
	long := strings.Repeat("folder-name-", 10)
	got := Fit(st, long, 100)
	if st.Width(got) > 100 || !strings.HasSuffix(got, "...") {
		t.Errorf("Fit long = %q (width %d)", got, st.Width(got))
	}
	if got := Fit(st, "ok", 100); got != "ok" {
		t.Errorf("Fit short = %q", got)
	}
	if got := Fit(st, long, 5); got != "" {
		t.Errorf("Fit tiny = %q, want empty", got)
	}
}

func TestMask(t *testing.T) {
	cases := map[string]string{
		"export API_KEY=abc123 && run":                     "export API_KEY=*** && run",
		"deploy --password=hunter2":                        "deploy --password=***",
		"GITHUB_TOKEN=x9 gh pr list":                       "GITHUB_TOKEN=*** gh pr list",
		"curl -H 'Authorization: Bearer xyz' url":          "curl -H 'Authorization: ***' url",
		"push --token ghp_a1B2c3D4e5F6g7H8i9J0k":           "push --token ***",
		"git push origin release-1.2":                      "git push origin release-1.2",
		"cd some_long_folder_name_without_digits":          "cd some_long_folder_name_without_digits",
		`PASSWORD="two words" run`:                         `PASSWORD=*** run`,
		"deploy --password hunter2":                        "deploy --password ***",
		"curl -H \"Authorization: Bearer abc\"\nnext line": "curl -H \"Authorization: ***\"\nnext line",
	}
	for in, want := range cases {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMaskHome(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	if got, want := Mask("cat /home/someone/notes/a.txt"), "cat ~/notes/a.txt"; got != want {
		t.Errorf("home: %q, want %q", got, want)
	}
}

func TestFitHuge(t *testing.T) {
	got := Fit(screen.LabelBase, strings.Repeat("x", 8000), 200)
	if screen.LabelBase.Width(got) > 200 || !strings.HasSuffix(got, "...") {
		t.Errorf("Fit huge = width %d, %q", screen.LabelBase.Width(got), got)
	}
}

const family = "\U0001F468\u200D\U0001F469\u200D\U0001F467"

// cutAtClusters reports whether out is s, "", or a start of s, "..." and an end of s, each cut between two grapheme clusters of s.
func cutAtClusters(s, out string) bool {
	if out == s || out == "" {
		return true
	}
	at := map[int]bool{0: true}
	for g := uniseg.NewGraphemes(s); g.Next(); {
		_, to := g.Positions()
		at[to] = true
	}
	for a := range at {
		tail, ok := strings.CutPrefix(out, s[:a]+"...")
		if b := len(s) - len(tail); ok && b >= a && at[b] && s[b:] == tail {
			return true
		}
	}
	return false
}

func TestFitCluster(t *testing.T) {
	st := screen.LabelBase
	for _, s := range []string{
		norm.NFD.String("\u0110\u1EB7ng review"),
		"q\u0307\u0323q\u0307\u0323q\u0307\u0323q\u0307\u0323q\u0307\u0323",
		"ab" + family + "cd" + family,
	} {
		n := norm.NFC.String(s)
		for w := 0; w <= textWidth(st, n)+10; w++ {
			got := Fit(st, s, w)
			if !cutAtClusters(n, got) || textWidth(st, got) > w {
				t.Errorf("Fit(%q, %d) = %q: split cluster or too wide", s, w, got)
			}
			if strings.ContainsRune(got, '\u200D') && strings.Count(got, family) != strings.Count(got, "\u200D")/2 {
				t.Errorf("Fit(%q, %d) = %q: part of a ZWJ family", s, w, got)
			}
		}
	}
}

func TestFitMiddle(t *testing.T) {
	p := "/work/app/src/routes/settings/members/page.tsx"
	got := FitMiddle(bold21, p, 200)
	if textWidth(bold21, got) > 200 || !strings.HasSuffix(got, "/page.tsx") || !strings.HasPrefix(got, "/w") || !strings.Contains(got, "...") {
		t.Errorf("FitMiddle path = %q (width %d)", got, textWidth(bold21, got))
	}
	if got := FitMiddle(bold21, "page.tsx", 200); got != "page.tsx" {
		t.Errorf("FitMiddle short = %q", got)
	}
	if got := FitMiddle(bold21, p, 5); got != "" {
		t.Errorf("FitMiddle tiny = %q, want empty", got)
	}
}

func TestFitMiddleSpaces(t *testing.T) {
	p := "/work/app/src routes/settings/members dir/page.tsx"
	for w := 40; w < 300; w++ {
		if got := FitMiddle(bold21, p, w); strings.Contains(got, " ...") || strings.Contains(got, "... ") {
			t.Fatalf("FitMiddle(%d) = %q: space next to the dots", w, got)
		}
	}
}

func TestWrap2(t *testing.T) {
	st := screen.ValueSmall
	s := "Which database should I migrate first?"
	l1, l2 := Wrap2(st, s, 400)
	if l1+" "+l2 != s || textWidth(st, l1) > 400 || textWidth(st, l2) > 400 {
		t.Errorf("Wrap2 two lines = %q, %q", l1, l2)
	}
	if l1, l2 := Wrap2(st, "Continue?", 400); l1 != "Continue?" || l2 != "" {
		t.Errorf("Wrap2 short = %q, %q", l1, l2)
	}
	long := strings.Repeat("word ", 40)
	if l1, l2 := Wrap2(st, long, 400); !strings.HasPrefix(long, l1+" ") || !strings.HasSuffix(l2, "...") || textWidth(st, l2) > 400 {
		t.Errorf("Wrap2 long = %q, %q", l1, l2)
	}
	one := strings.Repeat("x", 80)
	if l1, l2 := Wrap2(st, one, 400); !strings.HasPrefix(one, l1) || l1 == "" || textWidth(st, l1) > 400 || !strings.HasSuffix(l2, "...") {
		t.Errorf("Wrap2 one word = %q, %q", l1, l2)
	}
}

func TestIsEmoji(t *testing.T) {
	cases := map[string]bool{
		"\U0001F98A": true, "\u00A9": false, "\u2764\uFE0F": true, "\u2764": false, "\U0001F1E6\U0001F1EA": true,
		"\U0001F1E6": false, "1\uFE0F\u20E3": true, "1": false, family: true, "a": false, "\u00E9": false,
		"\u261D\U0001F3FD": true, "\u231A\uFE0E": false,
	}
	for c, want := range cases {
		if got := isEmoji(c); got != want {
			t.Errorf("isEmoji(%q) = %v, want %v", c, got, want)
		}
	}
}

func TestDrawText(t *testing.T) {
	st := screen.LabelBase
	n := max(8, st.Size*4/5)
	s := "ab\U0001F98Acd"
	if got, want := textWidth(st, s), st.Width("ab")+n+2+st.Width("cd"); got != want {
		t.Errorf("textWidth = %d, want %d", got, want)
	}
	if got := textWidth(st, "plain text"); got != st.Width("plain text") {
		t.Errorf("textWidth plain = %d, want %d", got, st.Width("plain text"))
	}
	c := screen.NewSize(200, 40, false)
	if got := drawText(c, 10, 10, st, s); got != textWidth(st, s) {
		t.Errorf("drawText advance = %d, want %d", got, textWidth(st, s))
	}
	x := 10 + st.Width("ab")
	ink := 0
	for y := 0; y < 40; y++ {
		for px := x; px < x+n+2; px++ {
			if c.ColorIndexAt(px, y) == 1 {
				ink++
				if y < 10+(st.LineHeight-n)/2 || y >= 10+(st.LineHeight-n)/2+n {
					t.Errorf("icon ink at (%d, %d), outside the icon rows", px, y)
				}
			}
		}
	}
	if ink == 0 {
		t.Error("no icon ink")
	}
}

// fitOK checks the Fit rules for any input: valid UTF-8, not wider than w, cut between clusters.
func fitOK(t *testing.T, name, s, out string, w int) {
	t.Helper()
	n := norm.NFC.String(strings.ToValidUTF8(s, "\uFFFD"))
	if !utf8.ValidString(out) || textWidth(screen.LabelBase, out) > w || !cutAtClusters(n, out) {
		t.Errorf("%s(%q, %d) = %q (width %d)", name, s, w, out, textWidth(screen.LabelBase, out))
	}
}

var fitSeeds = []string{"", "folder-name", norm.NFD.String("\u0110\u1EB7ng"), family + "x", "\U0001F1E6\U0001F1EA\U0001F1E6", "1\uFE0F\u20E3x", "a\xffb", "e\u0301\u0302e\u0301"}

func FuzzFit(f *testing.F) {
	for _, s := range fitSeeds {
		f.Add(s, 30)
	}
	f.Fuzz(func(t *testing.T, s string, w int) {
		w = (w%601 + 601) % 601
		fitOK(t, "Fit", s, Fit(screen.LabelBase, s, w), w)
	})
}

func FuzzFitMiddle(f *testing.F) {
	for _, s := range fitSeeds {
		f.Add(s, 30)
	}
	f.Fuzz(func(t *testing.T, s string, w int) {
		w = (w%601 + 601) % 601
		fitOK(t, "FitMiddle", s, FitMiddle(screen.LabelBase, s, w), w)
	})
}

var tokChars = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func FuzzMask(f *testing.F) {
	for _, s := range []string{"abc123", "-x", "_", "hunter2", "KEY"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, tok string) {
		if !tokChars.MatchString(tok) {
			return
		}
		if got := Mask("API_KEY=" + tok); strings.Contains(got, "="+tok) {
			t.Errorf("Mask(%q) = %q", "API_KEY="+tok, got)
		}
	})
}

func TestFitTrimsSpaces(t *testing.T) {
	st := screen.LabelBase
	if got := Fit(st, "ab    cdefgh", textWidth(st, "ab    ...")); got != "ab..." {
		t.Errorf("Fit = %q, want %q", got, "ab...")
	}
	if got := Fit(st, "    cdefgh", textWidth(st, "    ...")); got != "..." {
		t.Errorf("Fit spaces first = %q, want %q", got, "...")
	}
}
