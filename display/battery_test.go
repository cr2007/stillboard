package display

import (
	"testing"
	"time"
)

func TestTake(t *testing.T) {
	seen := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	fresh := Battery{MV: 3700, At: seen.Add(-time.Minute)}
	cases := []struct {
		name   string
		b      Battery
		upload time.Time
		want   bool
	}{
		{"none, no upload", Battery{}, time.Time{}, true},
		{"1 min after upload", Battery{}, seen.Add(-time.Minute), false},
		{"2 min after upload", Battery{}, seen.Add(-2 * time.Minute), true},
		{"reading 59 min old", Battery{MV: 3700, At: seen.Add(-59 * time.Minute)}, time.Time{}, false},
		{"reading 1 h old", Battery{MV: 3700, At: seen.Add(-time.Hour)}, time.Time{}, true},
		{"fresh reading", fresh, time.Time{}, false},
	}
	for _, c := range cases {
		if got := c.b.Take(seen, c.upload); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestText(t *testing.T) {
	b := Battery{MV: 3730}
	for chem, want := range map[int]string{5: "3730 mV, 47%", 0: "3730 mV", 9: "3730 mV"} {
		if got := b.Text(chem); got != want {
			t.Errorf("chemistry %d: got %q, want %q", chem, got, want)
		}
	}
}

func TestTakeUploadWins(t *testing.T) {
	seen := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	old := Battery{MV: 3700, At: seen.Add(-7 * time.Hour)}
	if old.Take(seen, seen.Add(-time.Minute)) {
		t.Error("an old reading with an upload 1 min ago: got true, want false")
	}
}

// The median of the last 5 publishes, each counted once, none within 2 min after an upload.
func TestPublishes(t *testing.T) {
	up := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	var p Publishes
	for i, c := range []struct {
		mv, want int // want 0: no median yet
	}{{3500, 0}, {3700, 0}, {3720, 0}, {3710, 0}, {3730, 0}, {3740, 3720}, {3800, 3730}} {
		seen := up.Add(time.Duration(i+1) * time.Minute) // the first is 1 min after the upload: not kept
		p.Add(c.mv, i, seen, up)
		p.Add(c.mv+90, i, seen.Add(time.Second), up) // the same publish (loop counter) again: not kept
		if mv, ok := p.Median(); mv != c.want || ok != (c.want > 0) {
			t.Errorf("publish %d: median %d %v, want %d", i, mv, ok, c.want)
		}
	}
}
