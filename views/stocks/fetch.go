package stocks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/views"
)

// ErrNoKey means the key file is missing or empty.
var ErrNoKey = errors.New("stock key missing")

// LoadKey reads the key file views.KeyFile in dir. It refuses a file that other users can read (not on Windows).
func LoadKey(dir string) (string, error) {
	f, err := os.Open(filepath.Join(dir, views.KeyFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNoKey
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat() // the mode of the file that is read, not of a path that can change in between
	if err != nil {
		return "", err
	}
	if err := wideMode(runtime.GOOS, fi.Mode()); err != nil {
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(f, 4096)) // a key has at most 128 characters
	if err != nil {
		return "", err
	}
	k := strings.TrimSpace(string(b))
	if k == "" {
		return "", ErrNoKey
	}
	return k, nil
}

// wideMode refuses a key file mode m that other users can read. Windows has no Unix modes (os.Stat gives 0666 or
// 0444), so goos "windows" passes every mode.
func wideMode(goos string, m os.FileMode) error {
	if goos == "windows" || m.Perm()&0o077 == 0 {
		return nil
	}
	return fmt.Errorf("stocks.key mode %o is too wide, use 0600", m.Perm())
}

// outcome is the kind of one TIME_SERIES_DAILY answer.
type outcome int

const (
	okData outcome = iota
	errKey
	errLimit
	errUnknown // an answer that names the symbol as unknown or has a bad close: this symbol has no data
	errBad     // not an answer: no JSON, no series and no message, or the answer for another symbol
)

// series is the newest daily closes of one symbol.
type series struct {
	dates  []string // oldest first, "2006-01-02"
	closes []float64
}

// parse reads one TIME_SERIES_DAILY body for sym and keeps the newest 30 closes. sym "" accepts any symbol.
func parse(body []byte, sym string) (series, outcome, error) {
	// Step 1: decode the answer. With no series it is a limit, a key error or an unknown symbol.
	var r struct {
		Err  string `json:"Error Message"`
		Note string `json:"Note"`
		Meta struct {
			Symbol string `json:"2. Symbol"`
		} `json:"Meta Data"`
		Info   string                       `json:"Information"`
		Series map[string]map[string]string `json:"Time Series (Daily)"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return series{}, errBad, errors.New("bad response")
	}
	if len(r.Series) == 0 {
		switch {
		case r.Note != "" || r.Info != "":
			return series{}, errLimit, limitKind(r.Note + " " + r.Info)
		case strings.Contains(strings.ToLower(r.Err), "apikey"):
			return series{}, errKey, errors.New("key wrong")
		}
		if r.Err != "" {
			return series{}, errUnknown, errors.New("no series")
		}
		return series{}, errBad, errors.New("no series")
	}
	if m := r.Meta.Symbol; sym != "" && m != "" && !strings.EqualFold(m, sym) {
		return series{}, errBad, errors.New("answer for another symbol")
	}
	// Step 2: keep the newest 30 dates, oldest first, each with a valid close.
	var s series
	for d := range r.Series {
		s.dates = append(s.dates, d)
	}
	sort.Strings(s.dates)
	if len(s.dates) > 30 {
		s.dates = s.dates[len(s.dates)-30:]
	}
	for _, d := range s.dates {
		v, err := strconv.ParseFloat(r.Series[d]["4. close"], 64)
		if err != nil || !(v > 0 && v < 1e12) { // ParseFloat takes "NaN" and "Inf"; one would break the spark scale
			return series{}, errUnknown, errors.New("bad close")
		}
		s.closes = append(s.closes, v)
	}
	return s, okData, nil
}

// dayCalls is the limit of the free key: "25 API requests per day" (alphavantage.co/support).
const dayCalls = 25

// errQuota means [dayCalls] requests went out today, so no more go.
var errQuota = errors.New("stocks: the 25 requests of the free key are used for today")

// quotaFile holds the request count of one day, beside the key file, so a restart does not reset it.
const quotaFile = "stocks.calls"

// quotaMu guards quotaFile: a view that is removed can still run when its new form starts.
var quotaMu sync.Mutex

// count adds one request to the count of the day of now, and refuses it after [dayCalls]. The provider names no
// reset time: the day is the New York day, the time zone that its answers name.
func (v *View) count(now time.Time) error {
	quotaMu.Lock()
	defer quotaMu.Unlock()
	if newYork != nil {
		now = now.In(newYork)
	}
	var q struct {
		Day   string `json:"day"`
		Calls int    `json:"calls"`
	}
	path := filepath.Join(v.dir, quotaFile)
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &q) // a damaged file counts as no calls: the provider still has its own limit
	}
	if day := now.Format("2006-01-02"); q.Day != day {
		q.Day, q.Calls = day, 0
	}
	if q.Calls >= dayCalls {
		return errQuota
	}
	q.Calls++
	b, err := json.Marshal(q)
	if err != nil {
		return err
	}
	return config.WriteFile(path, b)
}

// get makes one call. Errors never carry the URL, so the key stays out of logs.
func (v *View) get(ctx context.Context, key, sym string, now time.Time) ([]byte, error) {
	q := url.Values{"function": {"TIME_SERIES_DAILY"}, "symbol": {sym}, "apikey": {key}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.base+"?"+q.Encode(), nil)
	if err != nil {
		return nil, errors.New("bad request")
	}
	if err := v.count(now); err != nil {
		return nil, err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("offline")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil, errors.New("offline")
	}
	return b, nil
}

// The limit kinds of [limitKind]. Next retries soon after errBurst only.
var (
	errBurst   = errors.New("rate limit (per second)")
	errDay     = errors.New("rate limit (per day)")
	errPremium = errors.New("premium only")
)

// limitKind names a Note or Information answer. Its raw text can hold the key, so only the kind leaves this function.
func limitKind(s string) error {
	l := strings.ToLower(s)
	switch { // the limit texts of the free key also name the premium plans, so they come first
	case strings.Contains(l, "per second"), strings.Contains(l, "spreading out"), strings.Contains(l, "sparingly"):
		return errBurst
	case strings.Contains(l, "per day"):
		return errDay
	case strings.Contains(l, "premium"):
		return errPremium
	}
	return errors.New("rate limit")
}
