package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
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

// A newer program can give a field another form or another range. This build then keeps its own default for that field
// alone, and each other value of the person. A build that is out cannot get this rule later.
func TestNewerFileLosesOnlyTheChangedField(t *testing.T) {
	t.Parallel()
	const file = `{"version":2,"alerts":{"chirp":false,"gap_min":10,"volume":25},"board":{"mask_secrets":false},"app":{"theme":"dark"},` +
		`"display":{"mode":"held","refresh_gap_s":90,"full_after":9,"full_share":0.4,"tick_min":30,"sleep_gate":false},` +
		`"views":[{"name":"mashup","on":true,"show":["stocks","repos","contributions","agents"]},{"name":"agents","on":false},` +
		`{"name":"repos","on":true,"private":true,"active_days":14},{"name":"contributions","on":true},` +
		`{"name":"stocks","on":true,"tickers":["AAPL"],"fetch_at":"07:15"}]}`
	want, err := Parse([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	strict, err := Parse([]byte(strings.Replace(file, "2", "1", 1))) // the same file in version 1
	if strict.Version = 2; err != nil || !reflect.DeepEqual(strict, want) {
		t.Fatalf("version 2 gives %+v, version 1 gives %+v, %v", want, strict, err)
	}
	junk := []any{nil, true, -7.5, 1e9, "x", []any{"x", 1}, map[string]any{"a": 1}}
	// try puts each junk value at key of the part that at gives, and checks that reset(want) is what stays.
	try := func(name string, at func(map[string]any) map[string]any, key string, reset func(*Config)) {
		for _, j := range junk {
			var m map[string]any
			if err := json.Unmarshal([]byte(file), &m); err != nil {
				t.Fatal(err)
			}
			at(m)[key] = j
			b, _ := json.Marshal(m)
			got, err := Parse(b)
			if err != nil {
				t.Errorf("%s = %v: %v", name, j, err)
				continue
			}
			if r := validConfig(got); r != "" {
				t.Errorf("%s = %v: bad %s", name, j, r)
			}
			lost := want
			lost.Views = slices.Clone(want.Views)
			reset(&lost)
			reset(&got) // the field itself can keep a junk value that is in its range
			if !reflect.DeepEqual(got, lost) {
				t.Errorf("%s = %v: another value is lost\n got %+v\nwant %+v", name, j, got, lost)
			}
		}
	}
	// Step 1: the fields of alerts, display, board and app.
	part := reflect.TypeFor[Config]()
	for i := range part.NumField() {
		if part.Field(i).Type.Kind() != reflect.Struct {
			continue
		}
		sec := part.Field(i)
		for j := range sec.Type.NumField() {
			key := jsonName(sec.Type.Field(j))
			try(jsonName(sec)+"."+key, func(m map[string]any) map[string]any { return m[jsonName(sec)].(map[string]any) }, key,
				func(c *Config) { reflect.ValueOf(c).Elem().Field(i).Field(j).SetZero() })
		}
	}
	// Step 2: the settings of each view. The view falls back as a whole, but it stays on and in its place.
	for i, v := range want.Views {
		for _, key := range []string{"private", "active_days", "tickers", "fetch_at", "show", "new_field"} {
			try(fmt.Sprintf("%s.%s", v.Name, key), func(m map[string]any) map[string]any { return m["views"].([]any)[i].(map[string]any) }, key,
				func(c *Config) { c.Views[i] = View{Name: c.Views[i].Name, On: c.Views[i].On} })
		}
	}
	// Step 3: the same view two times. The first one counts.
	var twice map[string]any
	_ = json.Unmarshal([]byte(file), &twice)
	twice["views"] = append(twice["views"].([]any), map[string]any{"name": "repos", "on": false})
	b, _ := json.Marshal(twice)
	if got, err := Parse(b); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("repos twice: %+v, %v", got, err)
	}
}

// A program refuses an unknown field in a file of its own [Version], and then runs on its defaults (that happened with
// tick_min). So a new or renamed field after a release needs a higher Version, which older programs read as "newer".
func TestNewFieldRaisesVersion(t *testing.T) {
	t.Parallel()
	fields := map[int]string{1: "alerts.chirp alerts.gap_min alerts.volume app.theme board.mask_secrets display.full_after " +
		"display.full_share display.mode display.refresh_gap_s display.sleep_gate display.tick_min version views " +
		"views[].active_days views[].fetch_at views[].name views[].on views[].private views[].show views[].tickers"}
	if got := strings.Join(slices.Sorted(maps.Keys(codeDefaults())), " "); got != fields[Version] {
		t.Errorf("the fields of version %d changed: raise Version and add its fields here\n got %s\nwant %s", Version, got, fields[Version])
	}
}
