package stocks

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// The free key allows about one request a second: the first request goes at once, each next one callGap later.
// The answers come from memory, so the fake clock of synctest can run.
func TestRequestGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "stocks.key"), []byte("secretkey\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		var at []time.Duration
		client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			at = append(at, time.Since(start))
			rec := httptest.NewRecorder()
			okHandler(rec, r)
			return rec.Result(), nil
		})}
		v := New(Config{Tickers: []string{"A.BSE", "B.BSE", "C.BSE"}, FetchAt: "06:00"}, dir, client)
		v.BaseURL = "http://stocks.test/query"
		if err := v.Fetch(t.Context(), fri); err != nil {
			t.Fatal(err)
		}
		if want := []time.Duration{0, callGap, 2 * callGap}; !slices.Equal(at, want) {
			t.Fatalf("requests at %v, want %v", at, want)
		}
	})
}
