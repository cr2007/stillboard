package stocks

import (
	"net/http"
	"testing"
	"time"
)

// slot gives the fetch_at time of today when it passed, else the one of yesterday.
func TestSlot(t *testing.T) {
	v := New(Config{FetchAt: "07:30"}, t.TempDir(), nil)
	for _, tc := range []struct{ now, want time.Time }{
		{time.Date(2026, 12, 4, 6, 0, 0, 0, utc), time.Date(2026, 12, 3, 7, 30, 0, 0, utc)},
		{time.Date(2026, 12, 4, 7, 30, 0, 0, utc), time.Date(2026, 12, 4, 7, 30, 0, 0, utc)},
		{time.Date(2026, 12, 4, 8, 0, 0, 0, utc), time.Date(2026, 12, 4, 7, 30, 0, 0, utc)},
	} {
		if got := v.slot(tc.now); !got.Equal(tc.want) {
			t.Errorf("slot(%v) = %v, want %v", tc.now, got, tc.want)
		}
	}
}

// A fetch that asks for nothing keeps the time of the last data: the bar must not call old data new.
func TestNoAskKeepsDataTime(t *testing.T) {
	v, _ := newTest(t, http.HandlerFunc(okHandler), "A.BSE")
	if err := v.Fetch(t.Context(), fri); err != nil {
		t.Fatal(err)
	}
	if err := v.Fetch(t.Context(), fri.Add(time.Hour)); err != nil { // fetched since the last fetch_at: no request
		t.Fatal(err)
	}
	if !v.goodAt.Equal(fri) {
		t.Fatalf("goodAt %v, want %v", v.goodAt, fri)
	}
}
