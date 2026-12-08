package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/loop"
)

func TestSaveConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stillboard", "config.json")
	s := newService(path, nil, display.DefaultSize)
	c := config.Default()
	c.Alerts.Volume = 99
	if err := s.SaveConfig(c); err == nil || !strings.Contains(err.Error(), "alerts.volume") {
		t.Fatalf("SaveConfig(volume 99) = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a bad config was written: %v", err)
	}
	c.Alerts.Volume, c.Display.Mode = 20, "held"
	if err := s.SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	if got := s.Config(); got.Display.Mode != "held" || got.Alerts.Volume != 20 {
		t.Errorf("Config() = %+v", got)
	}
	if err := s.ApplyVolume(0); err == nil {
		t.Error("ApplyVolume(0) = nil")
	}
	if err := s.ApplyVolume(30); err != nil {
		t.Fatal(err)
	}
	var got []loop.Command
	for len(s.cmds) > 0 {
		got = append(got, <-s.cmds)
	}
	want := []loop.Command{{Do: "config"}, {Do: "config"}, {Do: "volume", Volume: 30}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("commands %+v, want %+v", got, want)
	}
	if s.Config().Alerts.Volume != 30 {
		t.Errorf("volume %d, want 30", s.Config().Alerts.Volume)
	}
}

func TestUpdate(t *testing.T) {
	s := newService("", nil, display.DefaultSize)
	p := image.NewPaletted(image.Rect(0, 0, 800, 480), color.Palette{color.White, color.Black})
	p.Pix[3] = 1
	s.update(loop.Status{Link: "connected", Name: "Board1A2B", Address: "AA:BB:CC:DD:EE:FF", Mode: "held",
		Battery: display.Battery{MV: 3730, At: time.UnixMilli(7)}, BatteryPct: 47,
		Frame: p, FrameAt: time.UnixMilli(5), Refresh: "partial", Secs: 1.5})
	st := s.Status()
	f := st.Frame
	if st.Link != "connected" || st.Name != "Board1A2B" || st.Mode != "held" || st.BatteryMV != 3730 || st.BatteryPct != 47 ||
		st.BatteryAt != 7 || f.W != 800 || f.H != 480 || f.At != 5 || f.Refresh != "partial" || f.Secs != 1.5 {
		t.Fatalf("status %+v", st)
	}
	if s.Address() != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("Address() = %q", s.Address())
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(f.PNG, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if q, ok := img.(*image.Paletted); !ok || q.Bounds() != p.Bounds() || q.Pix[3] != 1 || len(q.Palette) != 2 {
		t.Errorf("frame PNG %T %v", img, img.Bounds())
	}
	s.update(loop.Status{Link: "failed", Err: "the link is lost", Frame: p, BatteryPct: -1})
	if st := s.Status(); st.Frame != f || st.Error != "the link is lost" || st.BatteryAt != 0 {
		t.Errorf("status %+v, want the same frame", st)
	}
}

func TestPreview(t *testing.T) {
	list := func(context.Context) ([]agents.Agent, error) {
		return []agents.Agent{{Window: "a", Name: "a", State: "working", StateAt: time.Now().UnixNano()}}, nil
	}
	s := newService(filepath.Join(t.TempDir(), "config.json"), list, display.DefaultSize)
	plain, overlay := s.Preview(false), s.Preview(true)
	if plain.W != 800 || plain.H != 480 || plain.PNG == "" || overlay.PNG == plain.PNG {
		t.Errorf("Preview: %dx%d, overlay differs: %v", plain.W, plain.H, overlay.PNG != plain.PNG)
	}
}
