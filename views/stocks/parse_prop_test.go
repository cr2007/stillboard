package stocks

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Class: a stock answer that the view reads wrong (see docs/bug-classes.md).
// Rule: parse takes any body and gives an error, or up to 30 unique dates, oldest first, each with a finite price
// above 0. A limit answer of the free key gives its limit kind, also when it names the premium plans. price shows
// any price rounded once to 2 decimals.

func FuzzStockParse(f *testing.F) {
	for _, c := range []string{"NaN", "Inf", "-Inf", "0", "-3.5", "1e300", "x", "10.5"} { // 9003590: a close that is not a price
		f.Add([]byte(`{"Time Series (Daily)": {"2026-12-04": {"4. close": "`+c+`"}, "2026-12-03": {"4. close": "10.0"}}}`), "")
	}
	f.Add([]byte(`{"Note": "x"}`), "standard API rate limit is 25 requests per day. Please subscribe to any of the premium plans") // cd6d82a
	f.Add([]byte(`{"Information": "x"}`), "spreading out your free API requests more sparingly (1 request per second). premium plans")
	f.Add([]byte(`{"Error Message": "the parameter apikey is invalid"}`), "")
	f.Fuzz(func(t *testing.T, body []byte, note string) {
		s, oc, err := parse(body, "")
		if (err == nil) != (oc == okData) {
			t.Fatalf("parse(%q): outcome %v with error %v", body, oc, err)
		}
		if err == nil {
			if len(s.dates) == 0 || len(s.dates) > 30 || len(s.closes) != len(s.dates) || !slices.IsSorted(s.dates) ||
				len(slices.Compact(slices.Clone(s.dates))) != len(s.dates) {
				t.Fatalf("parse(%q) = %v", body, s)
			}
			for _, c := range s.closes {
				if !(c > 0 && c < 1e12) {
					t.Fatalf("parse(%q): close %v", body, c)
				}
			}
		}
		// a limit text names its kind before the premium plans
		l := strings.ToLower(note)
		if strings.Contains(l, "premium") && strings.Contains(l, "per day") && !strings.Contains(l, "per second") &&
			!strings.Contains(l, "spreading out") && !strings.Contains(l, "sparingly") {
			if err := limitKind(note); !errors.Is(err, errDay) {
				t.Fatalf("limitKind(%q) = %v, want the daily limit", note, err)
			}
		}
	})
}

func FuzzStockPrice(f *testing.F) {
	for _, v := range []float64{1342.4449, 0.996, 1.999, 999.999, 12, 0.004} { // a8904d4: round once
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, v float64) {
		if !(v > 0 && v < 1e12) {
			return
		}
		s := price(v)
		whole, frac, ok := strings.Cut(s, ".")
		got, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
		if !ok || len(frac) != 2 || err != nil || math.Abs(got-v) > 0.005+1e-9*v || strings.Trim(whole, "0123456789,") != "" {
			t.Fatalf("price(%v) = %q", v, s)
		}
	})
}
