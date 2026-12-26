package stocks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/views"
)

var utc = time.UTC

// body builds a TIME_SERIES_DAILY answer (the shape of the Alpha Vantage docs) with closes on the given days.
func body(sym string, days []string, closes []float64) string {
	var rows []string
	for i, d := range days {
		rows = append(rows, fmt.Sprintf(`%q: {"1. open": "1.0", "2. high": "2.0", "3. low": "0.5", "4. close": "%.4f", "5. volume": "100"}`, d, closes[i]))
	}
	return fmt.Sprintf(`{"Meta Data": {"2. Symbol": %q}, "Time Series (Daily)": {%s}}`, sym, strings.Join(rows, ","))
}

// walk gives n weekday dates ending at end, with invented closes from a seeded walk.
func walk(seed uint64, start float64, n int, end time.Time) ([]string, []float64) {
	rng := rand.New(rand.NewPCG(seed, 8))
	var days []string
	for d := end; len(days) < n; d = d.AddDate(0, 0, -1) {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			days = append([]string{d.Format("2006-01-02")}, days...)
		}
	}
	cl := make([]float64, n)
	p := start
	for i := range cl {
		p *= 1 + rng.NormFloat64()*0.016
		cl[i] = p
	}
	return days, cl
}

func newTest(t *testing.T, h http.HandlerFunc, tickers ...string) (*View, string) {
	t.Helper()
	gap := callGap
	callGap = 0
	t.Cleanup(func() { callGap = gap })
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "stocks.key"), []byte("secretkey\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := New(Config{Tickers: tickers, FetchAt: "06:00"}, dir, srv.Client())
	v.base = srv.URL
	return v, dir
}

var fri = time.Date(2026, 12, 4, 12, 0, 0, 0, utc)

func okHandler(w http.ResponseWriter, r *http.Request) {
	days, cl := walk(1, 100, 40, fri)
	fmt.Fprint(w, body(r.URL.Query().Get("symbol"), days, cl))
}

func TestChangeAndPercent(t *testing.T) {
	s, o, err := parse([]byte(body("X", []string{"2026-12-03", "2026-12-04"}, []float64{200, 190})), "")
	if err != nil || o != okData {
		t.Fatal(err, o)
	}
	chg, pct := tick{series: s}.change()
	if math.Abs(chg+10) > 1e-9 || math.Abs(pct+5) > 1e-9 {
		t.Fatalf("chg %v pct %v", chg, pct)
	}
	if got := pctText(tick{series: s}); got != "-5.00%" {
		t.Fatal(got)
	}
	for v, want := range map[float64]string{1342.4449: "1,342.44", 0.996: "1.00", 1.999: "2.00", 999.999: "1,000.00", 12: "12.00"} {
		if got := price(v); got != want {
			t.Errorf("price(%v) = %q, want %q", v, got, want)
		}
	}
}

// A config edit makes the view again. A reorder asks for nothing, and an added symbol asks only for that symbol.
func TestEditFetchesOnlyNewSymbols(t *testing.T) {
	var asked []string
	v, dir := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Query().Get("symbol"))
		okHandler(w, r)
	}, "AAA", "BBB")
	if err := v.Fetch(context.Background(), fri); err != nil || len(asked) != 2 {
		t.Fatal(err, asked)
	}
	edit := func(old *View, tickers ...string) *View {
		n := New(Config{Tickers: tickers, FetchAt: "06:00"}, dir, old.client)
		n.base = old.base
		n.Carry(old)
		return n
	}
	later := fri.Add(time.Minute)
	moved := edit(v, "BBB", "AAA")
	if next := moved.Next(later); !next.After(later) {
		t.Errorf("a reorder fetches at %v", next)
	}
	if err := moved.Fetch(context.Background(), later); err != nil || len(asked) != 2 {
		t.Fatal("a reorder asked again:", err, asked)
	}
	if moved.ticks[0].sym != "BBB" || len(moved.ticks[0].closes) == 0 {
		t.Fatalf("the moved tile lost its data: %+v", moved.ticks[0].sym)
	}
	added := edit(moved, "BBB", "AAA", "CCC")
	if next := added.Next(later); !next.Equal(later) {
		t.Errorf("an added symbol waits until %v", next)
	}
	if err := added.Fetch(context.Background(), later); err != nil || len(asked) != 3 || asked[2] != "CCC" {
		t.Fatal("an added symbol:", err, asked)
	}
	if next := added.Next(later); !next.After(later) {
		t.Errorf("after the fetch the next one is %v", next)
	}
}

func TestParseRefusesBadCloses(t *testing.T) {
	for _, c := range []string{"NaN", "Inf", "-Inf", "0", "-3.5", "1e300", "1e12", "x"} {
		b := `{"Time Series (Daily)": {"2026-12-04": {"4. close": "` + c + `"}, "2026-12-03": {"4. close": "10.0"}}}`
		if _, oc, err := parse([]byte(b), ""); oc != errUnknown || err == nil {
			t.Errorf("close %q: outcome %v, err %v", c, oc, err)
		}
	}
}

// Fetch now: Stale keeps the data and makes the next fetch, due at once, ask for every symbol.
func TestStaleFetchesAllNow(t *testing.T) {
	asked := 0
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) { asked++; okHandler(w, r) }, "AAA", "BBB")
	if err := v.Fetch(context.Background(), fri); err != nil || asked != 2 {
		t.Fatal(err, asked)
	}
	later := fri.Add(time.Hour)
	v.Stale()
	if len(v.ticks[0].closes) == 0 {
		t.Fatal("Stale dropped the data")
	}
	if next := v.Next(later); !next.Equal(later) {
		t.Fatalf("next %v, want now", next)
	}
	if err := v.Fetch(context.Background(), later); err != nil || asked != 4 {
		t.Fatal("a fetch after Stale:", err, asked)
	}
}

// A restart reads the last answers from the cache: the tiles show at once, and a fresh symbol asks for nothing.
func TestCacheKeepsDataOverRestart(t *testing.T) {
	asked := 0
	v, dir := newTest(t, func(w http.ResponseWriter, r *http.Request) { asked++; okHandler(w, r) }, "AAA", "BBB")
	v.cache = filepath.Join(t.TempDir(), "stillboard", "stocks.json")
	if err := v.Fetch(context.Background(), fri); err != nil || asked != 2 {
		t.Fatal(err, asked)
	}
	if fi, err := os.Stat(v.cache); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("cache file: %v %v", fi, err)
	}
	again := New(Config{Tickers: []string{"BBB", "AAA", "CCC"}, FetchAt: "06:00"}, dir, v.client)
	again.base, again.cache = v.base, v.cache
	again.load()
	if len(again.ticks[0].closes) == 0 || again.ticks[0].sym != "BBB" || len(again.ticks[2].closes) != 0 {
		t.Fatalf("loaded ticks: %+v", again.ticks)
	}
	later := fri.Add(time.Minute)
	if err := again.Fetch(context.Background(), later); err != nil || asked != 3 {
		t.Fatal("after a restart only the new symbol asks:", err, asked)
	}
	// a broken file gives empty tiles, not a crash
	if err := os.WriteFile(v.cache, []byte(`{"ticks":[{"sym":"AAA","dates":["x"],"closes":[1,2]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := New(Config{Tickers: []string{"AAA"}}, dir, v.client)
	bad.cache = v.cache
	bad.load()
	if len(bad.ticks[0].closes) != 0 {
		t.Fatal("a cache entry with unequal dates and closes was loaded")
	}
}

func TestLineScale(t *testing.T) {
	r := image.Rect(10, 20, 110, 60)
	v := []float64{5, 9, 7, 1, 3}
	if y := lineY(r, v, 10+25); y != r.Min.Y+2 { // the high is at index 1
		t.Fatalf("high at y %d", y)
	}
	if y := lineY(r, v, 10+75); y != r.Max.Y-2 { // the low is at index 3
		t.Fatalf("low at y %d", y)
	}
	flat := []float64{4, 4, 4}
	if y := lineY(r, flat, 50); y < r.Min.Y || y >= r.Max.Y {
		t.Fatal("flat line outside box", y)
	}
}

func TestFetchAndBar(t *testing.T) {
	v, _ := newTest(t, okHandler, "AAPL", "MSFT")
	if err := v.Fetch(context.Background(), fri); err != nil {
		t.Fatal(err)
	}
	if _, in := v.Bar(fri); in != "close Fri 4 Dec" {
		t.Fatal(in)
	}
	if len(v.ticks[0].closes) != 30 {
		t.Fatal("closes")
	}
}

func TestSchedule(t *testing.T) {
	v, _ := newTest(t, okHandler, "AAPL")
	if n := v.Next(fri); !n.Equal(fri) {
		t.Fatal("start must fetch at once", n)
	}
	// fetch on Friday 12:00 -> next is Saturday 06:00 (no weekend skip: the frame stays equal)
	v.Fetch(context.Background(), fri)
	want := time.Date(2026, 12, 5, 6, 0, 0, 0, utc)
	if n := v.Next(fri); !n.Equal(want) {
		t.Fatal(n)
	}
	// fetch Saturday 06:00 gives the Friday close again: same bar text, same data
	before := v.ticks[0].closes[29]
	sat := want
	v.Fetch(context.Background(), sat)
	if _, in := v.Bar(sat); in != "close Fri 4 Dec" || v.ticks[0].closes[29] != before {
		t.Fatal("weekend must keep the Friday close", in)
	}
	// a fetch before 06:00 waits for 06:00 the same day
	early := time.Date(2026, 12, 7, 5, 0, 0, 0, utc)
	v.Fetch(context.Background(), early)
	if n := v.Next(early); !n.Equal(time.Date(2026, 12, 7, 6, 0, 0, 0, utc)) {
		t.Fatal(n)
	}
}

func TestKeyMissingAndWrong(t *testing.T) {
	v, dir := newTest(t, okHandler, "AAPL")
	os.Remove(filepath.Join(dir, "stocks.key"))
	if err := v.Fetch(context.Background(), fri); err != ErrNoKey {
		t.Fatal(err)
	}
	if _, in := v.Bar(fri); in != "no key" {
		t.Fatal(in)
	}
	if n := v.Next(fri); !n.Equal(fri.Add(30 * time.Minute)) {
		t.Fatal("retry", n)
	}
	// with no key the notice replaces the tiles, also when the view holds data
	full := fixture()
	full.st = stNoKey
	bare, data := screen.NewSize(365, 173, false), screen.NewSize(365, 173, false)
	v.Paint(bare, bare.Bounds(), fri)
	full.Paint(data, data.Bounds(), fri)
	if !slices.Equal(bare.Pix, data.Pix) || !slices.Contains(bare.Pix, 1) {
		t.Error("the no key notice did not replace the tiles")
	}
	// the source says the key is wrong
	v2, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Error Message": "the parameter apikey is invalid or missing. Please claim your free API key"}`)
	}, "AAPL")
	if err := v2.Fetch(context.Background(), fri); err == nil || v2.st != stNoKey {
		t.Fatal("wrong key must show the notice", err)
	}
}

func TestRateLimitKeepsData(t *testing.T) {
	limited := false
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if limited {
			fmt.Fprint(w, `{"Information": "Thank you for using Alpha Vantage! Our standard API rate limit is 25 requests per day."}`)
			return
		}
		okHandler(w, r)
	}, "AAPL")
	v.Fetch(context.Background(), fri)
	limited = true
	next := fri.AddDate(0, 0, 3)
	if err := v.Fetch(context.Background(), next); err == nil {
		t.Fatal("want an error")
	}
	if len(v.ticks[0].closes) != 30 {
		t.Fatal("data lost")
	}
	if _, in := v.Bar(next); in != "limit, data 4 Dec" {
		t.Fatal(in)
	}
	if n := v.Next(next); n.Day() != next.AddDate(0, 0, 1).Day() {
		t.Fatal("limit waits for the next day", n)
	}
}

func TestUnknownTicker(t *testing.T) {
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("symbol") == "NOPE" {
			fmt.Fprint(w, `{"Error Message": "Invalid API call. Please retry or visit the documentation (https://www.alphavantage.co/documentation/) for TIME_SERIES_DAILY."}`)
			return
		}
		okHandler(w, r)
	}, "AAPL", "NOPE")
	if err := v.Fetch(context.Background(), fri); err != nil {
		t.Fatal(err)
	}
	if !v.ticks[0].hasData() || v.ticks[1].hasData() || !v.ticks[1].missing {
		t.Fatal("rows")
	}
}

func TestOfflineKeepsDataAndHidesKey(t *testing.T) {
	v, _ := newTest(t, okHandler, "RELIANCE.BSE")        // not US: New York has no close between the two fetches
	v.Fetch(context.Background(), fri.Add(-7*time.Hour)) // 05:00, before fetch_at: the fetch at 15:00 is due
	v.client.Transport = roundTrip(func(*http.Request) (*http.Response, error) { return nil, fmt.Errorf("dial tcp") })
	now := fri.Add(3 * time.Hour)
	err := v.Fetch(context.Background(), now)
	if err == nil || strings.Contains(err.Error(), "secretkey") || strings.Contains(err.Error(), "http") {
		t.Fatal(err)
	}
	if _, in := v.Bar(now); in != "offline, data 05:00" {
		t.Fatal(in)
	}
	if _, in := v.Bar(now.AddDate(0, 0, 2)); in != "offline, data 4 Dec" {
		t.Fatal(in)
	}
	if len(v.ticks[0].closes) != 30 {
		t.Fatal("data lost")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Windows has no Unix modes: os.Stat gives 0666 or 0444 for every file, so the mode check is off there.
func TestWideMode(t *testing.T) {
	for _, tc := range []struct {
		goos string
		mode os.FileMode
		ok   bool
	}{{"linux", 0o600, true}, {"darwin", 0o644, false}, {"linux", 0o666, false}, {"windows", 0o666, true}, {"windows", 0o444, true}} {
		if err := wideMode(tc.goos, tc.mode); tc.ok != (err == nil) {
			t.Errorf("%s mode %o: %v", tc.goos, tc.mode, err)
		}
	}
}

func TestLoadKeyModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes on Windows")
	}
	dir := t.TempDir()
	if _, err := LoadKey(dir); err != ErrNoKey {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "stocks.key")
	for _, tc := range []struct {
		mode os.FileMode
		ok   bool
	}{{0o600, true}, {0o400, true}, {0o640, false}, {0o604, false}, {0o644, false}, {0o666, false}} {
		os.Remove(p)
		os.WriteFile(p, []byte(" abc \n"), tc.mode)
		os.Chmod(p, tc.mode)
		k, err := LoadKey(dir)
		if tc.ok != (err == nil) || (tc.ok && k != "abc") {
			t.Fatalf("mode %o: %q %v", tc.mode, k, err)
		}
	}
	os.Chmod(p, 0o600)
	os.WriteFile(p, []byte("  \n"), 0o600)
	if _, err := LoadKey(dir); err != ErrNoKey {
		t.Fatal("empty key", err)
	}
}

// fixture gives a view with 6 invented tickers, one with 2 closes only, set without any call.
func fixture() *View {
	v := New(Config{Tickers: []string{"AAPL", "MSFT", "NVDA", "GOOGL", "TSLA", "RELIANCE.BSE"}}, "", nil)
	for i, s := range []float64{231, 448, 138, 176, 342, 1412} {
		days, cl := walk(uint64(7+i), s, 30, fri)
		v.ticks[i] = tick{sym: v.cfg.Tickers[i], series: series{dates: days, closes: cl}}
	}
	return v
}

func TestGolden(t *testing.T) {
	v := fixture()
	// stocks gets a box of 401 px next to agents or repos, and half the row (362 px) next to contributions
	mashup := &views.Mashup{Names: [4]string{"agents", "stocks", "contributions", "stocks"}, Parts: [4]views.View{nil, v, v, v}}
	for _, tc := range []struct {
		name string
		w, h int
		v    views.View
	}{
		{"800x480", 800, 480, v}, {"480x800", 480, 800, v}, {"296x128", 296, 128, v},
		// the real mashup: boxes of 401 x 177 and 362 x 177, or 202 x 337 on a tall panel
		{"mashup-800x480", 800, 480, mashup}, {"mashup-480x800", 480, 800, mashup},
	} {
		c := screen.NewSize(tc.w, tc.h, false)
		views.Frame(c, tc.v, fri)
		var buf bytes.Buffer
		if err := png.Encode(&buf, c.Paletted); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join("testdata", "stocks-"+tc.name+".png")
		if os.Getenv("UPDATE") != "" {
			os.MkdirAll("testdata", 0o755)
			os.WriteFile(p, buf.Bytes(), 0o644)
			continue
		}
		want, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(want, buf.Bytes()) {
			t.Errorf("%s differs from golden (UPDATE=1 to refresh)", tc.name)
		}
	}
}

// A burst limit (about 1 request a second) retries in 2 minutes; the raw text, which can hold the key, stays out of the error.
func TestBurstLimitRetriesSoon(t *testing.T) {
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Information": "Thank you for using Alpha Vantage! Please consider spreading out your free API requests more sparingly (1 request per second). We have detected your API key as SECRETKEY123."}`)
	}, "AAPL")
	err := v.Fetch(context.Background(), fri)
	if err == nil || err.Error() != "rate limit (per second)" {
		t.Fatalf("error %v, want rate limit (per second)", err)
	}
	if n := v.Next(fri); !n.Equal(fri.Add(2 * time.Minute)) {
		t.Fatal("a burst limit retries in 2 minutes", n)
	}
}

func TestLimitKinds(t *testing.T) {
	for in, want := range map[string]string{
		"Our standard API rate limit is 25 requests per day.":                          "rate limit (per day)",
		"Please consider spreading out your free API requests (1 request per second).": "rate limit (per second)",
		"Thank you for using Alpha Vantage! This is a premium endpoint.":               "premium only",
		"Something new.": "rate limit",
		// the full texts of the free key name the premium plans too: the limit kind comes first
		"We have detected your API key as DEMO and our standard API rate limit is 25 requests per day. Please subscribe to any of the premium plans at https://www.alphavantage.co/premium/ to instantly remove all daily rate limits.":                                               "rate limit (per day)",
		"Thank you for using Alpha Vantage! Please consider spreading out your free API requests more sparingly (1 request per second). You may subscribe to any of the premium plans at https://www.alphavantage.co/premium/ to lift the free key rate limit (25 requests per day).": "rate limit (per second)",
	} {
		if got := limitKind(in).Error(); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// A US ticker has no suffix and shows "$". A suffix shows its currency where the exchange is sure, else nothing.
func TestCurrency(t *testing.T) {
	for sym, want := range map[string]string{
		"AAPL": "$", "RELIANCE.BSE": "₹", "TCS.NSE": "₹", "VOD.LON": "GBX ", "SAP.DEX": "€", "XYZ.UNKNOWN": "",
	} {
		if got := currency(sym); got != want {
			t.Errorf("currency(%q) = %q, want %q", sym, got, want)
		}
	}
	tk := tick{sym: "AAPL", closes: []float64{1, 1234.5}}
	if got := tk.last(); got != "$1,234.50" {
		t.Errorf("last = %q", got)
	}
}

// A US symbol asks only when New York had a new close: the Friday and Saturday fetches in India ask, Sunday and
// Monday do not, Tuesday does. A symbol of another exchange keeps the daily slot.
func TestUSWeekendSkip(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	asked := map[string]int{}
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		asked[r.URL.Query().Get("symbol")]++
		okHandler(w, r)
	}, "AAPL", "RELIANCE.BSE")
	want := []int{1, 2, 2, 2, 3} // AAPL after each fetch, Friday to Tuesday
	for i, n := range want {
		at := time.Date(2026, 12, 4+i, 6, 0, 0, 0, ist) // 06:00 in India is 19:30 the day before in New York
		if err := v.Fetch(context.Background(), at); err != nil {
			t.Fatal(err)
		}
		if asked["AAPL"] != n || asked["RELIANCE.BSE"] != i+1 {
			t.Fatalf("%s: AAPL asked %d times, want %d; RELIANCE.BSE %d, want %d", at.Weekday(), asked["AAPL"], n, asked["RELIANCE.BSE"], i+1)
		}
	}
}

// A server error is "offline" with no URL in the error, so the key stays out of the log.
func TestServerErrorIsOffline(t *testing.T) {
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "apikey="+r.URL.Query().Get("apikey"), http.StatusInternalServerError)
	}, "AAPL")
	err := v.Fetch(context.Background(), fri)
	if err == nil || err.Error() != "offline" {
		t.Fatalf("error %v, want offline", err)
	}
	if _, in := v.Bar(fri); in != "offline" {
		t.Errorf("instance %q", in)
	}
}

// A FetchAt that does not parse gives the daily fetch at 06:00.
func TestFetchAtDefault(t *testing.T) {
	v := New(Config{Tickers: []string{"AAPL"}, FetchAt: "late"}, "", nil)
	if h, m := v.fetchAt(); h != 6 || m != 0 {
		t.Errorf("fetchAt %d:%02d, want 6:00", h, m)
	}
}

// When the context ends inside the loop, the answers already fetched are kept: each one cost a request of the daily limit.
func TestCancelKeepsFetchedAnswers(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	n := 0
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if n++; n == 3 {
			cancel()
			<-r.Context().Done() // no answer: else the client can read it before it sees the cancel
			return
		}
		okHandler(w, r)
	}, "A.BSE", "B.BSE", "C.BSE")
	if err := v.Fetch(ctx, fri); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want context.Canceled", err)
	}
	got := 0
	for _, tk := range v.snapshot() {
		if len(tk.closes) > 0 {
			got++
		}
	}
	if got != 2 {
		t.Fatalf("%d answers kept, want 2", got)
	}
	if !v.last.IsZero() {
		t.Fatal("a cut-off pass changed the view state")
	}
}

// A pass with no answers (cancel at once, or offline) writes no cache; a cut-off pass with one answer writes it.
func TestCacheWrittenOnlyWithAnswers(t *testing.T) {
	for _, c := range []struct {
		name    string
		cancel  int // cancel at this request; 0 never
		offline bool
		want    bool
	}{
		{"cancel before any answer", 1, false, false},
		{"offline, no answer", 0, true, false},
		{"cancel after one answer", 2, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			n := 0
			v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
				if n++; n == c.cancel {
					cancel()
					<-r.Context().Done()
					return
				}
				okHandler(w, r)
			}, "A.BSE", "B.BSE")
			if c.offline {
				v.client.Transport = roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("dial") })
			}
			v.cache = filepath.Join(t.TempDir(), "stocks.json")
			_ = v.Fetch(ctx, fri)
			if _, err := os.Stat(v.cache); (err == nil) != c.want {
				t.Fatalf("cache written %v, want %v", err == nil, c.want)
			}
		})
	}
}

// A bad answer keeps the old closes and takes the new time; a symbol with no closes shows the bad answer. A good answer
// replaces old closes.
func TestBadAnswerKeepsOldCloses(t *testing.T) {
	bad := false
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if bad && r.URL.Query().Get("symbol") == "A.BSE" {
			fmt.Fprint(w, `{"Error Message": "Invalid API call."}`)
			return
		}
		okHandler(w, r)
	}, "A.BSE", "B.BSE")
	if err := v.Fetch(t.Context(), fri); err != nil {
		t.Fatal(err)
	}
	bad = true
	v.ticks[1] = tick{sym: "B.BSE", series: series{dates: []string{"x"}, closes: []float64{1}}} // old closes, a good answer replaces them
	later := fri.Add(24 * time.Hour)
	if err := v.Fetch(t.Context(), later); err != nil {
		t.Fatal(err)
	}
	if a := v.ticks[0]; len(a.closes) != 30 || a.missing || !a.at.Equal(later) {
		t.Fatalf("old data not kept: %d closes, missing %v, at %v", len(a.closes), a.missing, a.at)
	}
	if len(v.ticks[1].closes) != 30 {
		t.Fatal("a good answer did not replace the old closes")
	}
	bad = true
	v.ticks[0] = tick{sym: "A.BSE"}
	if err := v.Fetch(t.Context(), later.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if a := v.ticks[0]; len(a.closes) != 0 || !a.missing {
		t.Fatalf("a symbol with no closes must show the bad answer: %+v", a)
	}
}

// The view keeps at most 6 tickers.
func TestTickerLimit(t *testing.T) {
	for n, want := range map[int]int{6: 6, 7: 6} {
		syms := []string{"A", "B", "C", "D", "E", "F", "G"}[:n]
		if got := len(New(Config{Tickers: syms}, t.TempDir(), nil).ticks); got != want {
			t.Errorf("%d tickers: kept %d, want %d", n, got, want)
		}
	}
}

// Bar names the time of the last good data only on the same day and within 24 h; else it names the date.
func TestBarDataDate(t *testing.T) {
	at := time.Date(2026, 12, 4, 23, 0, 0, 0, utc)
	for _, c := range []struct {
		name string
		st   state
		now  time.Time
		want string
	}{
		{"same day", stOffline, at.Add(30 * time.Minute), "offline, data 23:00"},
		{"next day, under 24 h", stOffline, at.Add(2 * time.Hour), "offline, data 4 Dec"},
		{"exactly 24 h", stOffline, at.Add(24 * time.Hour), "offline, data 4 Dec"},
		{"a month later", stOffline, at.AddDate(0, 1, 0), "offline, data 4 Dec"},
		{"limit, same day", stLimit, at.Add(30 * time.Minute), "limit, data 4 Dec"},
	} {
		v := New(Config{Tickers: []string{"A"}}, t.TempDir(), nil)
		v.st, v.goodAt = c.st, at
		if _, got := v.Bar(c.now); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// load takes a cache file of exactly 1 MiB, refuses one byte more, and refuses prices of 0 and 1e12.
func TestLoadLimits(t *testing.T) {
	entry := func(price string) string {
		return `{"ticks":[{"sym":"A","dates":["2026-12-04"],"closes":[` + price + `]}]}`
	}
	pad := func(s string, n int) string { return s + strings.Repeat(" ", n-len(s)) }
	for _, c := range []struct {
		name, file string
		want       bool
	}{
		{"1 MiB", pad(entry("1"), 1<<20), true},
		{"1 MiB + 1", pad(entry("1"), 1<<20+1), false},
		{"price 0", entry("0"), false},
		{"price 1e12", entry("1e12"), false},
		{"price 1", entry("1"), true},
	} {
		v := New(Config{Tickers: []string{"A"}}, t.TempDir(), nil)
		v.cache = filepath.Join(t.TempDir(), "stocks.json")
		if err := os.WriteFile(v.cache, []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		v.load()
		if got := len(v.ticks[0].closes) == 1; got != c.want {
			t.Errorf("%s: loaded %v, want %v", c.name, got, c.want)
		}
	}
}

// parse keeps the newest 30 dates, oldest first, with their closes: all of 30, and the last 30 of 31 or 40.
func TestParseKeepsNewest30(t *testing.T) {
	for _, n := range []int{30, 31, 40} {
		days, cl := walk(3, 50, n, fri)
		s, _, _ := parse([]byte(body("X", days, cl)), "")
		if len(s.dates) != 30 || len(s.closes) != 30 {
			t.Fatalf("%d dates: kept %d dates, %d closes", n, len(s.dates), len(s.closes))
		}
		if s.dates[0] != days[n-30] || s.dates[29] != days[n-1] || s.closes[29] != math.Round(cl[n-1]*1e4)/1e4 {
			t.Errorf("%d dates: first %s, last %s at %v", n, s.dates[0], s.dates[29], s.closes[29])
		}
	}
}

// Symbol B has no answer for 3 weeks. Its tile shows the date of its own last close, not the one of the bar.
func TestOldTileShowsOwnDate(t *testing.T) {
	at := fri
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("symbol") == "B.BSE" && at.After(fri) {
			fmt.Fprint(w, `{"Error Message": "Invalid API call."}`)
			return
		}
		days, cl := walk(1, 100, 40, at)
		fmt.Fprint(w, body(r.URL.Query().Get("symbol"), days, cl))
	}, "A.BSE", "B.BSE")
	for _, d := range []int{0, 21} {
		at = fri.AddDate(0, 0, d)
		if err := v.Fetch(context.Background(), at); err != nil {
			t.Fatal(err)
		}
	}
	ts := v.snapshot()
	markOld(ts)
	if ts[0].old != "" || ts[1].old != "4 Dec" || pctText(ts[1]) != "4 Dec" || strings.HasSuffix(pctText(ts[0]), "Dec") {
		t.Errorf("old marks %q %q, texts %q %q", ts[0].old, ts[1].old, pctText(ts[0]), pctText(ts[1]))
	}
}

// A page that is not an answer, with HTTP 200, for every symbol is a failed pass: the old data stays, and a new try
// comes in 30 min. A symbol that the source names as unknown is not a failure.
func TestBadBodyIsFailure(t *testing.T) {
	for _, bad := range []string{"<html>maintenance</html>", "{}", `{"Meta Data":{},"Time Series (Daily)":{}}`} {
		down := false
		v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			if down {
				fmt.Fprint(w, bad)
				return
			}
			okHandler(w, r)
		}, "A.BSE", "B.BSE")
		v.Fetch(context.Background(), fri)
		down = true
		next := fri.AddDate(0, 0, 3)
		if err := v.Fetch(context.Background(), next); err == nil || v.st != stOffline || len(v.ticks[0].closes) == 0 || !v.Next(next).Equal(next.Add(30*time.Minute)) {
			t.Errorf("%s: err %v, state %d, next %v", bad, err, v.st, v.Next(next))
		}
	}
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"Error Message": "Invalid API call."}`) }, "NOPE")
	if err := v.Fetch(context.Background(), fri); err != nil || v.st != stOK {
		t.Errorf("an unknown symbol: err %v, state %d", err, v.st)
	}
}

// The source answers for another symbol than the request: the tile keeps its data.
func TestOtherSymbolRefused(t *testing.T) {
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		days, cl := walk(1, 100, 40, fri)
		fmt.Fprint(w, body("OTHER", days, cl))
	}, "AAPL")
	if err := v.Fetch(context.Background(), fri); err == nil || v.ticks[0].hasData() {
		t.Errorf("err %v, tile has data %v", err, v.ticks[0].hasData())
	}
	if _, oc, _ := parse([]byte(body("aapl", []string{"2026-12-04"}, []float64{1})), "AAPL"); oc != okData {
		t.Errorf("the same symbol in another case: outcome %v", oc)
	}
}

// A US symbol fetched soon after 16:30 New York, before the source has that close, asks again the same evening.
// It asks again at most twice, and it does not skip the weekend before it has the close.
func TestFetchJustAfterClose(t *testing.T) {
	end := time.Date(2026, 12, 3, 12, 0, 0, 0, utc) // Thursday is the newest close
	n := 0
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		n++
		days, cl := walk(1, 100, 40, end)
		fmt.Fprint(w, body("AAPL", days, cl))
	}, "AAPL")
	at := time.Date(2026, 12, 4, 16, 35, 0, 0, newYork)
	if err := v.Fetch(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	if next := v.Next(at); !next.Equal(at.Add(time.Hour)) {
		t.Fatalf("next try %v, want in 1 h", next)
	}
	end = end.AddDate(0, 0, 1) // the Friday close comes
	at = at.Add(time.Hour)
	if err := v.Fetch(context.Background(), at); err != nil || n != 2 {
		t.Fatal(err, n)
	}
	if next := v.Next(at); next.Before(at.Add(2 * time.Hour)) {
		t.Errorf("with the close in, the next try is %v", next)
	}
	v.Fetch(context.Background(), at.AddDate(0, 0, 1)) // Saturday: no new close
	if n != 2 {
		t.Errorf("%d requests, the weekend asked again", n)
	}
}

// A config edit keeps the 1 h retry of a late US close.
func TestEditKeepsRetry(t *testing.T) {
	days, cl := walk(1, 100, 40, time.Date(2026, 12, 3, 12, 0, 0, 0, utc))
	v, dir := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body("AAPL", days, cl))
	}, "AAPL")
	at := time.Date(2026, 12, 4, 16, 35, 0, 0, newYork)
	if err := v.Fetch(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	n := New(Config{Tickers: []string{"AAPL"}, FetchAt: "06:00"}, dir, v.client)
	n.Carry(v)
	if next := n.Next(at); !next.Equal(at.Add(time.Hour)) {
		t.Errorf("after the edit the next try is %v, want in 1 h", next)
	}
}

// A redirect is not followed: the Referer header would give the URL, with the key, to the other server.
func TestRedirectKeepsKeyHome(t *testing.T) {
	var seen []string
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.String()+" "+r.Referer())
	}))
	t.Cleanup(other.Close)
	home := httptest.NewTLSServer(http.RedirectHandler(other.URL, http.StatusFound))
	t.Cleanup(home.Close)
	v := New(Config{Tickers: []string{"AAPL"}}, t.TempDir(), nil)
	v.client.Transport, v.base = home.Client().Transport, home.URL // the test certificate, and the client of New
	if _, err := v.get(t.Context(), "secretkey", "AAPL", fri); err == nil {
		t.Error("a redirect answer counts as data")
	}
	if len(seen) > 0 {
		t.Errorf("the other server got %q", seen)
	}
}

// The context ends right after the last answer came. The pass still returns the cancel, and keeps the answer. The
// transport cancels after it makes the answer, so no race decides what the client sees.
func TestCancelAfterLastAnswer(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	v, _ := newTest(t, okHandler, "A.BSE")
	days, cl := walk(1, 100, 40, fri)
	v.client = &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		cancel()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body("A.BSE", days, cl)))}, nil
	})}
	if err := v.Fetch(ctx, fri); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want context.Canceled", err)
	}
	if !v.ticks[0].hasData() || !v.last.IsZero() {
		t.Errorf("answer kept %v, state changed %v", v.ticks[0].hasData(), !v.last.IsZero())
	}
}

// LoadKey reads at most 4 KiB of the file that it opened and checked.
func TestLoadKeyLimit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "stocks.key"), []byte(strings.Repeat("k", 10000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if k, err := LoadKey(dir); err != nil || len(k) != 4096 {
		t.Errorf("key of %d bytes, err %v", len(k), err)
	}
}

// A price that does not fit loses its decimals, then its sign: a cut price reads as another price.
func TestShortPrice(t *testing.T) {
	tk := tick{sym: "TSCO.LON", series: series{closes: []float64{1412.5}}}
	st := views.Text16
	for _, want := range []string{"GBX 1,412.50", "GBX 1,413", "1,413"} {
		if got := tk.short(st, st.Width(want)); got != want {
			t.Errorf("%d px: %q, want %q", st.Width(want), got, want)
		}
	}
}

// The free key allows 25 requests a day. "Fetch now" again and again, also with a restart, stops there, and the next
// New York day starts a new count.
func TestDayQuota(t *testing.T) {
	calls := 0
	v, dir := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		okHandler(w, r)
	}, "A.BSE", "B.BSE", "C.BSE", "D.BSE", "E.BSE", "F.BSE")
	var err error
	for i := range 10 {
		v.Stale()
		err = v.Fetch(context.Background(), fri.Add(time.Duration(i)*time.Second))
	}
	if calls != 25 || !errors.Is(err, errQuota) {
		t.Fatalf("10 fetches: %d calls, %v", calls, err)
	}
	if _, state := v.Bar(fri); !strings.HasPrefix(state, "limit") {
		t.Errorf("the title bar says %q", state)
	}
	again := New(v.cfg, dir, v.client) // a restart of the app
	again.base = v.base
	_ = again.Fetch(context.Background(), fri.Add(time.Minute))
	if calls != 25 {
		t.Fatalf("after a restart: %d calls", calls)
	}
	// 04:59 UTC on 5 Dec is still 4 Dec in New York.
	_ = again.Fetch(context.Background(), time.Date(2026, 12, 5, 4, 59, 0, 0, utc))
	if calls != 25 {
		t.Fatalf("before New York midnight: %d calls", calls)
	}
	again.Stale()
	if err := again.Fetch(context.Background(), time.Date(2026, 12, 5, 5, 1, 0, 0, utc)); err != nil || calls != 31 {
		t.Fatalf("on the next day: %d calls, %v", calls, err)
	}
}

// A source that answers no JSON is asked less and less often: the wait doubles from 30 min up to fetch_at. A good
// answer and a new day start again.
func TestFailedPassBacksOff(t *testing.T) {
	bad := true
	v, _ := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if bad {
			fmt.Fprint(w, "<html>maintenance</html>")
			return
		}
		okHandler(w, r)
	}, "A.BSE")
	now := time.Date(2026, 12, 2, 6, 0, 0, 0, utc)
	step := func(want time.Duration) {
		t.Helper()
		_ = v.Fetch(context.Background(), now)
		next := v.Next(now)
		if got := next.Sub(now); got != want {
			t.Fatalf("at %v the wait is %v, want %v", now, got, want)
		}
		now = next
	}
	for _, m := range []int{30, 60, 120, 240, 480} {
		step(time.Duration(m) * time.Minute)
	}
	step(8*time.Hour + 30*time.Minute) // 21:30: a wait of 16 h would pass fetch_at
	step(30 * time.Minute)             // 06:00: a new day
	step(time.Hour)
	bad = false
	v.Stale()
	step(24*time.Hour - now.Sub(time.Date(2026, 12, 3, 6, 0, 0, 0, utc)))
	bad = true
	v.Stale()
	step(30 * time.Minute)
}

// A first fetch that fails leaves tickers with no close: each layout must still paint them.
func TestPaintNoData(t *testing.T) {
	v := New(Config{Tickers: []string{"A", "B", "C", "D", "E", "F"}}, "", nil)
	mashup := &views.Mashup{Names: [4]string{"stocks", "stocks", "stocks", "stocks"}, Parts: [4]views.View{v, v, v, v}}
	for _, tc := range []struct {
		w, h int
		v    views.View
	}{{800, 480, v}, {296, 128, v}, {800, 480, mashup}, {480, 800, mashup}} {
		views.Frame(screen.NewSize(tc.w, tc.h, false), tc.v, fri) // no panic
	}
}

// A config edit keeps the failure state and the wait: else the bar hides "offline", or the back off starts again and
// uses more of the 25 daily calls.
func TestEditKeepsFailure(t *testing.T) {
	down := false
	v, dir := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if down {
			fmt.Fprint(w, "<html>maintenance</html>")
			return
		}
		okHandler(w, r)
	}, "A.BSE")
	_ = v.Fetch(context.Background(), fri)
	down = true
	at := fri.AddDate(0, 0, 3)
	_ = v.Fetch(context.Background(), at)
	_ = v.Fetch(context.Background(), at)
	n := New(Config{Tickers: []string{"A.BSE"}, FetchAt: "06:00"}, dir, v.client)
	n.Carry(v)
	if _, in := n.Bar(at); in != "offline, data 4 Dec" {
		t.Errorf("after the edit the bar says %q", in)
	}
	if next := n.Next(at); !next.Equal(at.Add(time.Hour)) {
		t.Errorf("after the edit the next try is %v, want in 1 h", next)
	}
}
