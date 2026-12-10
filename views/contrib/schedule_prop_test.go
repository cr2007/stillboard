package contrib

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// Class: a data view that fetches or repaints at the wrong time (see docs/bug-classes.md).
// Rule: in any time zone, at any time and after any answer, the next fetch comes after now and within 1 h. It does not
// move when asked again before it, and asked at that time it is due. After good data with the rate limit not spent, it
// comes no later than the next local midnight, so the today ring moves then.

var zones = []string{"UTC", "Asia/Dubai", "America/New_York", "Asia/Kolkata", "Pacific/Chatham", "Australia/Lord_Howe", "America/Havana"}

func TestScheduleProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loc, err := time.LoadLocation(rapid.SampledFrom(zones).Draw(t, "zone"))
		if err != nil {
			t.Skip(err) // no zone data on this machine
		}
		now := time.Unix(rapid.Int64Range(1_767_225_600, 1_830_297_600).Draw(t, "unix"), 0).In(loc) // 2026 to 2027
		// The midnight rule needs a time in the last hour of a day.
		if rapid.Bool().Draw(t, "near midnight") {
			mid := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)
			now = mid.Add(-time.Duration(rapid.IntRange(1, 3600).Draw(t, "before midnight")) * time.Second)
		}
		spent := rapid.Bool().Draw(t, "spent")
		reset := now.Add(time.Duration(rapid.Int64Range(-2*3600, 3*365*24*3600).Draw(t, "reset")) * time.Second)
		answer := rapid.SampledFrom([]string{"ok", "offline", "rate limit"}).Draw(t, "answer")
		run := func(context.Context, string, ...string) ([]byte, error) {
			switch answer {
			case "offline":
				return nil, errors.New("dial tcp: lookup api.github.com: no such host")
			case "rate limit":
				return nil, errors.New("gh: API rate limit exceeded")
			}
			remaining := 4999
			if spent {
				remaining = 0
			}
			return fmt.Appendf(nil, `{"data":{"viewer":{"contributionsCollection":{"contributionCalendar":{"weeks":[{"contributionDays":[{"date":%q,"contributionCount":3}]}]}}},"rateLimit":{"remaining":%d,"resetAt":%q}}}`,
				now.Format("2006-01-02"), remaining, reset.UTC().Format(time.RFC3339)), nil
		}
		v := New(run)
		v.Fetch(context.Background(), now)
		n := v.Next(now)
		if !n.After(now) || n.After(now.Add(time.Hour)) {
			t.Fatalf("%s at %v: next fetch %v, want within 1 h after now", answer, now, n)
		}
		if mid := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc); answer == "ok" && !spent && n.After(mid) {
			t.Fatalf("at %v: next fetch %v, after the midnight %v", now, n, mid)
		}
		if due := v.Next(n); !due.Equal(n) {
			t.Fatalf("at %v: next fetch %v, but asked then it is %v", now, n, due)
		}
		if later := now.Add(time.Duration(rapid.Int64Range(0, int64(n.Sub(now))).Draw(t, "later"))); !v.Next(later).Equal(n) {
			t.Fatalf("at %v: next fetch %v, but asked at %v it is %v", now, n, later, v.Next(later))
		}
	})
}
