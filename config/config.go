// Package config loads config.json with defaults and reloads it when it changes.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

type Config struct {
	Views   []View  `json:"views"`
	Alerts  Alerts  `json:"alerts"`
	Display Display `json:"display"`
	Board   Board   `json:"board"`
	App     App     `json:"app"`
}

type View struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
}

type Alerts struct {
	Chirp  bool `json:"chirp"`
	GapMin int  `json:"gap_min"`
	Volume int  `json:"volume"`
}

type Display struct {
	Mode        string  `json:"mode"`
	RefreshGapS int     `json:"refresh_gap_s"`
	FullAfter   int     `json:"full_after"`
	FullShare   float64 `json:"full_share"`
}

type App struct {
	Theme string `json:"theme"` // light, dark or system
}

type Board struct {
	MaskSecrets bool `json:"mask_secrets"`
}

// Default returns the built-in config.
func Default() Config {
	return Config{
		Views:   []View{{Name: "agents", On: true}},
		Alerts:  Alerts{Chirp: true, GapMin: 5, Volume: 10},
		Display: Display{Mode: "per_update", RefreshGapS: 30, FullAfter: 5, FullShare: 0.2},
		Board:   Board{MaskSecrets: true},
		App:     App{Theme: "system"},
	}
}

// Path returns the config file path.
func Path() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "stillboard", "config.json"), nil
}

// Parse decodes b over Default(). Unknown fields and bad values are errors.
func Parse(b []byte) (Config, error) {
	c := Default()
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return Config{}, fmt.Errorf("config: data after the JSON value")
	}
	switch {
	case c.Display.Mode != "per_update" && c.Display.Mode != "held":
		return Config{}, fmt.Errorf("config: display.mode must be per_update or held, got %q", c.Display.Mode)
	case c.Display.RefreshGapS < 0 || c.Display.RefreshGapS > 3600:
		return Config{}, fmt.Errorf("config: display.refresh_gap_s must be 0 to 3600")
	case c.Display.FullAfter < 0 || c.Display.FullAfter > 100:
		return Config{}, fmt.Errorf("config: display.full_after must be 0 to 100")
	case c.Alerts.GapMin != 1 && c.Alerts.GapMin != 5 && c.Alerts.GapMin != 10:
		return Config{}, fmt.Errorf("config: alerts.gap_min must be 1, 5 or 10")
	case c.Display.FullShare < 0 || c.Display.FullShare > 1:
		return Config{}, fmt.Errorf("config: display.full_share must be 0 to 1")
	case c.App.Theme != "light" && c.App.Theme != "dark" && c.App.Theme != "system":
		return Config{}, fmt.Errorf("config: app.theme must be light, dark or system, got %q", c.App.Theme)
	case c.Alerts.Volume < 1 || c.Alerts.Volume > 50:
		return Config{}, fmt.Errorf("config: alerts.volume must be 1 to 50")
	}
	return c, nil
}

// File holds the last good config of one file. It is not safe for concurrent use. It reads the file again
// when its size or mod time changes.
type File struct {
	Path string

	good    Config
	size    int64
	mod     time.Time
	read    bool
	have    bool // good holds a parsed config
	missing bool
	statErr bool // a stat error was reported and the file has not been seen since
}

// Get gives the last good config. A missing file gives Default(). When the
// file changed and is invalid, Get gives the last good config (Default() at
// first) and the error, once for that change.
func (f *File) Get() (Config, error) {
	st, err := os.Stat(f.Path)
	if err != nil {
		if os.IsNotExist(err) {
			f.good, f.have, f.read, f.missing = Default(), true, true, true
			return f.good, nil
		}
		if f.statErr {
			return f.lastGood(), nil
		}
		f.statErr = true
		return f.lastGood(), err
	}
	f.statErr = false
	// shortcut: a hand edit with the same size in the same mod time tick is missed; the app calls Stale after its writes.
	if f.read && !f.missing && st.Size() == f.size && st.ModTime().Equal(f.mod) {
		return f.good, nil
	}
	b, err := os.ReadFile(f.Path)
	if err != nil { // the stat state stays old, so the next Get reads again
		return f.lastGood(), err
	}
	f.size, f.mod, f.read, f.missing = st.Size(), st.ModTime(), true, false
	c, err := Parse(b)
	if err != nil {
		return f.lastGood(), err
	}
	f.good, f.have = c, true
	return c, nil
}

// Stale makes the next Get read the file again.
func (f *File) Stale() { f.read = false }

func (f *File) lastGood() Config {
	if !f.have {
		f.good, f.have = Default(), true
	}
	return f.good
}
