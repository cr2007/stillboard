package main

import (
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
