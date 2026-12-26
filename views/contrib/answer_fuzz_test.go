package contrib

import (
	"context"
	"image"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
)

// FuzzAnswer gives any gh answer to the view and paints it on any panel size. A panic here would end the whole app.
func FuzzAnswer(f *testing.F) {
	f.Add(calendar(), uint16(800), uint16(480), int64(0))
	f.Add(calendar(), uint16(1), uint16(1), int64(0))
	f.Add(calendar(), uint16(60), uint16(800), int64(0)) // one column of tiles
	f.Add([]byte(`{"data":{"viewer":{"contributionsCollection":{"contributionCalendar":{"weeks":[{"contributionDays":[{"date":"","contributionCount":-1}]}]}}}}}`), uint16(296), uint16(128), int64(0))
	f.Fuzz(func(t *testing.T, out []byte, w, h uint16, off int64) {
		at := now.Add(time.Duration(off))
		v := New(func(context.Context, ...string) ([]byte, error) { return out, nil })
		_ = v.Fetch(t.Context(), at)
		v.Bar(at)
		c := screen.NewSize(int(w%1200)+1, int(h%1200)+1, false)
		v.Paint(c, image.Rect(0, 0, int(w%1200)+1, int(h%1200)+1), at)
		if next := v.Next(at); next.Before(at) {
			t.Fatalf("next fetch %v is before %v", next, at)
		}
	})
}
