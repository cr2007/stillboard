package board

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/display"
)

// passFixture gives the agents of the render fixture, the time of its golden and the panel size of the live display.
func passFixture(b *testing.B) ([]agents.Agent, time.Time, display.Size) {
	b.Helper()
	raw, err := os.ReadFile("testdata/agents.json")
	if err != nil {
		b.Fatal(err)
	}
	var f struct {
		Agents []agents.Agent `json:"agents"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		b.Fatal(err)
	}
	return f.Agents, time.Date(2026, 12, 7, 14, 32, 0, 0, time.UTC), display.DefaultSize
}

// BenchmarkPass is the work of one loop pass for a tuios event that changes nothing on the panel, the most common
// pass: build the model, then twice paint the board, prepare it for the panel and compare it with the last frame
// (loop.pass paints at the shown time, then at now). The sub-benchmarks split it into its steps.
func BenchmarkPass(b *testing.B) {
	list, now, s := passFixture(b)
	w, h := s.Canvas()
	m := agents.Build(list, now)
	cv := screen.NewSize(w, h, false)
	Frame(cv, m, now, true, false)
	last, err := display.Prepare(cv.Paletted, s)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("whole", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			m := agents.Build(list, now)
			for range 2 {
				cv := screen.NewSize(w, h, false)
				Frame(cv, m, now, true, false)
				f, err := display.Prepare(cv.Paletted, s)
				if err != nil {
					b.Fatal(err)
				}
				if display.Changed(last.Idx, f.Idx) != 0 {
					b.Fatal("the same board changed")
				}
			}
		}
	})
	b.Run("build", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			agents.Build(list, now)
		}
	})
	b.Run("paint", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			Frame(screen.NewSize(w, h, false), m, now, true, false)
		}
	})
	b.Run("prepare", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := display.Prepare(cv.Paletted, s); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("changed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			display.Changed(last.Idx, last.Idx)
		}
	})
}
