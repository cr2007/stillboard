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
		`not json`: "",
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
	if c, err := f.Get(); err != nil || !reflect.DeepEqual(c, Default()) {
		t.Fatalf("removed: %+v %v", c, err)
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

func TestParseTrailing(t *testing.T) {
	for _, in := range []string{`{} junk`, `{"views":[]}{"alerts":{}}`} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: want error", in)
		}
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
	if err != nil || want.Display.Mode != "held" || want.Views != nil {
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
	blocker := filepath.Join(d, "f")
	os.WriteFile(blocker, nil, 0o644)
	f := &File{Path: filepath.Join(blocker, "config.json")} // ENOTDIR, not "not exist"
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
