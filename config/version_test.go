package config

import (
	"os"
	"slices"
	"testing"
)

// The config files of older builds (main at 6d71f3d, and PR 38 with tick_min) load with their values; with no
// sleep_gate, the gate stays on.
func TestOldFilesLoad(t *testing.T) {
	t.Parallel()
	for file, tick := range map[string]int{"config-main-6d71f3d.json": 5, "config-pr38.json": 30} {
		b, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		c, err := Parse(b)
		if err != nil {
			t.Fatal(file, err)
		}
		want := Display{Mode: "held", RefreshGapS: 90, FullAfter: 9, FullShare: 0.4, TickMin: tick, SleepGate: true}
		if c.Version != 1 || c.Display != want || c.Alerts != (Alerts{GapMin: 10, Volume: 25}) || c.Board.MaskSecrets || c.App.Theme != "dark" {
			t.Errorf("%s: %+v", file, c)
		}
		if r, s := c.Views[2], c.Views[3]; !r.On || r.ActiveDays != 14 || !slices.Equal(s.Tickers, []string{"AAPL", "RELIANCE.BSE"}) {
			t.Errorf("%s: views %+v", file, c.Views)
		}
	}
}

// A file of a newer version keeps its known fields; the same version stays strict.
func TestNewerVersion(t *testing.T) {
	t.Parallel()
	const rest = `"new_part":{"a":1},"display":{"mode":"held","new_field":2},"views":[{"name":"clock","on":true},` +
		`{"name":"mashup","on":true,"show":["clock","agents","repos","stocks"]}]}`
	c, err := Parse([]byte(`{"version":2,` + rest))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Newer() || c.Display.Mode != "held" || c.Views[0].Name != "mashup" || !slices.Equal(c.Views[0].Show, ViewNames[:4]) {
		t.Errorf("newer: %+v", c)
	}
	for _, v := range []string{``, `"version":1,`, `"version":0,`} {
		if _, err := Parse([]byte(`{` + v + rest)); err == nil {
			t.Errorf("%q takes unknown fields", v)
		}
	}
}
