package main

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
)

func TestScrub(t *testing.T) {
	p := newPrinter(nil)
	p.name = "Desk Panel"
	got := p.scrub("connect 0A:1b:2C:3d:4E:5f: desk panel refused; key 0a1b2c3d4e5f.key; dev_0A_1B_2C_3D_4E_5F")
	for _, leak := range []string{"0A:1b", "0a1b2c3d4e5f", "0A_1B", "desk panel", "Desk Panel"} {
		if strings.Contains(got, leak) {
			t.Errorf("scrub left %q in %q", leak, got)
		}
	}
	if want := "connect <display>: <display> refused; key <display>.key; dev_<display>"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// report prints a press once, counts it, and prints an unreadable report once per source.
func TestReport(t *testing.T) {
	var buf bytes.Buffer
	p := newPrinter(&buf)
	for _, s := range []string{"00000000000000000000007c8b0c", "0a000000000000000000007c8b08", "0a000000000000000000007c8b08"} {
		msd, err := hex.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		p.report("advert", msd)
	}
	p.report("advert", []byte{1})
	p.report("advert", []byte{1})
	out := buf.String()
	if n := strings.Count(out, "press"); n != 1 || p.presses["advert"] != 1 {
		t.Errorf("%d press lines, %d presses counted, want 1 and 1:\n%s", n, p.presses["advert"], out)
	}
	if n := strings.Count(out, "not readable"); n != 1 {
		t.Errorf("%d unreadable lines, want 1:\n%s", n, out)
	}
	if p.reports["advert"] != 5 {
		t.Errorf("%d reports, want 5", p.reports["advert"])
	}
}

// On macOS the address is a UUID, not a MAC: scrub hides it too.
func TestScrubUUIDAddress(t *testing.T) {
	const uuid = "1A2B3C4D-0000-4000-8000-00805F9B34FB"
	p := newPrinter(nil)
	p.addr = uuid
	got := p.scrub("write " + uuid + ": gone; " + strings.ToLower(uuid))
	if strings.Contains(strings.ToUpper(got), "1A2B3C4D") || got != "write <display>: gone; <display>" {
		t.Errorf("got %q", got)
	}
}
