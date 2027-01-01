// Package specdiff_test compares Go rules with the Lean executable of the proved rules (spec/lean/Sleep.lean).
package specdiff_test

import (
	"bytes"
	"cmp"
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/advert"

	"github.com/cr2007/stillboard/buttons"
	"github.com/cr2007/stillboard/display"
)

type press struct {
	Rule  string `json:"rule"`
	Known int    `json:"known"`
	Count int    `json:"count"`
	Down  bool   `json:"down"`
}

// feed gives the number of actions of the Tracker for count p.Count after the release of count p.Known, button 1.
func feed(p press) int {
	tr, t0 := &buttons.Tracker{}, time.Now()
	report := func(src buttons.Source, loop, count int, down bool) int {
		data := make([]byte, 11)
		data[0] = byte(1 | count<<3)
		if down {
			data[0] |= 0x80
		}
		return len(tr.Feed(buttons.Report{Source: src, At: t0.Add(time.Duration(loop) * time.Second),
			Advert: advert.Advertisement{Format: advert.FormatV1, LoopCounter: loop, DynamicData: data}}))
	}
	report(buttons.Link, 0, p.Known, false)
	return report(buttons.Advert, 1, p.Count, p.Down)
}

// lean gives the results of the Lean rules for cases.
func lean(t *testing.T, cases any, n int) []int {
	t.Helper()
	bin, err := exec.LookPath(cmp.Or(os.Getenv("LEAN"), "lean"))
	if err != nil && os.Getenv("LEAN") != "" {
		t.Fatal(err)
	}
	if err != nil {
		t.Skip("no lean binary")
	}
	in, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "--run", "../../spec/lean/Sleep.lean")
	cmd.Stdin, cmd.Stderr = bytes.NewReader(in), os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var want []int
	if err := json.Unmarshal(out, &want); err != nil || len(want) != n {
		t.Fatalf("%d results for %d cases: %v", len(want), n, err)
	}
	return want
}

// TestPressRule runs each input of the press rule: the whole space, so no random draw can miss a case.
func TestPressRule(t *testing.T) {
	var cases []press
	for known := range 16 {
		for count := range 16 {
			cases = append(cases, press{"press", known, count, false}, press{"press", known, count, true})
		}
	}
	want := lean(t, cases, len(cases))
	for i, p := range cases {
		if got := feed(p); got != want[i] {
			t.Errorf("%+v: Go gives %d actions, Lean %d", p, got, want[i])
		}
	}
}

type silent struct {
	Rule  string `json:"rule"`
	Sleep int    `json:"sleep"` // seconds
	Hold  int    `json:"hold"`  // milliseconds
}

// TestSilentRule compares [display.SilentAfter] on the edges of the 16 bit config values and on random pairs.
func TestSilentRule(t *testing.T) {
	edges := []int{0, 1, 29, 30, 31, 59, 60, 61, 119, 120, 121, 15000, 30000, 30001, 60000, math.MaxUint16}
	var cases []silent
	for _, s := range edges {
		for _, h := range edges {
			cases = append(cases, silent{"silent", s, h})
		}
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		cases = append(cases, silent{"silent", r.IntN(math.MaxUint16 + 1), r.IntN(math.MaxUint16 + 1)},
			silent{"silent", r.IntN(100), r.IntN(math.MaxUint16 + 1)}) // short sleeps: near the 3 min floor
	}
	want, over, floor := lean(t, cases, len(cases)), 0, 0
	for i, c := range cases {
		got := display.SilentAfter(time.Duration(c.Sleep)*time.Second, time.Duration(c.Hold)*time.Millisecond)
		if got.Milliseconds() != int64(want[i]) {
			t.Fatalf("%+v: Go gives %v, Lean %d ms", c, got, want[i])
		}
		switch {
		case want[i] > 180000:
			over++
		case c.Sleep > 0:
			floor++
		}
	}
	// a case over the floor tests the formula, a sleeping panel on the floor tests the max
	if over < 1000 || floor < 100 {
		t.Fatalf("%d cases over 3 min and %d sleeping cases at 3 min: too few", over, floor)
	}
}
