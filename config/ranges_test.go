package config

import (
	"fmt"
	"testing"
)

// The edge values of each range parse. config_test.go has the values just outside.
func TestRangeEdges(t *testing.T) {
	for _, s := range []string{
		`{"display":{"refresh_gap_s":0,"full_after":0,"full_share":0},"alerts":{"volume":1}}`,
		`{"display":{"refresh_gap_s":3600,"full_after":100,"full_share":1},"alerts":{"volume":50}}`,
		`{"views":[{"name":"repos","active_days":365}]}`,
		`{"views":[{"name":"stocks","tickers":["A","B","C","D","E","F"]}]}`,
	} {
		if _, err := Parse([]byte(s)); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
}

// display.tick_min is 5 to 60, and 5 by default.
func TestTickMinRange(t *testing.T) {
	if got := Default().Display.TickMin; got != 5 {
		t.Errorf("default tick_min %d, want 5", got)
	}
	for v, ok := range map[int]bool{4: false, 5: true, 60: true, 61: false, 0: false} {
		c, err := Parse(fmt.Appendf(nil, `{"display":{"tick_min":%d}}`, v))
		if (err == nil) != ok || ok && c.Display.TickMin != v {
			t.Errorf("tick_min %d: %d, %v", v, c.Display.TickMin, err)
		}
	}
}
