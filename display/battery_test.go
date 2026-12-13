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
		{"old reading, 1 min after upload", Battery{MV: 3700, At: seen.Add(-7 * time.Hour)}, seen.Add(-time.Minute), false},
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

// The monotonic clock does not count a suspend: only the wall times decide.
func TestTakeWallClock(t *testing.T) {
	now := time.Now() // has a monotonic reading
	wall := now.Round(0).Add(-8 * time.Hour)
	b := Battery{MV: 3700, At: wall}
	if !b.Take(now, time.Time{}) {
		t.Fatal("a reading 8 h old in wall time was refused")
	}
	if b.Take(now, now.Round(0).Add(-time.Minute)) {
		t.Fatal("an upload 1 min ago in wall time was passed")
	}
}
