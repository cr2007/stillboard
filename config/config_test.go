package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

const specJSON = `{
  "views": [{ "name": "agents", "on": true }],
  "alerts": { "chirp": true, "gap_min": 5, "volume": 10 },
  "display": { "mode": "per_update", "refresh_gap_s": 30, "full_after": 5, "full_share": 0.2 },
  "board": { "mask_secrets": true },
  "app": { "theme": "system" }
}`

func TestDefault(t *testing.T) {
	c, err := Parse([]byte(specJSON))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c, Default()) {
		t.Fatalf("got %+v want %+v", c, Default())
	}
}

func TestParseMissingFields(t *testing.T) {
	c, err := Parse([]byte(`{"display":{"mode":"held"}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.Display.Mode = "held"
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("got %+v want %+v", c, want)
	}
}

func TestParseInvalid(t *testing.T) {
	for in, sub := range map[string]string{
		`{"display":{"mode":"sometimes"}}`:                  "display.mode",
		`{"alerts":{"chrip":true}}`:                         "chrip",
		`{"display":{"full_share":1.5}}`:                    "full_share",
		`{"battery":{"chemistry":5}}`:                       "battery",
		`{"alerts":{"volume":0}}`:                           "alerts.volume",
		`{"alerts":{"volume":"loud"}}`:                      "alerts.volume",
		`{"display":{"refresh_gap_s":-1}}`:                  "refresh_gap_s",
		`{"display":{"full_after":-1}}`:                     "full_after",
		`{"alerts":{"gap_min":-1}}`:                         "gap_min",
		`{"app":{"theme":"blue"}}`:                          "app.theme",
		`{"app":{"theme":""}}`:                              "app.theme",
		`{"alerts":{"gap_min":0}}`:                          "gap_min",
		`{"alerts":{"gap_min":7}}`:                          "gap_min",
		`{"display":{"refresh_gap_s":3601}}`:                "refresh_gap_s",
		`{"display":{"full_after":101}}`:                    "full_after",
		`{"display":{"refresh_gap_s":9223372036854775807}}`: "refresh_gap_s",
		`not json`:                  "",
		`{} junk`:                   "data after the JSON value",
		`{"views":[]}{"alerts":{}}`: "data after the JSON value",
	} {
		_, err := Parse([]byte(in))
		if err == nil || !strings.Contains(err.Error(), sub) {
			t.Errorf("%s: err %v, want %q", in, err, sub)
		}
	}
}

func TestFileGet(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	f := &File{Path: p}
	if c, err := f.Get(); err != nil || !reflect.DeepEqual(c, Default()) {
		t.Fatalf("missing: %+v %v", c, err)
	}
	os.WriteFile(p, []byte(`{"display":{"mode":"held"}}`), 0o644)
	if c, err := f.Get(); err != nil || c.Display.Mode != "held" {
		t.Fatalf("held: %+v %v", c, err)
	}
	os.WriteFile(p, []byte(`{"display":{"mode":"x"}}`), 0o644)
	if c, err := f.Get(); err == nil || c.Display.Mode != "held" {
		t.Fatalf("bad: %+v %v", c, err)
	}
	if c, err := f.Get(); err != nil || c.Display.Mode != "held" {
		t.Fatalf("again: %+v %v", c, err)
	}
	os.Remove(p)
	if c, err := f.Get(); err != nil || c.Display.Mode != "held" {
		t.Fatalf("removed for one read (an editor moves the file): %+v %v", c, err) // A56
	}
	os.WriteFile(p, []byte(`{"display":{"mode":"held"}}`), 0o644)
	if c, err := f.Get(); err != nil || c.Display.Mode != "held" {
		t.Fatalf("the file came back: %+v %v", c, err)
	}
	os.Remove(p)
	if c, err := f.Get(); err != nil || c.Display.Mode != "held" {
		t.Fatalf("a file that came back and went again: %+v %v", c, err)
	}
	if c, err := f.Get(); err != nil || !reflect.DeepEqual(c, Default()) {
		t.Fatalf("removed for two reads: %+v %v", c, err)
	}
	os.WriteFile(p, []byte(`{"display":{"mode":"held"}}`), 0o644)
	f.Get()
	f.Stale() // the app wrote the file
	os.Remove(p)
	if c, err := f.Get(); err != nil || c.Display.Mode != "held" {
		t.Fatalf("removed for one read after Stale: %+v %v", c, err)
	}
}

func TestPath(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	t.Setenv("XDG_CONFIG_HOME", "/x")
	p, err := Path()
	if err != nil || p != "/x/stillboard/config.json" {
		t.Fatalf("%q %v", p, err)
	}
}

func TestFileGetBadKeepsGood(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	f := &File{Path: p}
	os.WriteFile(p, []byte(`{"display":{"mode":"he`), 0o644)
	if c, err := f.Get(); err == nil || !reflect.DeepEqual(c, Default()) {
		t.Fatalf("first bad: %+v %v", c, err)
	}
	os.WriteFile(p, []byte(`{"views":null,"display":{"mode":"held"}}`), 0o644)
	want, err := f.Get()
	if err != nil || want.Display.Mode != "held" || !reflect.DeepEqual(want.Views, Default().Views) {
		t.Fatalf("good: %+v %v", want, err)
	}
	os.WriteFile(p, []byte(`{"display":{"mode":"he`), 0o644)
	if c, err := f.Get(); err == nil || !reflect.DeepEqual(c, want) {
		t.Fatalf("truncated: %+v %v", c, err)
	}
	if c, err := f.Get(); err != nil || !reflect.DeepEqual(c, want) {
		t.Fatalf("again: %+v %v", c, err)
	}
	os.WriteFile(p, []byte(`{"display":{"mode":"per_update"},"alerts":{"volume":20}}`), 0o644)
	if c, err := f.Get(); err != nil || c.Alerts.Volume != 20 {
		t.Fatalf("reload: %+v %v", c, err)
	}
}

func TestFileGetReadErrorRetried(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.Mkdir(p, 0o755); err != nil { // Stat works, ReadFile fails
		t.Fatal(err)
	}
	f := &File{Path: p}
	for i := 0; i < 2; i++ {
		if _, err := f.Get(); err == nil {
			t.Fatalf("try %d: want read error", i)
		}
	}
	os.Remove(p)
	os.WriteFile(p, []byte(`{"display":{"mode":"held"}}`), 0o644)
	if c, err := f.Get(); err != nil || c.Display.Mode != "held" {
		t.Fatalf("after fix: %+v %v", c, err)
	}
}

func TestFileGetStatErrorOnce(t *testing.T) {
	d := t.TempDir()
	f := &File{Path: filepath.Join(d, "a\x00b")} // EINVAL on every OS, not "not exist"
	if _, err := f.Get(); err == nil {
		t.Fatal("first: want stat error")
	}
	if _, err := f.Get(); err != nil {
		t.Fatalf("second: want no repeat, got %v", err)
	}
}

func TestFileGetModTimeOnly(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	f := &File{Path: p}
	t1 := time.Now().Add(-time.Hour)
	os.WriteFile(p, []byte(`{"alerts":{"gap_min":1}}`), 0o644)
	os.Chtimes(p, t1, t1)
	if c, err := f.Get(); err != nil || c.Alerts.GapMin != 1 {
		t.Fatalf("first: %+v %v", c, err)
	}
	os.WriteFile(p, []byte(`{"alerts":{"gap_min":5}}`), 0o644) // same size
	os.Chtimes(p, t1.Add(time.Minute), t1.Add(time.Minute))
	if c, err := f.Get(); err != nil || c.Alerts.GapMin != 5 {
		t.Fatalf("same size, new mod time: %+v %v", c, err)
	}
}

func TestParseTheme(t *testing.T) {
	for _, th := range []string{"light", "dark", "system"} {
		c, err := Parse([]byte(`{"app":{"theme":"` + th + `"}}`))
		if err != nil || c.App.Theme != th {
			t.Fatalf("%s: got %q, %v", th, c.App.Theme, err)
		}
	}
	if c, _ := Parse([]byte(`{}`)); c.App.Theme != "system" {
		t.Fatalf("no app group: got %q", c.App.Theme)
	}
}

func TestParseViews(t *testing.T) {
	c, err := Parse([]byte(`{"views":[
		{"name":"stocks","on":true,"tickers":["AAPL","RELIANCE.BSE"],"fetch_at":"07:30"},
		{"name":"repos","on":true,"private":true,"active_days":7},
		{"name":"mashup","on":false,"show":["stocks","agents","repos","contributions"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []View{
		{Name: "stocks", On: true, Tickers: []string{"AAPL", "RELIANCE.BSE"}, FetchAt: "07:30"},
		{Name: "repos", On: true, Private: true, ActiveDays: 7},
		{Name: "mashup", Show: []string{"stocks", "agents", "repos", "contributions"}},
		{Name: "agents"}, // missing views come last, off
		{Name: "contributions"},
	}
	if !reflect.DeepEqual(c.Views, want) {
		t.Fatalf("views %+v\nwant %+v", c.Views, want)
	}
}

func TestParseViewDefaults(t *testing.T) {
	c, err := Parse([]byte(`{"views":[{"name":"repos","on":false},{"name":"stocks"},{"name":"mashup"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []View{
		{Name: "repos", ActiveDays: 30},
		{Name: "stocks", FetchAt: "06:00"},
		{Name: "mashup", Show: []string{"agents", "contributions", "repos", "stocks"}},
		{Name: "agents", On: true}, // no view is on: agents stays on
		{Name: "contributions"},
	}
	if !reflect.DeepEqual(c.Views, want) {
		t.Fatalf("views %+v\nwant %+v", c.Views, want)
	}
}

func TestDefaultViews(t *testing.T) {
	want := []View{
		{Name: "agents", On: true},
		{Name: "contributions"},
		{Name: "repos", ActiveDays: 30},
		{Name: "stocks", FetchAt: "06:00"},
		{Name: "mashup", Show: []string{"agents", "contributions", "repos", "stocks"}},
	}
	if got := Default().Views; !reflect.DeepEqual(got, want) {
		t.Fatalf("default views %+v\nwant %+v", got, want)
	}
	for _, in := range []string{`{"views":null}`, `{"views":[]}`, `{"views":[{"name":"agents"}]}`} {
		if c, err := Parse([]byte(in)); err != nil || !reflect.DeepEqual(c.Views, want) {
			t.Errorf("%s: %+v %v", in, c.Views, err)
		}
	}
}

func TestParseViewsInvalid(t *testing.T) {
	for in, sub := range map[string]string{
		`{"views":[{"name":"weather","on":true}]}`:                                  `views: unknown view "weather"`,
		`{"views":[{"name":"agents"},{"name":"agents"}]}`:                           `views: "agents" is in the list twice`,
		`{"views":[{"name":"agents","colour":1}]}`:                                  "colour",
		`{"views":[{"name":"agents","private":true}]}`:                              "views: private is only for repos",
		`{"views":[{"name":"stocks","active_days":5}]}`:                             "views: active_days is only for repos",
		`{"views":[{"name":"repos","tickers":["A"]}]}`:                              "views: tickers is only for stocks",
		`{"views":[{"name":"repos","fetch_at":"06:00"}]}`:                           "views: fetch_at is only for stocks",
		`{"views":[{"name":"stocks","show":["agents"]}]}`:                           "views: show is only for mashup",
		`{"views":[{"name":"repos","active_days":366}]}`:                            "views: repos active_days must be 1 to 365",
		`{"views":[{"name":"repos","active_days":-1}]}`:                             "views: repos active_days must be 1 to 365",
		`{"views":[{"name":"stocks","tickers":["A","B","C","D","E","F","G"]}]}`:     "views: stocks can have at most 6 tickers",
		`{"views":[{"name":"stocks","tickers":["aapl"]}]}`:                          `views: stocks ticker "aapl"`,
		`{"views":[{"name":"stocks","tickers":["A&B"]}]}`:                           `views: stocks ticker "A&B"`,
		`{"views":[{"name":"stocks","tickers":[""]}]}`:                              `views: stocks ticker ""`,
		`{"views":[{"name":"stocks","tickers":["AAPL","AAPL"]}]}`:                   `views: stocks ticker "AAPL" is in the list twice`,
		`{"views":[{"name":"stocks","fetch_at":"6:00"}]}`:                           "views: stocks fetch_at must be HH:MM",
		`{"views":[{"name":"stocks","fetch_at":"24:00"}]}`:                          "views: stocks fetch_at must be HH:MM",
		`{"views":[{"name":"mashup","show":["agents","repos","stocks"]}]}`:          "views: mashup show must name 4 views",
		`{"views":[{"name":"mashup","show":["agents","repos","stocks","mashup"]}]}`: `views: mashup cannot show "mashup"`,
		`{"views":[{"name":"mashup","show":["agents","repos","stocks","repos"]}]}`:  `views: mashup shows "repos" twice`,
		`{"views":[{"name":"mashup","show":["agents","repos","stocks","clock"]}]}`:  `views: mashup cannot show "clock"`,
	} {
		_, err := Parse([]byte(in))
		if err == nil || !strings.Contains(err.Error(), sub) {
			t.Errorf("%s: err %v, want %q", in, err, sub)
		}
	}
}

// WriteFile replaces the file in one rename, with mode 0600, and leaves no temp file.
func TestWriteFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "config.json")
	for _, b := range []string{"first", "second"} {
		if err := WriteFile(p, []byte(b)); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(p); err != nil || string(got) != b {
			t.Fatalf("file holds %q, %v; want %q", got, err, b)
		}
	}
	if st, err := os.Stat(p); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, %v; want 0600", st.Mode(), err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "sub", "*.tmp")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}
