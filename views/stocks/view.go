// Package stocks is the stock prices view: end of day prices from Alpha Vantage.
// Its View is a views.View. Privacy: symbols, prices and changes only.
package stocks

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // New York time on systems with no zone files (Windows)

	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/views"
)

// init registers the stocks view. Its cache file is in the user cache folder, and the view reads it at once.
func init() {
	views.Register("stocks", func(cfg config.View, dir string) views.View {
		v := New(Config{Tickers: cfg.Tickers, FetchAt: cfg.FetchAt}, dir, nil)
		if d, err := os.UserCacheDir(); err == nil {
			v.cache = filepath.Join(d, "stillboard", "stocks.json")
			v.load()
		}
		return v
	})
}

// defaultBase is the Alpha Vantage endpoint.
const defaultBase = "https://www.alphavantage.co/query"

// Config holds the options of the view.
type Config struct {
	Tickers []string // 1 to 6 symbols in the form of the source, such as RELIANCE.BSE
	FetchAt string   // "HH:MM" local time of the daily fetch, default "06:00"
}

// state is the state of the last fetch.
type state int

const (
	stOK state = iota
	stNoKey
	stLimit
	stOffline
)

// tick is one ticker with its last answer.
type tick struct {
	sym string
	at  time.Time // when the source last answered for sym, zero before that
	series
	missing bool   // the source has no series for the symbol
	early   bool   // a US answer lacked the newest close: ask again at the next pass (see early)
	old     string // set for painting: the date of the last close, when another symbol has a newer one
}

// callGap is the wait between two ticker requests. Tests set it to 0.
var callGap = 1200 * time.Millisecond

// View is the stock prices view. A mutex guards its data.
type View struct {
	cfg    Config
	dir    string
	client *http.Client
	base   string // the API endpoint
	cache  string // the file that keeps the last answers over a restart; "" keeps none

	mu     sync.Mutex
	ticks  []tick
	st     state
	last   time.Time // time of the last attempt, zero before the first
	goodAt time.Time // time of the last fetch that gave data
	burst  bool      // the last limit was the per-second one
	fails  int       // the failed passes in a row of this fetch_at day: each one doubles the wait of Next
	retry  time.Time // a US answer lacked the newest close: ask again then; zero for none
}

// New makes a view. dir holds stocks.key. A nil client gets a client with a 20 s timeout that follows no redirect.
func New(cfg Config, dir string, client *http.Client) *View {
	if client == nil {
		client = &http.Client{
			Timeout: 20 * time.Second,
			// a redirect would send the URL, with the key, as the Referer of the next request
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	if len(cfg.Tickers) > 6 {
		cfg.Tickers = cfg.Tickers[:6]
	}
	v := &View{cfg: cfg, dir: dir, client: client, base: defaultBase}
	for _, s := range cfg.Tickers {
		v.ticks = append(v.ticks, tick{sym: s, missing: true})
	}
	return v
}

// Fetch gets one daily series per ticker. On an error it keeps the last good data and sets the state.
func (v *View) Fetch(ctx context.Context, now time.Time) error {
	// Step 1: read the key.
	key, err := LoadKey(v.dir)
	if err != nil {
		v.setState(now, stNoKey)
		return err
	}
	// Step 2: ask for each ticker that is due.
	got, st, failure := v.ask(ctx, key, now)
	// Step 3: keep the answers and the state, then write the cache.
	v.mu.Lock()
	defer v.mu.Unlock()
	for i, t := range got {
		if t.missing && len(v.ticks[i].closes) > 0 {
			v.ticks[i].at = t.at // keep the old data on a bad answer
			continue
		}
		v.ticks[i] = t
	}
	v.early(got, now)
	if ctx.Err() != nil { // each answer cost a request: keep them, but a cut-off pass says nothing on the state
		if len(got) > 0 {
			v.save()
		}
		return ctx.Err() // also when the last answer came before the cancel
	}
	switch {
	case st == stOK:
		v.fails = 0
	case v.slot(now).After(v.last):
		v.fails = 1 // a new day starts the waits again
	default:
		v.fails++
	}
	v.last, v.st = now, st
	v.burst = st == stLimit && errors.Is(failure, errBurst)
	if len(got) > 0 && st == stOK {
		v.goodAt = now
	}
	if len(got) > 0 {
		v.save()
	}
	return failure
}

// ask requests the series of each ticker that is due at now, [callGap] apart. The first error stops it. It gives the
// answers by tick index, the state of the pass and its first error.
func (v *View) ask(ctx context.Context, key string, now time.Time) (map[int]tick, state, error) {
	got := make(map[int]tick)
	due, asked, bad := v.slot(now), 0, 0
	for i, t := range v.snapshot() {
		// Step 1: skip a ticker that cannot have a new close.
		if !t.at.IsZero() && !t.early && !t.at.Before(due) {
			continue // fetched since the last fetch_at, for example before a reorder
		}
		if !t.at.IsZero() && !t.early && usClosedSince(t.sym, t.at, now) {
			continue // a weekend: the answer would be the same close
		}
		// Step 2: wait for the gap after the last request, then ask.
		if asked++; asked > 1 && callGap > 0 { // the free key allows about one request a second
			select {
			case <-ctx.Done():
				return got, stOK, ctx.Err()
			case <-time.After(callGap):
			}
		}
		body, err := v.get(ctx, key, t.sym, now)
		if errors.Is(err, errQuota) {
			return got, stLimit, err
		}
		if err != nil {
			if ctx.Err() != nil {
				return got, stOK, ctx.Err()
			}
			return got, stOffline, err
		}
		// Step 3: keep the series, or the bad answer. A key or limit error ends the pass.
		s, oc, err := parse(body, t.sym)
		switch oc {
		case okData:
			got[i] = tick{sym: t.sym, at: now, series: s}
		case errUnknown:
			got[i] = tick{sym: t.sym, at: now, missing: true}
		case errBad:
			bad++
			got[i] = tick{sym: t.sym, at: now, missing: true}
		case errKey:
			return got, stNoKey, err
		case errLimit:
			return got, stLimit, err
		}
	}
	if bad > 0 && bad == asked { // no answer was an answer: a failed pass, not a good one with no data
		return map[int]tick{}, stOffline, errors.New("stocks: no answer held a series")
	}
	return got, stOK, nil
}

// cacheFile is the form of the cache file. It holds public prices only, never the key.
type cacheFile struct {
	GoodAt time.Time    `json:"good_at"`
	Ticks  []cachedTick `json:"ticks"`
}

// cachedTick is one tick in the cache file.
type cachedTick struct {
	Sym     string    `json:"sym"`
	At      time.Time `json:"at"`
	Dates   []string  `json:"dates"`
	Closes  []float64 `json:"closes"`
	Missing bool      `json:"missing,omitempty"`
}

// save writes the answers to the cache file, so a restart shows them at once and asks only for what is due. Call it
// with v.mu held. A failed write only costs requests after the next restart.
func (v *View) save() {
	if v.cache == "" {
		return
	}
	f := cacheFile{GoodAt: v.goodAt}
	for _, t := range v.ticks {
		f.Ticks = append(f.Ticks, cachedTick{t.sym, t.at, t.dates, t.closes, t.missing})
	}
	if b, err := json.Marshal(f); err == nil {
		_ = config.WriteFile(v.cache, b)
	}
}

// load fills the ticks from the cache file. A symbol that the file does not hold, or holds with bad data, stays empty.
func (v *View) load() {
	b, err := os.ReadFile(v.cache)
	if err != nil || len(b) > 1<<20 {
		return
	}
	var f cacheFile
	if json.Unmarshal(b, &f) != nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range f.Ticks {
		ok := len(c.Dates) == len(c.Closes) && len(c.Closes) <= 30
		for _, p := range c.Closes {
			ok = ok && p > 0 && p < 1e12 // the same rule as parse
		}
		for i := range v.ticks {
			if ok && v.ticks[i].sym == c.Sym {
				v.ticks[i] = tick{sym: c.Sym, at: c.At, missing: c.Missing, series: series{dates: c.Dates, closes: c.Closes}}
				v.goodAt = f.GoodAt
			}
		}
	}
}

// Carry takes the data of the view that v replaces after a config edit. A kept symbol keeps its series, so the edit
// fetches only new symbols.
func (v *View) Carry(old views.View) {
	o, ok := old.(*View)
	if !ok {
		return
	}
	o.mu.Lock()
	had := map[string]tick{}
	for _, t := range o.ticks {
		had[t.sym] = t
	}
	last, st, goodAt, burst, retry, fails := o.last, o.st, o.goodAt, o.burst, o.retry, o.fails
	o.mu.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	for i, t := range v.ticks {
		if h, ok := had[t.sym]; ok {
			v.ticks[i] = h
		}
	}
	v.last, v.st, v.goodAt, v.burst, v.retry, v.fails = last, st, goodAt, burst, retry, fails
}

// Stale makes the next fetch ask for every symbol at once ("Fetch now", a new key). The data stays on the display
// until the answers come.
func (v *View) Stale() {
	v.mu.Lock()
	defer v.mu.Unlock()
	for i := range v.ticks {
		v.ticks[i].at = time.Time{}
	}
	v.last, v.fails = time.Time{}, 0
}

// newYork is the zone of the US closes. It is nil when the zone data is missing.
var newYork, _ = time.LoadLocation("America/New_York")

// usClosedSince reports whether sym is a US symbol (no exchange suffix) and New York had no new close after at.
// A close counts at 16:30 New York time on a weekday.
// shortcut: exchange holidays still cost one request each; add a holiday list if the daily limit gets tight.
func usClosedSince(sym string, at, now time.Time) bool {
	if strings.Contains(sym, ".") || newYork == nil {
		return false
	}
	return !lastClose(now).After(at)
}

// slot gives the last fetch_at time at or before now.
func (v *View) slot(now time.Time) time.Time {
	h, m := v.fetchAt()
	s := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
	if s.After(now) {
		s = s.AddDate(0, 0, -1)
	}
	return s
}

// snapshot gives a copy of the ticks.
func (v *View) snapshot() []tick {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]tick(nil), v.ticks...)
}

// setState records a failed attempt at now with state s.
func (v *View) setState(now time.Time, s state) {
	v.mu.Lock()
	v.last, v.st = now, s
	v.mu.Unlock()
}

// Next gives the next fetch: now at start, then each day at FetchAt. It gives now for an added symbol, and a time
// for a late US close. A failed pass retries with a wait that doubles from 30 min (2 min for a per-second limit).
// A weekend or a holiday gives the old close, so the frame does not change.
func (v *View) Next(now time.Time) time.Time {
	// Step 1: read the state. At start, fetch at once.
	v.mu.Lock()
	last, st, burst, retry, fails := v.last, v.st, v.burst, v.retry, v.fails
	added := false // a symbol that the source never answered for: an edit added it
	for _, t := range v.ticks {
		added = added || t.at.IsZero()
	}
	v.mu.Unlock()
	if last.IsZero() {
		return now
	}
	// Step 2: find the next fetch_at time.
	h, m := v.fetchAt()
	daily := time.Date(last.Year(), last.Month(), last.Day(), h, m, 0, 0, last.Location())
	if !daily.After(last) {
		daily = daily.AddDate(0, 0, 1)
	}
	// Step 3: back off after a failed pass.
	if burst || st == stOffline || st == stNoKey { // a daily limit waits for fetch_at
		wait := 30 * time.Minute
		if burst { // a per-second limit passes soon
			wait = 2 * time.Minute
		}
		// fails is 0 when no request went out (no key file): that look stays at the first wait
		if next := last.Add(wait << min(max(fails-1, 0), 10)); next.Before(daily) {
			return next
		}
		return daily
	}
	// Step 4: fetch early for an added symbol or a late close.
	if added && st == stOK {
		return now
	}
	if !retry.IsZero() && st == stOK {
		return retry
	}
	return daily
}

// fetchAt gives the hour and minute of FetchAt. Config checks the form; another value gives 06:00.
func (v *View) fetchAt() (int, int) {
	t, err := time.Parse("15:04", v.cfg.FetchAt)
	if err != nil {
		return 6, 0
	}
	return t.Hour(), t.Minute()
}

// Bar gives the title and the instance text of the title bar.
func (v *View) Bar(now time.Time) (string, string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	// Step 1: name a failure, with the time of the last good data.
	switch v.st {
	case stNoKey:
		return "Stocks", "no key"
	case stOffline, stLimit:
		word := "offline"
		if v.st == stLimit {
			word = "limit"
		}
		at := v.goodAt
		if at.IsZero() {
			return "Stocks", word
		}
		w := at.Format("15:04")
		if v.st == stLimit || now.Sub(at) > 24*time.Hour || at.Day() != now.Day() {
			w = at.Format("2 Jan")
		}
		return "Stocks", word + ", data " + w
	}
	// Step 2: else name the day of the newest close.
	day := newest(v.ticks)
	if day == "" {
		return "Stocks", ""
	}
	nt, _ := time.ParseInLocation("2006-01-02", day, now.Location())
	return "Stocks", "close " + nt.Format("Mon 2 Jan")
}

// lastClose gives the time of the last US close at or before now: 16:30 New York time on a weekday.
func lastClose(now time.Time) time.Time {
	ny := now.In(newYork)
	c := time.Date(ny.Year(), ny.Month(), ny.Day(), 16, 30, 0, 0, newYork)
	for c.After(ny) || c.Weekday() == time.Saturday || c.Weekday() == time.Sunday {
		c = c.AddDate(0, 0, -1)
	}
	return c
}

// early finds the US answers in got that lack the newest close: the source is not ready yet. Such a tick counts as
// fetched before that close, so the next pass asks for it again and no weekend skip hides the new close. While the
// close is under 2 h old, Next asks again after 1 h: at most 2 more requests for a symbol each day. Call it with v.mu held.
func (v *View) early(got map[int]tick, now time.Time) {
	v.retry = time.Time{}
	if newYork == nil {
		return
	}
	c := lastClose(now)
	for i := range got {
		t := &v.ticks[i]
		if t.missing || len(t.dates) == 0 || strings.Contains(t.sym, ".") || t.dates[len(t.dates)-1] >= c.Format("2006-01-02") {
			continue
		}
		t.at, t.early = c.Add(-time.Second), true
		if now.Sub(c) < 2*time.Hour {
			v.retry = now.Add(time.Hour)
		}
	}
}
