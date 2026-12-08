package main

import (
	"encoding/hex"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
)

// The adverts are recorded test vectors of go-opendisplay v0.7.0 (advert/testdata/advert_golden.json,
// made from the py-opendisplay tests). No live data.
func parse(t *testing.T, s string) advert.Advertisement {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	a, err := advert.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestTrackerKinds(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	steps := []struct {
		advert string
		ms     int
		index  int // -1: check all changes; else only the changes at this byte
		want   []string
	}{
		{"00000000000000000000007c8b0c", 0, -1, nil},                    // first report, all zero: start only, not shown
		{"00000000000000000000007c8b0c", 10, -1, nil},                   // the same advert again
		{"0a000000000000000000007c8b08", 20, -1, []string{"0 2 press"}}, // button 2, count 1, up: its down advert was missed
		{"0a000000000000000000007c8b08", 30, -1, nil},
		{"aae77655adeb584b164b86be1f99", 60, 0, []string{"0 2 press bounce 40ms"}}, // button 2, count 5, 40 ms later
		{"d2eb6a2d923f7e348a8c9e8e293a", 1060, 0, []string{"0 2 press"}},           // button 2, count 10, 1 s later
		{"00000000000000000000007c8b0c", 1100, 0, []string{"0 0 reset"}},
		{"0000000000000000d7c1097c8b00", 1200, 9, []string{"9 1 press"}},   // byte 9: button 1, count 8, down
		{"4f4f84d3f8d540cd8941e18ce5b3", 1300, 9, []string{"9 1 release"}}, // byte 9: button 1, count 8, up
	}
	tr := newTracker()
	for i, s := range steps {
		var got []string
		for _, c := range tr.feed(parse(t, s.advert), t0.Add(time.Duration(s.ms)*time.Millisecond)) {
			if !shown(c) || s.index >= 0 && c.ByteIndex != s.index {
				continue
			}
			g := fmt.Sprintf("%d %d %s", c.ByteIndex, c.ButtonID, c.Kind)
			if c.Bounce > 0 {
				g += fmt.Sprintf(" bounce %s", c.Bounce)
			}
			got = append(got, g)
		}
		if !slices.Equal(got, s.want) {
			t.Errorf("step %d (%s): got %q, want %q", i, s.advert, got, s.want)
		}
	}
}

func TestTrackerStartShowsNonZero(t *testing.T) {
	var got []string
	for _, c := range newTracker().feed(parse(t, "0000000000000000d7c1097c8b00"), time.Now()) {
		if shown(c) {
			got = append(got, c.String())
		}
	}
	want := []string{
		"byte  8  button 7  count 10  down  start",
		"byte  9  button 1  count  8  down  start",
		"byte 10  button 1  count  1  up    start",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTrackerIgnoresUnconfigured(t *testing.T) {
	if c := newTracker().feed(parse(t, "ffffffffffffffffffffff860016"), time.Now()); c != nil {
		t.Errorf("an unconfigured advert gives %v, want no change", c)
	}
}

func TestVoltsMedian(t *testing.T) {
	var v volts
	if mv, n := v.median(); mv != 0 || n != 0 {
		t.Fatalf("empty: got %d mV of %d", mv, n)
	}
	for _, s := range []string{
		"0236006c00c301052a4f7499bee3", // 4460 mV, loop 14
		"d2eb6a2d923f7e348a8c9e8e293a", // 410 mV, loop 3
		"aae77655adeb584b164b86be1f99", // 2870 mV, loop 9
		"aae77655adeb584b164b86be1f99", // the same publish again: not counted
		"d23006c1378af0fb6be931863289", // 3060 mV, loop 8
		"62f2a8f75de41ed3b1ba6badbed3", // 4460 mV, loop 13
	} {
		v.add(parse(t, s))
	}
	if mv, n := v.median(); mv != 3060 || n != 5 {
		t.Errorf("got %d mV of %d publishes, want 3060 of 5", mv, n)
	}
	v.add(parse(t, "0a000000000000000000007c8b08")) // 1390 mV, loop 0: the oldest (4460) goes
	if mv, n := v.median(); mv != 2870 || n != 5 {
		t.Errorf("after a sixth: got %d mV of %d publishes, want 2870 of 5", mv, n)
	}
}
