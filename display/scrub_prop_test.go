package display

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// Class: the display address or name in a log line (see docs/bug-classes.md).
// Rule: for any device name of 4 or more characters and any address, an error that holds the name as a whole word or
// the address in any form (":", "_", "-" or none between the bytes, any case) loses them in scrub.

// edges are characters that can stand next to a name in an error text.
var edges = []string{" ", "(", ")", "[", "'", "\"", ":", ",", "/", "\t", "+", "\u00a0"}

func FuzzScrub(f *testing.F) {
	f.Add("Disp+", "dev", "gone", uint64(0xAABBCCDDEEFF), uint8(0)) // 7483a61: an edge character in the name
	f.Add("(Desk)", "dev", "gone", uint64(1), uint8(1))
	f.Add("Éco1", "", "gone", uint64(2), uint8(2))
	f.Add("Board", "Board", "", uint64(3), uint8(3)) // 7483a61: two names with one space between
	f.Add("Board1A2B", "write", "gone", uint64(0x1A2B3C4D0000), uint8(4))
	f.Fuzz(func(t *testing.T, name, pre, post string, mac uint64, form uint8) {
		if utf8.RuneCountInString(name) < 4 || strings.TrimSpace(name) == "" {
			return
		}
		low := strings.ToLower(name)
		if strings.Contains(low, "display") || strings.Contains(name+pre+post, "\x00") { // \x00 marks the name below
			return
		}
		b := make([]string, 6)
		for i := range b {
			b[i] = fmt.Sprintf("%02X", byte(mac>>(8*(5-i))))
		}
		addr := strings.Join(b, ":")
		l := &Link{name: name, known: []string{addr, strings.ReplaceAll(addr, ":", "")}}
		// Step 1: the name with edge characters, as is, in capitals or in small letters.
		forms := []string{name, low}
		if up := strings.ToUpper(name); strings.EqualFold(up, name) && utf8.RuneCountInString(up) == utf8.RuneCountInString(name) {
			forms = append(forms, up)
		}
		e := edges[int(form)%len(edges)]
		s := strings.TrimSpace(pre+e) + e + "\x00" + e + strings.TrimSpace(e+post) // \x00 stands for the name
		if form%2 == 1 {                                                           // the name twice, with one edge character between
			s = "\x00" + e + "\x00" + e + post
		}
		// Step 2: the address in one of its forms.
		a := strings.Join(b, string(":_-"[int(form)%3]))
		if form%4 == 3 {
			a = strings.Join(b, "")
		}
		if form%5 == 2 {
			a = strings.ToLower(a)
		}
		s += " at " + a
		if strings.Contains(strings.ToLower(s), low) { // the rest of the text holds the name: not this rule
			return
		}
		s = strings.ReplaceAll(s, "\x00", forms[int(form)%len(forms)])
		got := l.scrub(errors.New(s)).Error()
		up := strings.ToUpper(got)
		// ToLower turns an invalid byte into U+FFFD: compare such a name as bytes
		named := utf8.ValidString(name) && strings.Contains(strings.ToLower(got), low) || strings.Contains(got, name)
		if named || strings.Contains(up, strings.ToUpper(a)) || strings.Contains(up, strings.Join(b, "")) {
			t.Fatalf("scrub(%q) = %q: the name or the address shows", s, got)
		}
	})
}
