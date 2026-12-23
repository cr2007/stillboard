// Package specdiff_test compares Go rules with the Lean executable of the proved rules (spec/lean/Sleep.lean).
package specdiff_test

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/advert"

	"github.com/cr2007/stillboard/buttons"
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

// TestPressRule runs each input of the press rule: the whole space, so no random draw can miss a case.
func TestPressRule(t *testing.T) {
	lean, err := exec.LookPath(cmp.Or(os.Getenv("LEAN"), "lean"))
	if err != nil {
		t.Skip("no lean binary")
	}
	var cases []press
	for known := range 16 {
		for count := range 16 {
			cases = append(cases, press{"press", known, count, false}, press{"press", known, count, true})
		}
	}
	in, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(lean, "--run", "../../spec/lean/Sleep.lean")
	cmd.Stdin, cmd.Stderr = bytes.NewReader(in), os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var want []int
	if err := json.Unmarshal(out, &want); err != nil || len(want) != len(cases) {
		t.Fatalf("%d results for %d cases: %v", len(want), len(cases), err)
	}
	for i, p := range cases {
		if got := feed(p); got != want[i] {
			t.Errorf("%+v: Go gives %d actions, Lean %d", p, got, want[i])
		}
	}
}
