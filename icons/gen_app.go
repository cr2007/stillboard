//go:build ignore

// Command gen_app writes the app icon and the tray icon from the "working" board icon. Run in the repository root:
//
//	go run icons/gen_app.go
package main

import (
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/icons"
)

// The e-paper colours of the app page: warm grey paper, soft black ink.
var (
	paper = color.NRGBA{218, 215, 207, 255}
	ink   = color.NRGBA{31, 34, 38, 255}
)

// glyph draws the board icon at n px and gives a test for ink at (x, y).
func glyph(n int) func(x, y int) bool {
	g := screen.NewSize(n, n, false)
	icons.Draw(g, 0, 0, n, agents.Working)
	return func(x, y int) bool { return g.ColorIndexAt(x, y) == 1 }
}

// main writes resources/icon.png and app/tray.png.
func main() {
	// Step 1: the app icon: the 20 px board icon 28 times on a 1024 px paper tile with the MyGo icon corners.
	const size, n, scale, inset, radius = 1024, 20, 28, 100.0, 185.0
	on := glyph(n)
	app := image.NewNRGBA(image.Rect(0, 0, size, size))
	off := (size - n*scale) / 2
	for y := range size {
		for x := range size {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			qx := math.Abs(fx-size/2) - (size/2 - inset - radius)
			qy := math.Abs(fy-size/2) - (size/2 - inset - radius)
			d := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - radius
			alpha := math.Min(math.Max(0.5-d, 0), 1) // smooth edge of the tile
			if alpha == 0 {
				continue
			}
			c := paper
			if x >= off && y >= off && x < off+n*scale && y < off+n*scale && on((x-off)/scale, (y-off)/scale) {
				c = ink
			}
			c.A = uint8(alpha * 255)
			app.SetNRGBA(x, y, c)
		}
	}
	write("resources/icon.png", app)

	// Step 2: the tray icon: the 32 px board icon, black on clear, so that macOS can tint it.
	on = glyph(32)
	tray := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			if on(x, y) {
				tray.Set(x, y, color.Black)
			}
		}
	}
	write("app/tray.png", tray)
}

// write saves img as a PNG file at path, or stops the program.
func write(path string, img image.Image) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
}
