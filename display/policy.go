package display

import (
	"bytes"
	"image"
	"time"

	"github.com/cr2007/stillboard/agents"
)

// Policy holds the send timing and refresh settings.
type Policy struct {
	Gap       time.Duration // display.refresh_gap_s
	FullShare float64       // display.full_share
}

// Same reports whether a and b hold the same pixels: the fast form of [Changed](a, b) == 0.
// A nil frame is never the same.
func Same(a, b *image.Paletted) bool {
	if a == nil || b == nil || a.Rect != b.Rect {
		return false
	}
	for y := a.Rect.Min.Y; y < a.Rect.Max.Y; y++ {
		ia, ib := a.PixOffset(a.Rect.Min.X, y), b.PixOffset(b.Rect.Min.X, y)
		if !bytes.Equal(a.Pix[ia:ia+a.Rect.Dx()], b.Pix[ib:ib+b.Rect.Dx()]) {
			return false
		}
	}
	return true
}

// Changed returns the share of pixels with another index. It returns 1 when
// a or b is nil or the bounds differ.
func Changed(a, b *image.Paletted) float64 {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return 1
	}
	if len(a.Pix) == 0 {
		return 0
	}
	n := 0
	for y := a.Rect.Min.Y; y < a.Rect.Max.Y; y++ {
		ra, rb := a.Pix[a.PixOffset(a.Rect.Min.X, y):], b.Pix[b.PixOffset(b.Rect.Min.X, y):]
		for x := 0; x < a.Rect.Dx(); x++ {
			if ra[x] != rb[x] {
				n++
			}
		}
	}
	return float64(n) / float64(a.Rect.Dx()*a.Rect.Dy())
}

// Full reports whether more than FullShare of the pixels changed, so next needs a full refresh.
func (p Policy) Full(last, next *image.Paletted) bool {
	return Changed(last, next) > p.FullShare
}

// SendAt returns the time to send: now when urgent or never sent, else after the gap.
func (p Policy) SendAt(lastSent time.Time, urgent bool, now time.Time) time.Time {
	if urgent || lastSent.IsZero() {
		return now
	}
	if t := lastSent.Add(p.Gap); t.After(now) {
		return t
	}
	return now
}

// Urgent reports a change into NEEDS YOU.
func Urgent(shown, next agents.Model) bool {
	if next.Counts[agents.NeedsYou] > shown.Counts[agents.NeedsYou] {
		return true
	}
	if next.Overlay == nil {
		return false
	}
	return shown.Overlay == nil || shown.Overlay.Window != next.Overlay.Window
}

const (
	retryTries = 3
	retryGap   = 10 * time.Second
)

// Retry counts failed sends: 3 tries, 10 s apart, then wait for the next trigger.
type Retry struct {
	Fails  int
	At     time.Time
	Missed int // the rounds in a row that ended with no panel found; the loop waits longer before each new one
}

// Failed records a failed send.
func (r *Retry) Failed(now time.Time) {
	r.Fails++
	if r.Fails < retryTries {
		r.At = now.Add(retryGap)
	} else {
		r.At = time.Time{}
	}
}

// Trigger lets a new trigger restart the tries after the last one failed.
func (r *Retry) Trigger() {
	if r.Fails >= retryTries {
		*r = Retry{Missed: r.Missed}
	}
}

// Spent reports whether the last round used all its tries. Only [Retry.Trigger] starts a new round.
func (r Retry) Spent() bool { return r.Fails >= retryTries }

// Sent clears the failures and Missed.
func (r *Retry) Sent() { *r = Retry{} }

// Ready reports whether a send may start now.
func (r Retry) Ready(now time.Time) bool {
	retryDue := r.Fails < retryTries && !now.Before(r.At)
	return r.Fails == 0 || retryDue
}
