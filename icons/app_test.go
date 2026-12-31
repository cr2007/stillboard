package icons

import (
	"bytes"
	"image"
	"image/color"
	imgdraw "image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// TestFilesFresh checks that each icon file in the repository is what the generator draws. After a wanted change, run
// go run icons/gen_app.go in the repository root.
func TestFilesFresh(t *testing.T) {
	for path, want := range Files() {
		b, err := os.ReadFile(filepath.Join("..", path))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		got := image.NewNRGBA(img.Bounds())
		imgdraw.Draw(got, got.Rect, img, img.Bounds().Min, imgdraw.Src)
		if got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("%s is not what icons/gen_app.go draws: run it", path)
		}
	}
}

// TestMarkSharpWhenSmall checks the reason for the 64 px grid of the app icon. MyGo makes pixel (x, y) of a size from
// the mean of the block int(x*s) to int((x+1)*s) of the icon, so only a block of one colour gives a pure colour.
func TestMarkSharpWhenSmall(t *testing.T) {
	app := Files()["resources/icon.png"]
	w, h := appMark.left+appMark.gap+appMark.right, 2*appMark.pane+appMark.gap
	for _, n := range []int{16, 32, 48, 64} {
		s, k := float64(app.Rect.Dx())/float64(n), n/16
		seen := map[color.NRGBA]bool{}
		for y := appMark.y * k; y < (appMark.y+h)*k; y++ {
			for x := appMark.x * k; x < (appMark.x+w)*k; x++ {
				block := image.Rect(int(float64(x)*s), int(float64(y)*s), int(float64(x+1)*s), int(float64(y+1)*s))
				c := app.NRGBAAt(block.Min.X, block.Min.Y)
				seen[c] = true
				if !uniform(app, block, c) {
					t.Fatalf("%d px: pixel %d,%d is a blend of the block %v", n, x, y, block)
				}
			}
		}
		if len(seen) != 3 || !seen[ink] || !seen[paper] || !seen[green] {
			t.Errorf("%d px: the mark has the colours %v, want ink, paper and green", n, seen)
		}
	}
}

// uniform reports whether each pixel of r in img is c.
func uniform(img *image.NRGBA, r image.Rectangle, c color.NRGBA) bool {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.NRGBAAt(x, y) != c {
				return false
			}
		}
	}
	return true
}
