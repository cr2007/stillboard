package display

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
)

func TestCanvas(t *testing.T) {
	for _, c := range []struct{ rot, w, h int }{{0, 800, 480}, {90, 480, 800}, {180, 800, 480}, {270, 480, 800}} {
		if w, h := (Size{Width: 800, Height: 480, Rotation: c.rot}).Canvas(); w != c.w || h != c.h {
			t.Errorf("rotation %d: Canvas() = %d, %d, want %d, %d", c.rot, w, h, c.w, c.h)
		}
	}
}

func TestSizeFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "stillboard", "display.json") // writeFile makes the folder
	if got := LoadSize(path); got != DefaultSize {
		t.Errorf("missing file: %+v, want DefaultSize", got)
	}
	want := Size{Width: 400, Height: 300, Rotation: 90}
	if err := SaveSize(path, want); err != nil {
		t.Fatal(err)
	}
	if got := LoadSize(path); got != want {
		t.Errorf("after SaveSize: %+v, want %+v", got, want)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("the temporary file stays: %v", err)
	}
	// a hand-edited file must not make the loop allocate a huge canvas; a colour scheme gives DefaultSize
	for _, bad := range []string{`{"width":`, `{"width":0}`, `{"width":4001,"height":480}`,
		`{"width":800,"height":4001}`, `{"width":800,"height":-1}`, `{"width":800,"height":480,"rotation":45}`,
		`{"width":800,"height":480,"rotation":360}`, `{"width":800,"height":480,"color_scheme":99}`,
		`{"width":800,"height":480,"color_scheme":256}`, `{"width":800,"height":480,"color_scheme":-1}`,
		`{"width":800,"height":480,"color_scheme":3}`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := LoadSize(path); got != DefaultSize {
			t.Errorf("%s: %+v, want DefaultSize", bad, got)
		}
	}
}

// frameCanvas is a white canvas of w x h with ink at each point.
func frameCanvas(w, h int, ink ...[2]int) *screen.Canvas {
	c := screen.NewSize(w, h, false)
	for _, p := range ink {
		c.SetColorIndex(p[0], p[1], 1)
	}
	return c
}

func TestPrepare(t *testing.T) {
	f, err := Prepare(frameCanvas(800, 480, [2]int{10, 20}), DefaultSize)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Data) != 48000 || f.Idx.Bounds().Dx() != 800 || f.Idx.Bounds().Dy() != 480 {
		t.Errorf("len(Data) %d, Idx %v, want 48000 and 800 x 480", len(f.Data), f.Idx.Bounds())
	}
	if _, err := Prepare(frameCanvas(800, 480), Size{Width: 800, Height: 480, Scheme: 3}); !errors.Is(err, ErrNotMono) {
		t.Errorf("Scheme 3: %v, want ErrNotMono", err)
	}
	if _, err := Prepare(frameCanvas(400, 300), DefaultSize); err == nil {
		t.Error("400 x 300 canvas for an 800 x 480 display: no error")
	}
	f, err = Prepare(frameCanvas(480, 800, [2]int{10, 20}), Size{Width: 800, Height: 480, Rotation: 90})
	if err != nil {
		t.Fatal(err)
	}
	if f.Idx.Bounds().Dx() != 800 || f.Idx.Bounds().Dy() != 480 {
		t.Errorf("rotation 90: Idx %v, want 800 x 480", f.Idx.Bounds())
	}
}

func TestPrepareOnePixel(t *testing.T) {
	a, err := Prepare(frameCanvas(800, 480, [2]int{10, 20}), DefaultSize)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Prepare(frameCanvas(800, 480, [2]int{10, 20}, [2]int{799, 479}), DefaultSize)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for i := range a.Idx.Pix {
		if a.Idx.Pix[i] != b.Idx.Pix[i] {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d Idx pixels differ, want 1", n)
	}
}

// TestPrepareRotation90: ink at canvas (10, 20) lands at panel (779, 10) for rotation 90.
func TestPrepareRotation90(t *testing.T) {
	f, err := Prepare(frameCanvas(480, 800, [2]int{10, 20}), Size{Width: 800, Height: 480, Rotation: 90})
	if err != nil {
		t.Fatal(err)
	}
	n, at := 0, image.Point{}
	for y := 0; y < 480; y++ {
		for x := 0; x < 800; x++ {
			if f.Idx.ColorIndexAt(x, y) == 0 {
				n++
				at = image.Pt(x, y)
			}
		}
	}
	if n != 1 || at != image.Pt(779, 10) {
		t.Errorf("%d ink pixels, at %v, want 1 at (779,10)", n, at)
	}
}
