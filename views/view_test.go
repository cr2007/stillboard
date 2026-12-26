package views

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/board"
)

func TestComma(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 123456: "123,456", 1234567: "1,234,567"} {
		if got := Comma(n); got != want {
			t.Errorf("Comma(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestCompact(t *testing.T) {
	for _, c := range []struct {
		w, h int
		want bool
	}{{365, 173, true}, {500, 100, true}, {299, 400, true}, {400, 300, false}, {300, 180, false}} {
		if got := Compact(image.Rect(0, 0, c.w, c.h)); got != c.want {
			t.Errorf("Compact(%d x %d) = %v, want %v", c.w, c.h, got, c.want)
		}
	}
}

// Stamp reads at in the zone of now, and changes only at a day step, so a later paint on the same day is the same.
func TestStamp(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	now := time.Date(2026, 12, 8, 1, 0, 0, 0, ist) // 7 Dec 19:30 UTC
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC), "00:30"}, // the same day in IST
		{time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC), "7 Dec"}, // 23:30 IST the day before
		{time.Date(2025, 12, 8, 0, 30, 0, 0, ist), "8 Dec"},      // the same day of another year
	} {
		if got := Stamp(c.at, now); got != c.want {
			t.Errorf("Stamp(%v) = %q, want %q", c.at, got, c.want)
		}
	}
}

// Agents paints the rows at At, so a fetch of another quadrant paints the same "updated" time. Down paints the notice.
func TestAgentsAt(t *testing.T) {
	at := now.Add(-20 * time.Minute)
	if _, in := (Agents{At: at}).Bar(now); in != "updated Mon 14:12" {
		t.Errorf("with At: %q", in)
	}
	if _, in := (Agents{}).Bar(now); in != "updated Mon 14:32" {
		t.Errorf("no At: %q", in)
	}
	c, want := screen.NewSize(400, 200, false), screen.NewSize(400, 200, false)
	Agents{Down: true}.Paint(c, c.Bounds(), now)
	board.NoticeIn(want, want.Bounds(), "tuios is not running")
	if !slices.Equal(c.Pix, want.Pix) {
		t.Error("Down did not paint the tuios notice alone")
	}
}
