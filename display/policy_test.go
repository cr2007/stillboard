package display

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/cr2007/stillboard/agents"
)

func policyImage(w, h, diff int) *image.Paletted {
	im := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.Black, color.White})
	for i := 0; i < diff; i++ {
		im.Pix[i] = 1
	}
	return im
}

func TestChanged(t *testing.T) {
	if Changed(nil, policyImage(10, 10, 0)) != 1 {
		t.Fatal("nil")
	}
	if Changed(policyImage(10, 10, 0), policyImage(10, 10, 0)) != 0 {
		t.Fatal("equal")
	}
	if g := Changed(policyImage(10, 10, 0), policyImage(10, 10, 10)); g != 0.1 {
		t.Fatal(g)
	}
	if Changed(policyImage(10, 10, 0), policyImage(20, 10, 0)) != 1 {
		t.Fatal("size")
	}
	if Changed(policyImage(10, 10, 0), policyImage(10, 20, 0)) != 1 {
		t.Error("height-only change")
	}
	// a sub-image: stride 10, width 4
	a := policyImage(10, 10, 0).SubImage(image.Rect(2, 2, 6, 6)).(*image.Paletted)
	b := policyImage(10, 10, 0)
	b.Pix[b.PixOffset(3, 3)] = 1
	bs := b.SubImage(image.Rect(2, 2, 6, 6)).(*image.Paletted)
	if g := Changed(a, bs); g != 1.0/16 {
		t.Errorf("sub-image: %v, want 1/16", g)
	}
}

func TestFull(t *testing.T) {
	p := Policy{FullShare: 0.2}
	base := policyImage(10, 10, 0)
	if p.Full(base, policyImage(10, 10, 20)) {
		t.Fatal("0.2")
	}
	if !p.Full(base, policyImage(10, 10, 21)) {
		t.Fatal("0.21")
	}
	if !p.Full(nil, base) {
		t.Fatal("nil")
	}
}

func TestSendAt(t *testing.T) {
	p := Policy{Gap: 30 * time.Second}
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := t0.Add(10 * time.Second)
	if g := p.SendAt(time.Time{}, false, now); !g.Equal(now) {
		t.Fatal(g)
	}
	if g := p.SendAt(t0, false, now); !g.Equal(t0.Add(30 * time.Second)) {
		t.Fatal(g)
	}
	if g := p.SendAt(t0, true, now); !g.Equal(now) {
		t.Fatal(g)
	}
	late := t0.Add(40 * time.Second)
	if g := p.SendAt(t0, false, late); !g.Equal(late) {
		t.Fatal(g)
	}
	edge := t0.Add(30 * time.Second) // the gap ends exactly now
	if g := p.SendAt(t0, false, edge); !g.Equal(edge) {
		t.Fatal(g)
	}
}

func TestUrgent(t *testing.T) {
	x := &agents.Agent{Window: "x"}
	y := &agents.Agent{Window: "y"}
	n := func(c int) agents.Model {
		var m agents.Model
		m.Counts[agents.NeedsYou] = c
		return m
	}
	cases := []struct {
		s, n agents.Model
		want bool
	}{
		{agents.Model{}, agents.Model{Overlay: x}, true},
		{agents.Model{Overlay: x}, agents.Model{Overlay: x}, false},
		{agents.Model{Overlay: x}, agents.Model{Overlay: y}, true},
		{agents.Model{Overlay: x}, agents.Model{}, false},
		{n(1), n(2), true},
		{n(2), n(1), false},
	}
	for i, c := range cases {
		if got := Urgent(c.s, c.n); got != c.want {
			t.Errorf("case %d: %v", i, got)
		}
	}
}

func TestRetry(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var r Retry
	if !r.Ready(t0) {
		t.Fatal("fresh")
	}
	r.Failed(t0)
	if r.Ready(t0.Add(9*time.Second)) || !r.Ready(t0.Add(10*time.Second)) {
		t.Fatal("10 s")
	}
	r.Trigger()
	if r.Fails != 1 {
		t.Fatal("trigger kept")
	}
	r.Failed(t0)
	if r.Ready(t0.Add(10*time.Second-1)) || !r.Ready(t0.Add(10*time.Second)) {
		t.Fatal("Ready at exactly At after the second failure")
	}
	r.Failed(t0)
	if r.Ready(t0.Add(time.Hour)) || !r.At.IsZero() {
		t.Fatal("third")
	}
	r.Failed(t0) // a 4th and a 5th failure with no Trigger
	r.Failed(t0)
	if r.Ready(t0.Add(time.Hour)) {
		t.Fatal("Ready after failures without Trigger")
	}
	r.Trigger()
	if !r.Ready(t0) {
		t.Fatal("after trigger")
	}
	r.Failed(t0)
	r.Sent()
	if r.Fails != 0 {
		t.Fatal("sent")
	}
}

func TestSame(t *testing.T) {
	pal := color.Palette{color.White, color.Black}
	a := image.NewPaletted(image.Rect(0, 0, 8, 4), pal)
	b := image.NewPaletted(image.Rect(0, 0, 8, 4), pal)
	if !Same(a, b) || Same(a, nil) || Same(nil, nil) {
		t.Fatal("equal or nil frames")
	}
	b.SetColorIndex(7, 3, 1)
	if Same(a, b) {
		t.Fatal("a frame with one other pixel is the same")
	}
	if Same(a, image.NewPaletted(image.Rect(0, 0, 4, 8), pal)) {
		t.Fatal("frames of other bounds are the same")
	}
	if !Same(b.SubImage(image.Rect(0, 0, 4, 2)).(*image.Paletted), a.SubImage(image.Rect(0, 0, 4, 2)).(*image.Paletted)) {
		t.Fatal("equal parts of wider frames differ")
	}
}

// Spent and Trigger at 2 and 3 failures: only the third spends the round, and only Trigger clears it.
func TestRetrySpent(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		fails int
		spent bool
	}{{0, false}, {1, false}, {2, false}, {3, true}, {4, true}} {
		var r Retry
		for range c.fails {
			r.Failed(t0)
		}
		if r.Spent() != c.spent {
			t.Errorf("%d fails: Spent = %v", c.fails, r.Spent())
		}
		r.Trigger()
		if c.spent && (r.Fails != 0 || r.Spent()) {
			t.Errorf("%d fails: Trigger kept a spent round", c.fails)
		}
		if !c.spent && r.Fails != c.fails {
			t.Errorf("%d fails: Trigger cleared an open round", c.fails)
		}
	}
}
