// Package config loads config.json with defaults and reloads it when it changes.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// Config is the content of config.json.
type Config struct {
	Version int     `json:"version"` // the form of the file: [Version]; missing means 1
	Views   []View  `json:"views"`
	Alerts  Alerts  `json:"alerts"`
	Display Display `json:"display"`
	Board   Board   `json:"board"`
	App     App     `json:"app"`
}

// Version is the form of config.json that this program writes.
const Version = 1

// NewerText says why this program does not write a config file of a higher [Version].
const NewerText = "config made by a newer stillboard; read only"

// Newer reports whether the file of c has a higher [Version] than this program writes.
func (c Config) Newer() bool { return c.Version > Version }

// View is one board view and its settings. A field is only for the view in its comment.
type View struct {
	Name       string   `json:"name"` // agents, contributions, repos, stocks or mashup
	On         bool     `json:"on"`
	Private    bool     `json:"private,omitempty"`     // repos: show private repositories
	ActiveDays int      `json:"active_days,omitempty"` // repos: pushed in the last N days, 1 to 365
	Tickers    []string `json:"tickers,omitempty"`     // stocks: 0 to 6 symbols, as the source writes them
	FetchAt    string   `json:"fetch_at,omitempty"`    // stocks: local time of the daily fetch, HH:MM
	Show       []string `json:"show,omitempty"`        // mashup: the 4 views of the quadrants, row by row
}

// ViewNames are the known view names in their default order.
var ViewNames = []string{"agents", "contributions", "repos", "stocks", "mashup"}

// quadViews are the views that a mashup quadrant can show: all but mashup.
var quadViews = ViewNames[:4]

// Alerts holds the chirp settings.
type Alerts struct {
	Chirp  bool `json:"chirp"`
	GapMin int  `json:"gap_min"` // the shortest time between two chirps in minutes: 1, 5 or 10
	Volume int  `json:"volume"`  // 1 to 50
}

// Display holds the send and refresh settings of the display.
type Display struct {
	Mode        string  `json:"mode"`          // per_update (a link for each send) or held (one link)
	RefreshGapS int     `json:"refresh_gap_s"` // the shortest time between two sends in seconds, 0 to 3600
	FullAfter   int     `json:"full_after"`    // a full refresh after this many partial ones, 0 to 100 (0: never)
	FullShare   float64 `json:"full_share"`    // a change of more than this share of pixels gets a full refresh
	TickMin     int     `json:"tick_min"`      // the minutes between two updates of the times, 5 to 60
	SleepGate   bool    `json:"sleep_gate"`    // wait for a sleeping panel to wake before a send; false is the kill switch
}

// App holds the settings of the desktop app.
type App struct {
	Theme string `json:"theme"` // light, dark or system
}

// Board holds the settings of the agent board.
type Board struct {
	MaskSecrets bool `json:"mask_secrets"`
}

// Default returns the built-in config.
func Default() Config {
	return Config{
		Version: Version,
		Views:   defaultViews(),
		Alerts:  Alerts{Chirp: true, GapMin: 5, Volume: 10},
		Display: Display{Mode: "per_update", RefreshGapS: 30, FullAfter: 5, FullShare: 0.2, TickMin: 5, SleepGate: true},
		Board:   Board{MaskSecrets: true},
		App:     App{Theme: "system"},
	}
}

// defaultViews gives every known view with its defaults: agents on, the others off.
func defaultViews() []View {
	vs := make([]View, len(ViewNames))
	for i, n := range ViewNames {
		vs[i] = withDefaults(View{Name: n, On: n == "agents"})
	}
	return vs
}

// withDefaults fills the empty fields of v that have a default.
func withDefaults(v View) View {
	switch v.Name {
	case "repos":
		if v.ActiveDays == 0 {
			v.ActiveDays = 30
		}
	case "stocks":
		if v.FetchAt == "" {
			v.FetchAt = "06:00"
		}
	case "mashup":
		if len(v.Show) == 0 {
			v.Show = slices.Clone(quadViews)
		}
	}
	return v
}

// ticker is a symbol in the form of the source: "AAPL", "RELIANCE.BSE", "BRK-B".
var ticker = regexp.MustCompile(`^[A-Z0-9][A-Z0-9.-]{0,19}$`)

// knownViews gives the views of vs that this program knows, each one once, for a file of a newer [Version]. A view with
// a setting that this program refuses keeps its place and its switch, and gets its default settings.
func knownViews(vs []View) []View {
	var out []View
	for _, v := range vs {
		again := slices.ContainsFunc(out, func(o View) bool { return o.Name == v.Name })
		if again || !slices.Contains(ViewNames, v.Name) {
			continue
		}
		if _, err := checkViews([]View{v}); err != nil {
			v = View{Name: v.Name, On: v.On}
		}
		out = append(out, v)
	}
	return out
}

// checkViews gives vs with the defaults filled and the missing views added at the end, off. When no view is on,
// agents is on. A field that is not for its view is an error.
func checkViews(vs []View) ([]View, error) {
	// Step 1: check each view and fill its defaults.
	var out []View
	seen := map[string]bool{}
	for _, v := range vs {
		if !slices.Contains(ViewNames, v.Name) {
			return nil, fmt.Errorf("views: unknown view %q", v.Name)
		}
		if seen[v.Name] {
			return nil, fmt.Errorf("views: %q is in the list twice", v.Name)
		}
		seen[v.Name] = true
		for _, f := range []struct {
			field, only string
			set         bool
		}{
			{"private", "repos", v.Private}, {"active_days", "repos", v.ActiveDays != 0}, {"tickers", "stocks", v.Tickers != nil},
			{"fetch_at", "stocks", v.FetchAt != ""}, {"show", "mashup", v.Show != nil},
		} {
			if f.set && v.Name != f.only {
				return nil, fmt.Errorf("views: %s is only for %s", f.field, f.only)
			}
		}
		if v.ActiveDays < 0 || v.ActiveDays > 365 { // 0 takes the default
			return nil, fmt.Errorf("views: repos active_days must be 1 to 365")
		}
		if err := checkStocks(v); err != nil {
			return nil, err
		}
		if err := checkShow(v.Show); err != nil {
			return nil, err
		}
		if len(v.Tickers) == 0 {
			v.Tickers = nil // "tickers": [] is no tickers: a save omits it, and views.Set.Sync must not see a change
		}
		out = append(out, withDefaults(v))
	}
	// Step 2: add the missing views, off.
	for _, d := range defaultViews() {
		if !seen[d.Name] {
			d.On = false
			out = append(out, d)
		}
	}
	// Step 3: make sure that one view is on.
	if !slices.ContainsFunc(out, func(v View) bool { return v.On }) {
		out[slices.IndexFunc(out, func(v View) bool { return v.Name == "agents" })].On = true
	}
	return out, nil
}

// checkStocks checks the tickers and fetch_at of v.
func checkStocks(v View) error {
	if len(v.Tickers) > 6 {
		return fmt.Errorf("views: stocks can have at most 6 tickers")
	}
	for i, s := range v.Tickers {
		if !ticker.MatchString(s) {
			return fmt.Errorf("views: stocks ticker %q must be capital letters, digits, \".\" and \"-\"", s)
		}
		if slices.Contains(v.Tickers[:i], s) {
			return fmt.Errorf("views: stocks ticker %q is in the list twice", s)
		}
	}
	if t, err := time.Parse("15:04", v.FetchAt); v.FetchAt != "" && (err != nil || t.Format("15:04") != v.FetchAt) {
		return fmt.Errorf("views: stocks fetch_at must be HH:MM, got %q", v.FetchAt)
	}
	return nil
}

// checkShow checks the mashup list: nil, or 4 different views that are not mashup.
func checkShow(show []string) error {
	if show == nil {
		return nil
	}
	if len(show) != 4 {
		return fmt.Errorf("views: mashup show must name 4 views")
	}
	for i, n := range show {
		if !slices.Contains(quadViews, n) {
			return fmt.Errorf("views: mashup cannot show %q", n)
		}
		if slices.Contains(show[:i], n) {
			return fmt.Errorf("views: mashup shows %q twice", n)
		}
	}
	return nil
}

// Path returns the config file path.
func Path() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "stillboard", "config.json"), nil
}

// Parse decodes b over [Default]. Unknown fields and bad values are errors. In a file of a newer [Version], this
// program ignores what it does not know, and a field with a form or a value that it refuses gets its default.
func Parse(b []byte) (Config, error) {
	// Step 1: decode one JSON value over the defaults.
	c, def := Default(), Default()
	c.Views = nil // json decodes into the old elements of a slice: the defaults of one view would stay on another
	dec := json.NewDecoder(bytes.NewReader(b))
	var head struct {
		Version int `json:"version"`
	}
	newer := json.Unmarshal(b, &head) == nil && head.Version > Version // a bad file fails in the decode below
	if !newer {
		dec.DisallowUnknownFields()
	}
	var form *json.UnmarshalTypeError // json skips such a field and decodes the others
	if err := dec.Decode(&c); err != nil && !(newer && errors.As(err, &form)) {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return Config{}, fmt.Errorf("config: data after the JSON value")
	}
	// Step 2: check the value ranges.
	d, a := &c.Display, &c.Alerts
	for _, r := range []struct {
		bad   bool
		rule  string
		reset func()
	}{
		{d.Mode != "per_update" && d.Mode != "held", fmt.Sprintf("display.mode must be per_update or held, got %q", d.Mode),
			func() { d.Mode = def.Display.Mode }},
		{d.RefreshGapS < 0 || d.RefreshGapS > 3600, "display.refresh_gap_s must be 0 to 3600",
			func() { d.RefreshGapS = def.Display.RefreshGapS }},
		{d.FullAfter < 0 || d.FullAfter > 100, "display.full_after must be 0 to 100",
			func() { d.FullAfter = def.Display.FullAfter }},
		{d.TickMin < 5 || d.TickMin > 60, "display.tick_min must be 5 to 60",
			func() { d.TickMin = def.Display.TickMin }},
		{a.GapMin != 1 && a.GapMin != 5 && a.GapMin != 10, "alerts.gap_min must be 1, 5 or 10",
			func() { a.GapMin = def.Alerts.GapMin }},
		{d.FullShare < 0 || d.FullShare > 1, "display.full_share must be 0 to 1",
			func() { d.FullShare = def.Display.FullShare }},
		{c.App.Theme != "light" && c.App.Theme != "dark" && c.App.Theme != "system",
			fmt.Sprintf("app.theme must be light, dark or system, got %q", c.App.Theme),
			func() { c.App.Theme = def.App.Theme }},
		{a.Volume < 1 || a.Volume > 50, "alerts.volume must be 1 to 50",
			func() { a.Volume = def.Alerts.Volume }},
	} {
		if r.bad && !newer {
			return Config{}, errors.New("config: " + r.rule)
		}
		if r.bad {
			r.reset()
		}
	}
	// Step 3: check the views and fill their defaults.
	c.Version = max(c.Version, Version) // 0 is a missing version
	if newer {
		c.Views = knownViews(c.Views)
	}
	vs, err := checkViews(c.Views)
	if err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	c.Views = vs
	return c, nil
}

// File holds the last good config of one file. It is not safe for concurrent use. [File.Get] reads the file again
// when its size or mod time changes.
type File struct {
	Path string

	good    Config // Version 0: none yet
	size    int64
	mod     time.Time
	onDisk  bool // the last read found a file
	statErr bool // a stat error was reported and the file has not been seen since
	gone    bool // one read found the file missing and gave the last good config
}

// Get gives the last good config. A file that is missing for one read keeps it; a second read in a row gives Default().
// When the file changed and is invalid, Get gives the last good config (Default() at first) and the error, once.
func (f *File) Get() (Config, error) {
	// Step 1: a failed stat. A missing file keeps the last good config for one read.
	st, err := os.Stat(f.Path)
	if err != nil {
		if os.IsNotExist(err) {
			if f.onDisk && !f.gone {
				f.gone = true
				return f.lastGood(), nil
			}
			f.good, f.onDisk = Default(), false
			return f.good, nil
		}
		if f.statErr {
			return f.lastGood(), nil
		}
		f.statErr = true
		return f.lastGood(), err
	}
	// Step 2: an unchanged file gives the last good config.
	f.statErr, f.gone = false, false
	// shortcut: a hand edit with the same size in the same mod time tick is missed; the app calls Stale after its writes.
	if f.onDisk && st.Size() == f.size && st.ModTime().Equal(f.mod) {
		return f.good, nil
	}
	// Step 3: read and parse the changed file.
	b, err := os.ReadFile(f.Path)
	if err != nil { // the stat state stays old, so the next Get reads again
		return f.lastGood(), err
	}
	f.size, f.mod, f.onDisk = st.Size(), st.ModTime(), true
	c, err := Parse(b)
	if err != nil {
		return f.lastGood(), err
	}
	f.good = c
	return c, nil
}

// Stale makes the next Get read the file again. A file that is then missing for one read keeps the last good config.
func (f *File) Stale() { f.mod = time.Time{} }

// lastGood gives the last good config, or Default() when there is none.
func (f *File) lastGood() Config {
	if f.good.Version == 0 { // Parse and Default give 1 or more
		f.good = Default()
	}
	return f.good
}

// WriteFile writes b to a temp file in the folder of path, then renames it to path, so a reader never sees half a
// file. The file has mode 0600. When path is a symlink, the file it points to gets b, and the symlink stays.
func WriteFile(path string, b []byte) error {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync() // else a power cut after the rename can leave an empty file
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
