package views

import (
	"context"
	"io"
	"log"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cr2007/stillboard/config"
	"pgregory.net/rapid"
)

// Class: a config edit that drops the data of a view (see docs/bug-classes.md).
// Rule: after any config edit, Sync runs exactly the data views that are on or that an on mashup shows. A view whose
// entry did not change (on aside) keeps its runner and its data; a changed one is made again and carries the data of
// the old one.

func TestSyncProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		old := makers
		defer func() { makers = old }()
		mk := func(cfg config.View, _ string) View { return &fake{name: cfg.Name, cfg: cfg, every: time.Hour} }
		makers = map[string]Maker{"contributions": mk, "repos": mk, "stocks": mk}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		trig := make(chan string)
		go func() {
			for range trig {
			}
		}()
		s := NewSet("/cfg", trig, log.New(io.Discard, "", 0))
		vs := views()
		for range rapid.IntRange(1, 12).Draw(t, "edits") {
			// Step 1: edit one entry.
			i := rapid.IntRange(0, len(vs)-1).Draw(t, "view")
			v := vs[i]
			switch rapid.IntRange(0, 3).Draw(t, "edit") {
			case 0:
				v.On = !v.On
			case 1:
				if v.Name == "stocks" {
					v.Tickers = rapid.SampledFrom([][]string{nil, {"AAPL"}, {"AAPL", "MSFT.BSE"}}).Draw(t, "tickers")
				}
			case 2:
				if v.Name == "repos" {
					v.ActiveDays = rapid.SampledFrom([]int{7, 30, 90}).Draw(t, "days")
				}
			case 3:
				if v.Name == "mashup" {
					v.Show = rapid.Permutation([]string{"agents", "contributions", "repos", "stocks"}).Draw(t, "show")
				}
			}
			vs = slices.Clone(vs)
			vs[i] = v
			// Step 2: sync, and compare the runners with the ones before.
			before := map[string]*run{}
			s.mu.Lock()
			for n, r := range s.runs {
				before[n] = r
			}
			s.mu.Unlock()
			s.Sync(ctx, vs)
			s.mu.Lock()
			var show []string
			for _, c := range vs {
				if c.Name == "mashup" && c.On {
					show = c.Show
				}
			}
			for _, c := range vs {
				r, need := s.runs[c.Name], makers[c.Name] != nil && (c.On || slices.Contains(show, c.Name))
				if (r != nil) != need {
					s.mu.Unlock()
					t.Fatalf("%s: running %v, want %v", c.Name, r != nil, need)
				}
				b := before[c.Name]
				if r == nil || b == nil {
					continue
				}
				prev := b.cfg
				prev.On = c.On
				if same := reflect.DeepEqual(prev, c); same != (r == b) {
					s.mu.Unlock()
					t.Fatalf("%s: entry same %v, runner kept %v", c.Name, same, r == b)
				}
				if r != b && r.v.(*fake).carried != b.v {
					s.mu.Unlock()
					t.Fatalf("%s: the new view did not carry the data of the old one", c.Name)
				}
			}
			s.mu.Unlock()
		}
	})
}
