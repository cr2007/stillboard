package icons

import (
	"image"
	"image/color"
	imgdraw "image/draw"
	"math"
)

// The colours of the app icon. The chin is the lower edge of the tile, in shadow.
var (
	paper = color.NRGBA{218, 215, 207, 255}
	chin  = color.NRGBA{166, 164, 160, 255}
	ink   = color.NRGBA{31, 34, 38, 255}
	green = color.NRGBA{47, 125, 58, 255}
)

// mark is the stillboard mark in cells: two quiet panes on the left, and a tall pane on the right that has the state.
// A cell is 1 px of the 16 px drawing, the master of all sizes.
type mark struct {
	x, y             int             // the top left on the 16 x 16 grid
	left, gap, right int             // the widths of a quiet pane, of the gap and of the tall pane
	pane             int             // the height of a quiet pane; the tall pane is 2*pane + gap high
	cursor           image.Rectangle // the block cursor, from the top left of the tall pane
}

var (
	appMark  = mark{x: 3, y: 3, left: 5, gap: 1, right: 4, pane: 4, cursor: image.Rect(1, 3, 3, 7)}
	trayMark = mark{x: 0, y: 1, left: 7, gap: 2, right: 7, pane: 6, cursor: image.Rect(2, 6, 5, 12)}
)

// appCell is a cell of the app icon in px. MyGo makes the small sizes with a box average of whole pixel blocks, so an
// edge on this grid stays sharp at 16, 32, 48 and 64 px.
const appCell = 64

// Files draws the app icon and the tray states. The keys are the paths of the PNG files from the repository root.
func Files() map[string]*image.NRGBA {
	app := image.NewNRGBA(image.Rect(0, 0, 16*appCell, 16*appCell))
	tile(app, image.Rect(96, 96, 928, 928), chin)
	tile(app, image.Rect(96, 96, 928, 896), paper)
	appMark.draw(app, appCell, "needs", ink, paper, green)
	files := map[string]*image.NRGBA{"resources/icon.png": app}
	black, clear := color.NRGBA{A: 255}, color.NRGBA{} // a template: the desktop gives it the colour
	for _, state := range []string{"needs", "working", "done", "nodisplay"} {
		img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
		trayMark.draw(img, 2, state, black, clear, black)
		files["app/tray/"+state+".png"] = img
	}
	return files
}

// tile fills r with c, with round corners of one cell.
func tile(img *image.NRGBA, r image.Rectangle, c color.NRGBA) {
	in := r.Inset(appCell) // its corners are the centres of the round corners
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			dx := fx - min(max(fx, float64(in.Min.X)), float64(in.Max.X))
			dy := fy - min(max(fy, float64(in.Min.Y)), float64(in.Max.Y))
			if math.Hypot(dx, dy) <= appCell {
				img.SetNRGBA(x, y, c)
			}
		}
	}
}

// draw draws m in state with unit px for each cell. hole is the ground in the frames, and accent is the cursor of the
// "needs" state.
func (m mark) draw(img *image.NRGBA, unit int, state string, ink, hole, accent color.NRGBA) {
	fill := func(r image.Rectangle, c color.NRGBA) {
		px := image.Rectangle{Min: r.Min.Mul(unit), Max: r.Max.Mul(unit)}
		imgdraw.Draw(img, px, image.NewUniform(c), image.Point{}, imgdraw.Src)
	}
	// Step 1: the frames of the three panes.
	w, h := m.left+m.gap+m.right, 2*m.pane+m.gap
	quiet := image.Rect(m.x, m.y, m.x+m.left, m.y+m.pane)
	tall := image.Rect(m.x+w-m.right, m.y, m.x+w, m.y+h)
	for _, r := range []image.Rectangle{quiet, quiet.Add(image.Pt(0, m.pane+m.gap)), tall} {
		fill(r, ink)
		fill(r.Inset(1), hole)
	}
	// Step 2: the state. "done" is the frames alone.
	switch state {
	case "needs":
		fill(tall, ink)
		fill(m.cursor.Add(tall.Min), accent)
	case "working":
		fill(m.cursor.Add(tall.Min), ink)
	case "nodisplay": // a slash from corner to corner, with a gap of 1 cell on each side
		for y := range h {
			for x := range w {
				d := math.Abs((float64(x)+0.5)*float64(h)-(float64(y)+0.5)*float64(w)) / math.Hypot(float64(w), float64(h))
				cell := image.Rect(m.x+x, m.y+y, m.x+x+1, m.y+y+1)
				if d < 1 {
					fill(cell, ink)
				} else if d < 2 {
					fill(cell, hole)
				}
			}
		}
	}
}
