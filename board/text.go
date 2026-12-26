// Package board paints the stillboard screens.
package board

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/icons"
	"github.com/rivo/uniseg"
	"golang.org/x/text/unicode/norm"
)

// coarse shows a duration as whole minutes (at least 1m) or whole hours.
func coarse(d time.Duration) string {
	if d >= time.Hour {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dm", max(1, int(d/time.Minute)))
}

// Fit cuts s and adds "..." until it fits in w pixels, with no space before the "...". It returns "" if no text fits.
// It cuts between grapheme clusters in logical order, after NFC; textWidth shapes the result.
func Fit(st screen.Style, s string, w int) string {
	s = clean(s)
	if textWidth(st, s) <= w {
		return s
	}
	b := bounds(s)
	// the first cut that does not fit; the one before it is the longest that fits
	i := sort.Search(len(b)-1, func(i int) bool { return textWidth(st, s[:b[i]]+"...") > w })
	if i == 0 {
		return ""
	}
	// drop whole space clusters before the "...": a space can join the cluster of a prepended mark before it
	for i > 1 && strings.TrimSpace(s[b[i-2]:b[i-1]]) == "" {
		i--
	}
	return s[:b[i-1]] + "..."
}

// firstFit gives the first of forms that fits in w px in st, else the last form cut to w.
func firstFit(st screen.Style, w int, forms ...string) string {
	for _, s := range forms[:len(forms)-1] {
		if textWidth(st, s) <= w {
			return s
		}
	}
	return Fit(st, forms[len(forms)-1], w)
}

// fitMiddle keeps the start and the end of s and puts "..." in the middle until it fits in w pixels.
// The end gets two thirds of the kept clusters: in a path, the file name is at the end.
func fitMiddle(st screen.Style, s string, w int) string {
	s = clean(s)
	if textWidth(st, s) <= w {
		return s
	}
	b := bounds(s)
	n := len(b) - 1
	// a space next to the dots is wasted width: drop it, as Fit does
	// only whole space clusters go: a space can carry a combining mark
	space := func(i int) bool { return strings.TrimSpace(s[b[i]:b[i+1]]) == "" }
	cut := func(k int) string {
		l, r := k/3, n-(k-k/3)
		for l > 0 && space(l-1) {
			l--
		}
		for r < n && space(r) {
			r++
		}
		return s[:b[l]] + "..." + s[b[r]:]
	}
	i := sort.Search(n, func(k int) bool { return textWidth(st, cut(k)) > w })
	if i == 0 {
		return ""
	}
	return cut(i - 1)
}

// wrap2 puts s on two lines of w pixels. The break is at the last space up to the first cluster that does not fit,
// else at that cluster. Fit cuts the second line.
func wrap2(st screen.Style, s string, w int) (l1, l2 string) {
	s = clean(s)
	if textWidth(st, s) <= w {
		return s, ""
	}
	b := bounds(s)
	// cluster i is the first that does not fit on the first line
	i := sort.Search(len(b)-1, func(i int) bool { return textWidth(st, s[:b[i+1]]) > w })
	for k := i; k > 0; k-- {
		if s[b[k]:b[k+1]] == " " {
			return s[:b[k]], Fit(st, s[b[k+1]:], w)
		}
	}
	return s[:b[i]], Fit(st, s[b[i]:], w)
}

// clean makes s valid UTF-8 in NFC.
func clean(s string) string { return norm.NFC.String(strings.ToValidUTF8(s, "\uFFFD")) }

// bounds gives the byte offsets where the grapheme clusters of s start, and len(s) at the end.
func bounds(s string) []int {
	b := []int{0}
	for g := uniseg.NewGraphemes(s); g.Next(); {
		_, to := g.Positions()
		b = append(b, to)
	}
	return b
}

// runs calls f for each text run between emoji clusters and for each emoji cluster, in order.
func runs(s string, f func(part string, emoji bool)) {
	start := 0
	for g := uniseg.NewGraphemes(s); g.Next(); {
		from, to := g.Positions()
		if isEmoji(g.Str()) {
			if start < from {
				f(s[start:from], false)
			}
			f(s[from:to], true)
			start = to
		}
	}
	if start < len(s) {
		f(s[start:], false)
	}
}

// emojiSize is the size of the emoji icon in a line of st.
func emojiSize(st screen.Style) int { return max(8, st.Size*4/5) }

// textWidth is the advance width of s in px, as drawText draws it (after shape).
func textWidth(st screen.Style, s string) int {
	w := 0
	runs(shape(s), func(part string, emoji bool) {
		if emoji {
			w += emojiSize(st) + 2
		} else {
			w += st.Width(part)
		}
	})
	return w
}

// widestAge and widestClock are the widest age and time of day in the board fonts: a slot of their width holds
// every value, so a new minute moves nothing beside it.
const widestAge, widestClock = "44m", "44:44"

// clockTime is a time of day, HH:MM.
var clockTime = regexp.MustCompile(`[0-9][0-9]:[0-9][0-9]`)

// clockWidth is [textWidth] of s with each time of day as [widestClock]: the place that s needs stays the same when
// a time in it changes.
func clockWidth(st screen.Style, s string) int {
	return textWidth(st, clockTime.ReplaceAllString(s, widestClock))
}

// drawText draws s in visual order (see shape) with its line box top-left at (x, top), each emoji cluster as one icon.
// It returns the advance width.
func drawText(c *screen.Canvas, x, top int, st screen.Style, s string) int {
	x0 := x
	runs(shape(s), func(part string, emoji bool) {
		if emoji {
			n := emojiSize(st)
			icons.Emoji(c, x+1, top+(st.LineHeight-n)/2, n)
			x += n + 2
		} else {
			x += c.Text(x, top, st, part)
		}
	})
	return x - x0
}

// isEmoji reports whether a grapheme cluster shows as an emoji (UTS #51).
func isEmoji(cluster string) bool {
	r, size := utf8.DecodeRuneInString(cluster)
	rest := cluster[size:]
	switch {
	case unicode.Is(extPict, r):
		if strings.HasPrefix(rest, "\uFE0E") {
			return false // text presentation
		}
		// U+1F3FB to U+1F3FF are the skin tone modifiers
		return unicode.Is(emojiPres, r) || strings.ContainsAny(rest, "\uFE0F\u200D\U0001F3FB\U0001F3FC\U0001F3FD\U0001F3FE\U0001F3FF")
	case unicode.Is(unicode.Regional_Indicator, r):
		r2, _ := utf8.DecodeRuneInString(rest)
		return unicode.Is(unicode.Regional_Indicator, r2)
	}
	return rest == "\uFE0F\u20E3" && strings.ContainsRune("0123456789#*", r)
}

// draws reports whether s shows ink in st: an emoji cluster, or a visible character that st has.
// Spaces and default ignorable characters (such as U+3164 HANGUL FILLER) draw nothing.
func draws(st screen.Style, s string) bool {
	ink := false
	runs(s, func(part string, emoji bool) {
		ink = ink || emoji || strings.ContainsFunc(part, func(r rune) bool {
			return unicode.IsGraphic(r) && !unicode.IsSpace(r) &&
				!unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) && st.Has(r)
		})
	})
	return ink
}
