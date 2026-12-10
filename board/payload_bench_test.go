package board

import (
	"image"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/imaging"
	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/display"
)

// BenchmarkPayload reports the bytes that one send puts on the BLE link for common changes of the agents board:
// the compressed full frame, and the compressed partial stream (old and new rows of the changed rectangle, as
// go-opendisplay sendPartial builds it). The panel sends a frame in 9 to 22 s, so these bytes set the send time.
func BenchmarkPayload(b *testing.B) {
	list, now, s := passFixture(b)
	w, h := s.Canvas()
	frame := func(l []agents.Agent, t time.Time) display.Frame {
		cv := screen.NewSize(w, h, false)
		Frame(cv, agents.Build(l, t), t, true, false)
		f, err := display.Prepare(cv.Paletted, s)
		if err != nil {
			b.Fatal(err)
		}
		return f
	}
	calm := append([]agents.Agent(nil), list...)
	for i := range calm {
		if calm[i].State == "needs_input" {
			calm[i].State = "working" // the same board with no NEEDS YOU overlay
		}
	}
	done := append([]agents.Agent(nil), list...)
	for i := range done {
		if done[i].State == "working" {
			done[i].State, done[i].StateAt = "done", now.UnixNano()
			break
		}
	}
	for _, c := range []struct {
		name     string
		old, new display.Frame
	}{
		{"minute", frame(list, now), frame(list, now.Add(time.Minute))},
		{"agent-done", frame(list, now), frame(done, now)},
		{"overlay-opens", frame(calm, now), frame(list, now)},
	} {
		b.Run(c.name, func(b *testing.B) {
			var st imaging.PartialState
			st.Commit(1, c.old.Idx)
			var r image.Rectangle
			var res imaging.PartialResult
			var part, full int
			for b.Loop() {
				r, res = imaging.ComputePartialRegion(c.new.Idx, &st, imaging.PartialRegions, imaging.SchemeMono)
				part = 0
				if res == imaging.PartialRegion {
					oldSeg, _ := imaging.EncodeSegmentWire(c.old.Idx, r, imaging.SchemeMono)
					newSeg, _ := imaging.EncodeSegmentWire(c.new.Idx, r, imaging.SchemeMono)
					part = min(len(imaging.Compress(append(oldSeg, newSeg...))), len(oldSeg)+len(newSeg))
				}
				full = len(imaging.Compress(c.new.Data))
			}
			b.ReportMetric(float64(full), "full-B")
			b.ReportMetric(float64(part), "partial-B")
			b.ReportMetric(float64(r.Dx()*r.Dy())/float64(w*h)*100, "region-%")
		})
	}
}
