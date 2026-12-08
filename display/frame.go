// Package display prepares frames, keeps the send rules and drives the display through go-opendisplay.
package display

import (
	"encoding/json"
	"errors"
	"image"
	"os"
	"path/filepath"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/go-opendisplay/dither"
)

// Size is what stillboard keeps of the device config, in display.json.
type Size struct {
	Width    int `json:"width"`
	Height   int `json:"height"`
	Rotation int `json:"rotation"`     // degrees: 0, 90, 180, 270
	Scheme   int `json:"color_scheme"` // 0 is monochrome
}

// DefaultSize is the size before the first connect, and when display.json is missing or bad.
var DefaultSize = Size{Width: 800, Height: 480}

// Canvas gives the size to paint: with rotation 90 or 270 it is Height x Width.
func (s Size) Canvas() (w, h int) {
	if s.Rotation%180 != 0 {
		return s.Height, s.Width
	}
	return s.Width, s.Height
}

// LoadSize reads path. A missing or bad file, a size that is not valid, or a scheme that is not monochrome gives DefaultSize.
func LoadSize(path string) Size {
	var s Size
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &s) != nil || !s.valid() || s.Scheme != 0 {
		return DefaultSize
	}
	return s
}

// valid reports a width and height of 1 to 4000 px, a rotation of 0, 90, 180 or 270, and a known scheme.
func (s Size) valid() bool {
	return s.Width >= 1 && s.Width <= 4000 && s.Height >= 1 && s.Height <= 4000 &&
		s.Rotation >= 0 && s.Rotation < 360 && s.Rotation%90 == 0 &&
		s.Scheme >= 0 && s.Scheme <= 255 && config.ColorScheme(s.Scheme).Valid()
}

// SaveSize writes s to path.
func SaveSize(path string, s Size) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeFile(path, b)
}

// writeFile makes the folder, writes path+".tmp", then renames it to path, so a reader never sees half a file.
func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Frame is one board frame, ready for the panel.
type Frame struct {
	Data   []byte
	Idx    *image.Paletted // in panel orientation; compare frames by Idx
	Canvas *image.Paletted // as painted: the orientation that the person sees on the desk
}

// Errors of Prepare and of Link.Send.
var (
	ErrNotMono = errors.New("the display is not monochrome; stillboard v1 supports only monochrome displays")
	ErrSize    = errors.New("the display size changed")
)

// Prepare checks that img is pure black and white at the canvas size of s and encodes it for the panel.
func Prepare(img image.Image, s Size) (Frame, error) {
	if s.Scheme != 0 {
		return Frame{}, ErrNotMono
	}
	t := opendisplay.Target{Width: s.Width, Height: s.Height, Rotation: s.Rotation, PanelIC: -1}
	if err := opendisplay.CheckExact(img, t, 0); err != nil {
		return Frame{}, err
	}
	// the same options as "opendisplay upload -exact"; the ideal palette needs no panel IC
	o := opendisplay.PrepareOptions{Dither: dither.DefaultOptions(), Ideal: true}
	o.Dither.Mode = dither.None
	data, idx, err := opendisplay.Prepare(img, t, o)
	if err != nil {
		return Frame{}, err
	}
	return Frame{Data: data, Idx: idx}, nil
}

// SendOptions are the arguments of Link.Send.
type SendOptions struct {
	Mode      string // "per_update" or "held"
	Full      bool
	Chirp     bool
	FullAfter int
}

// Sent is the result of Link.Send.
type Sent struct {
	Refresh   opendisplay.UpdateResult
	MV        int       // battery from the advert of a new connect; 0 when Send made no new connect
	Seen      time.Time // when that advert was seen
	Chemistry int       // power.capacity_estimator of that connect, for Battery.Text; 0 with MV 0
	ChirpErr  error     // a failed chirp does not fail the send
}
