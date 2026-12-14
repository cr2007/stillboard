// Package golden compares a canvas with a PNG file in testdata. Only tests import it.
package golden

import (
	"bytes"
	"flag"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
)

var update = flag.Bool("update", false, "write the golden PNG files")

// writePNG writes c to path as a PNG file, with its folder, or stops the test.
func writePNG(t *testing.T, path string, c *screen.Canvas) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, c.Paletted); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Check writes testdata/name with -update. Else it compares c with testdata/name, ink or paper per pixel.
func Check(t *testing.T, c *screen.Canvas, name string) {
	t.Helper()
	// Step 1: write the golden file with -update, else read it.
	path := filepath.Join("testdata", name)
	if *update {
		writePNG(t, path, c)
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
	// Step 2: count the pixels where the ink differs.
	diff := 0
	for y := c.Rect.Min.Y; y < c.Rect.Max.Y; y++ {
		for x := c.Rect.Min.X; x < c.Rect.Max.X; x++ {
			ink := color.GrayModel.Convert(want.At(x, y)).(color.Gray).Y < 128
			if ink != (c.ColorIndexAt(x, y) == 1) {
				diff++
			}
		}
	}
	// Step 3: on a difference, keep the new image for a look.
	if diff > 0 {
		dir, err := os.MkdirTemp("", "stillboard-golden-") // not t.TempDir: it is removed when the test ends
		if err != nil {
			t.Fatal(err)
		}
		got := filepath.Join(dir, name)
		writePNG(t, got, c)
		t.Errorf("%s: %d pixels differ; got image in %s", name, diff, got)
	}
}
