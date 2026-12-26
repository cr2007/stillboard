package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// Class: a config file that the app reads wrong (see docs/bug-classes.md).
// Rule: Parse takes any bytes and gives an error or a config with every value in its range, which encodes and parses
// back to itself. File.Get keeps the last good config for any bad, missing or unreadable file, and reports a bad
// change once.

// validConfig gives the first broken range rule of c, or "".
func validConfig(c Config) string {
	d, a := c.Display, c.Alerts
	switch {
	case d.Mode != "per_update" && d.Mode != "held":
		return "display.mode"
	case d.RefreshGapS < 0 || d.RefreshGapS > 3600:
		return "display.refresh_gap_s"
	case d.FullAfter < 0 || d.FullAfter > 100:
		return "display.full_after"
	case !(d.FullShare >= 0 && d.FullShare <= 1):
		return "display.full_share"
	case !slices.Contains([]int{1, 5, 10}, a.GapMin):
		return "alerts.gap_min"
	case a.Volume < 1 || a.Volume > 50:
		return "alerts.volume"
	case !slices.Contains([]string{"light", "dark", "system"}, c.App.Theme):
		return "app.theme"
	case len(c.Views) != len(ViewNames) || !slices.ContainsFunc(c.Views, func(v View) bool { return v.On }):
		return "views"
	}
	for i, v := range c.Views {
		if !slices.Contains(ViewNames, v.Name) || slices.ContainsFunc(c.Views[:i], func(w View) bool { return w.Name == v.Name }) {
			return "views: name"
		}
		if v.Name == "repos" && (v.ActiveDays < 1 || v.ActiveDays > 365) || len(v.Tickers) > 6 ||
			v.Name == "mashup" && len(v.Show) != 4 || v.Name == "stocks" && v.FetchAt == "" {
			return "views: " + v.Name
		}
	}
	return ""
}

func FuzzConfigParse(f *testing.F) {
	f.Add([]byte(`{"alerts":{"gap_min":2}}`))                          // 3e574a6: gap_min is 1, 5 or 10
	f.Add([]byte(`{"display":{"refresh_gap_s":9223372036854775807}}`)) // 3e574a6: capped numbers
	f.Add([]byte(`{} junk`))                                           // 75037da: data after the value
	f.Add([]byte(`{"views":[]}{"alerts":{}}`))
	f.Add([]byte(`{"views":[{"name":"stocks","on":true,"tickers":["AAPL","RELIANCE.BSE"],"fetch_at":"06:30"},{"name":"mashup","show":["agents","repos","stocks","contributions"]}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := Parse(b)
		if err != nil {
			if !reflect.DeepEqual(c, Config{}) {
				t.Fatalf("Parse(%q) gave an error and a config", b)
			}
			return
		}
		if r := validConfig(c); r != "" {
			t.Fatalf("Parse(%q) took a bad %s: %+v", b, r, c)
		}
		out, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if c2, err := Parse(out); err != nil || !reflect.DeepEqual(c2, c) {
			t.Fatalf("Parse(%q) = %+v; again from %s = %+v, %v", b, c, out, c2, err)
		}
	})
}

func TestFileProp(t *testing.T) {
	goods := [][]byte{[]byte(`{"views":null,"display":{"mode":"held"}}`), []byte(`{"alerts":{"volume":20}}`), []byte(`{}`)}
	bads := [][]byte{[]byte(`{"display":{"mode":"he`), []byte(`{"alerts":{"gap_min":2}}`), []byte(`{} junk`), nil}
	rapid.Check(t, func(t *rapid.T) {
		p := filepath.Join(os.TempDir(), "stillboard-config-prop", rapid.StringMatching(`[a-z]{12}`).Draw(t, "dir"), "config.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(filepath.Dir(p))
		f := &File{Path: p}
		good, changed, mod := Default(), false, time.Unix(1_800_000_000, 0)
		exists, goneOnce := false, false // the last Get read a file; one Get found it missing and kept the old settings (A56)
		write := func(b []byte) {
			os.RemoveAll(p)
			if err := os.WriteFile(p, b, 0o600); err != nil {
				t.Fatal(err)
			}
			mod = mod.Add(time.Second) // a real edit: a new mod time
			os.Chtimes(p, mod, mod)
			changed = true
		}
		t.Repeat(map[string]func(*rapid.T){
			"good":  func(t *rapid.T) { write(rapid.SampledFrom(goods).Draw(t, "good")) },
			"bad":   func(t *rapid.T) { write(rapid.SampledFrom(bads).Draw(t, "bad")) },
			"gone":  func(t *rapid.T) { os.RemoveAll(p); changed = true },
			"stale": func(t *rapid.T) { f.Stale(); changed = true }, // the next Get reads the file again
			"dir": func(t *rapid.T) { // Stat works, ReadFile fails
				os.RemoveAll(p)
				os.Mkdir(p, 0o700)
				changed = true
			},
			"get": func(t *rapid.T) {
				c, err := f.Get()
				st, serr := os.Stat(p)
				switch {
				case serr != nil: // missing: the old settings once, then the defaults
					if exists && !goneOnce {
						goneOnce = true
					} else {
						good, exists = Default(), false
					}
					if err != nil || !reflect.DeepEqual(c, good) {
						t.Fatalf("missing file: %+v, %v", c, err)
					}
				case st.IsDir(): // unreadable: the last good config and an error at each Get
					goneOnce = false
					if err == nil || !reflect.DeepEqual(c, good) {
						t.Fatalf("unreadable file: %+v, %v", c, err)
					}
				case changed:
					goneOnce, exists = false, true
					b, _ := os.ReadFile(p)
					want, perr := Parse(b)
					if perr == nil {
						good = want
					}
					if (err == nil) != (perr == nil) || !reflect.DeepEqual(c, good) {
						t.Fatalf("changed file %q: %+v, %v; want %+v", b, c, err, good)
					}
				default: // no change: the same config, no error again
					goneOnce = false
					if err != nil || !reflect.DeepEqual(c, good) {
						t.Fatalf("unchanged file: %+v, %v; want %+v", c, err, good)
					}
				}
				if st == nil || !st.IsDir() {
					changed = false
				}
			},
		})
	})
}

// TestFilePropExamples holds the inputs of the fix commits: a read error at each Get (ad27b30), and a good config
// with "views": null kept over a bad file (75037da).
func TestFilePropExamples(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	f := &File{Path: p}
	os.Mkdir(p, 0o700)
	for i := range 2 {
		if _, err := f.Get(); err == nil {
			t.Fatalf("Get %d of an unreadable file: no error", i)
		}
	}
	os.Remove(p)
	os.WriteFile(p, []byte(`{"views":null,"display":{"mode":"held"}}`), 0o600)
	good, err := f.Get()
	os.WriteFile(p, []byte(`{"display":{"mode":"he`), 0o600)
	if c, err2 := f.Get(); err != nil || err2 == nil || !reflect.DeepEqual(c, good) || c.Display.Mode != "held" {
		t.Fatalf("bad file after a good one: %+v, %v", c, err2)
	}
}
