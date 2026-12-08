package views

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
)

var update = flag.Bool("update", false, "write the golden PNG files")

var now = time.Date(2026, 12, 7, 14, 32, 0, 0, time.UTC)

// boxView outlines the box it gets and records it.
type boxView struct {
	name, instance string
	box            image.Rectangle
}

func (v *boxView) Name() string                           { return v.name }
func (v *boxView) Fetch(context.Context, time.Time) error { return nil }
func (v *boxView) Next(time.Time) time.Time               { return time.Time{} }
func (v *boxView) Bar(time.Time) (string, string)         { return v.name, v.instance }
func (v *boxView) Paint(c *screen.Canvas, box image.Rectangle, _ time.Time) {
	v.box = box
	c.StrokeRounded(box, 6)
	c.Text(box.Min.X+8, box.Min.Y+8, screen.TitleBarText, fmt.Sprintf("%d x %d", box.Dx(), box.Dy()))
}

func mashup() (*Mashup, map[string]*boxView) {
	at := func(age time.Duration) int64 { return now.Add(-age).UnixNano() }
	m := agents.Build([]agents.Agent{
		{Window: "w1", Name: "release prep", State: "needs_input", BlockedBy: "approval", StateAt: at(4 * time.Minute)},
		{Window: "w2", Name: "api tests", State: "working", StateAt: at(12 * time.Minute)},
		{Window: "w3", Name: "audit fixes", State: "done", FinishedUnread: true, StateAt: at(time.Minute)},
	}, now)
	fakes := map[string]*boxView{
		"contributions": {name: "Contributions", instance: "updated 14:05"},
		"repos":         {name: "Repositories", instance: "offline, data 13:50"},
	}
	return &Mashup{
		Names: [4]string{"agents", "contributions", "repos", "stocks"},
		Parts: [4]View{Agents{M: m}, fakes["contributions"], fakes["repos"], nil}, // stocks: not built
	}, fakes
}

func TestMashup(t *testing.T) {
	for _, size := range []image.Point{{800, 480}, {480, 800}} {
		m, fakes := mashup()
		c := screen.NewSize(size.X, size.Y, false)
		Frame(c, m, now)
		golden(t, c, fmt.Sprintf("mashup-%dx%d.png", size.X, size.Y))
		for n, v := range fakes {
			if v.box.Empty() {
				t.Errorf("%v: %s got no box", size, n)
			}
			// the quadrants get the compact layouts of the views (the box rule: under 180 px high or under 300 wide)
			if v.box.Dy() >= 180 && v.box.Dx() >= 300 {
				t.Errorf("%v: %s box %v is not compact", size, n, v.box)
			}
		}
	}
}

// On a wide panel the stock and contribution quadrants are wider; agents and repositories keep a 320 px box for
// their state column. On a tall panel the rows split in half.
func TestQuadrants(t *testing.T) {
	names := [4]string{"agents", "contributions", "repos", "stocks"}
	q := quadrants(image.Rect(0, 0, 800, 480), names)
	for i, cell := range q {
		box := cell.Inset(quadPad).Inset(3)
		switch names[i] {
		case "agents", "repos":
			if box.Dx() < 320 {
				t.Errorf("%s box %d px wide", names[i], box.Dx())
			}
		default:
			if cell.Dx() <= q[0].Dx()+60 {
				t.Errorf("%s cell %v is not wider than %v", names[i], cell, q[0])
			}
		}
	}
	if q[0].Max.X+quadGap != q[1].Min.X || q[1].Max.X != 792 || q[2].Min.Y != q[0].Max.Y+quadGap || q[3].Max.Y != 472 {
		t.Errorf("cells %v", q)
	}
	if q := quadrants(image.Rect(0, 0, 480, 800), names); q[0].Dx() != q[1].Dx() || q[2].Dx() != q[3].Dx() {
		t.Errorf("tall cells %v", q)
	}
	// two views of the same weight, or a view with no weight, split in half
	if q := quadrants(image.Rect(0, 0, 800, 480), [4]string{"stocks", "contributions", "agents", "weather"}); q[0].Dx() != q[1].Dx() || q[2].Dx() != q[3].Dx() {
		t.Errorf("even cells %v", q)
	}
}

// golden writes testdata/name with -update. Else it compares c with testdata/name.
func golden(t *testing.T, c *screen.Canvas, name string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		var b bytes.Buffer
		if err := png.Encode(&b, c.Paletted); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if want.Bounds() != c.Bounds() {
		t.Fatalf("%s: size %v, want %v", name, c.Bounds(), want.Bounds())
	}
	for y := 0; y < c.Bounds().Dy(); y++ {
		for x := 0; x < c.Bounds().Dx(); x++ {
			r, _, _, _ := want.At(x, y).RGBA()
			if (r < 0x8000) != (c.ColorIndexAt(x, y) == 1) {
				t.Fatalf("%s differs at (%d, %d); run go test -update and look at the file", name, x, y)
			}
		}
	}
}

// A full view gets an outer margin of screen.Gap + Margin from the panel edge. A compact panel keeps its box.
func TestFrameMargin(t *testing.T) {
	for _, tc := range []struct {
		size image.Point
		edge int // px from the panel edge to the box
	}{{image.Pt(800, 480), screen.Gap + Margin}, {image.Pt(480, 800), screen.Gap + Margin}, {image.Pt(296, 128), 3}} {
		v := &boxView{name: "Stocks"}
		c := screen.NewSize(tc.size.X, tc.size.Y, false)
		Frame(c, v, now)
		if want := tc.edge; v.box.Min.X != want || v.box.Min.Y != want || c.Bounds().Dx()-v.box.Max.X != want {
			t.Errorf("%v: box %v, want a %d px margin at left, top and right", tc.size, v.box, want)
		}
	}
}
