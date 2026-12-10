package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Class: the display address or name in a log line (see docs/bug-classes.md).
// Rule: for any advert name, raw bytes included, scrub hides each copy of it in a line.

func FuzzPrinterScrub(f *testing.F) {
	f.Add("Desk Panel", "connect ", " refused")
	f.Add("000\x83", "dev ", " gone") // a shortened advert name can end inside a character
	f.Add(">\xff", "0", "\x86")       // two invalid bytes in a row
	f.Fuzz(func(t *testing.T, name, pre, post string) {
		low := strings.ToLower(name)
		if name == "" || strings.Contains(name, "\x00") || strings.Contains("<display>", low) || // \x00 marks a marker below
			strings.Contains(strings.ToLower(pre+"\x00"+post), low) {
			return
		}
		p := newPrinter(nil)
		p.name = name
		// ToLower turns an invalid byte into U+FFFD: compare such a name as bytes. A marker is opaque: "<display>0"
		// does not show the name ">0".
		if got := strings.ReplaceAll(p.scrub(pre+name+post), "<display>", "\x00"); utf8.ValidString(name) && strings.Contains(strings.ToLower(got), low) || strings.Contains(got, name) {
			t.Fatalf("scrub(%q) = %q: the name shows", pre+name+post, got)
		}
	})
}
