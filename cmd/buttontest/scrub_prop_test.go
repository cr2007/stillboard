package main

import (
	"strings"
	"testing"
)

// Class: the display address or name in a log line (see docs/bug-classes.md).
// Rule: for any advert name, raw bytes included, scrub hides each copy of it in a line.

func FuzzPrinterScrub(f *testing.F) {
	f.Add("Desk Panel", "connect ", " refused")
	f.Add("000\x83", "dev ", " gone") // a shortened advert name can end inside a character
	f.Fuzz(func(t *testing.T, name, pre, post string) {
		low := strings.ToLower(name)
		if name == "" || strings.Contains("<display>", low) || strings.Contains(strings.ToLower(pre+"\x00"+post), low) {
			return
		}
		p := newPrinter(nil)
		p.name = name
		if got := p.scrub(pre + name + post); strings.Contains(strings.ToLower(got), low) {
			t.Fatalf("scrub(%q) = %q: the name shows", pre+name+post, got)
		}
	})
}
