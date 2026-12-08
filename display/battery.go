package display

import (
	"fmt"
	"slices"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
)

const (
	batteryMaxAge    = time.Hour
	batteryUploadGap = 2 * time.Minute
)

// Battery is the reading in use. It is zero when there is none.
type Battery struct {
	MV int
	At time.Time
}

// Take says whether an advert seen at seen replaces b.
// b must have no reading or be 1 h old or older.
// seen must be 2 min or more after lastUpload. A zero lastUpload passes.
func (b Battery) Take(seen, lastUpload time.Time) bool {
	if !lastUpload.IsZero() && seen.Sub(lastUpload) < batteryUploadGap {
		return false
	}
	return b.At.IsZero() || seen.Sub(b.At) >= batteryMaxAge
}

// Percent gives the charge in percent. Chemistry 0 or an unknown chemistry gives -1.
func (b Battery) Percent(chemistry int) int {
	if chemistry != 0 {
		if p, ok := advert.VoltageToPercent(b.MV, chemistry); ok {
			return p
		}
	}
	return -1
}

// Text gives "3730 mV, 47%". Chemistry 0 or an unknown chemistry gives "3730 mV".
func (b Battery) Text(chemistry int) string {
	if p := b.Percent(chemistry); p >= 0 {
		return fmt.Sprintf("%d mV, %d%%", b.MV, p)
	}
	return fmt.Sprintf("%d mV", b.MV)
}

// Publishes keeps the voltage of the last 5 publishes of the advert data. The display publishes every 60 s and at
// each button edge; each publish has its own loop counter. An upload makes the voltage sag, so a publish seen
// within 2 min after an upload is not kept.
type Publishes struct {
	mv   []int
	loop int // the loop counter of the last publish, plus 1; 0 before the first
}

// Add records the voltage mv of an advert with loop counter loop, seen at seen.
func (p *Publishes) Add(mv, loop int, seen, lastUpload time.Time) {
	if loop+1 == p.loop {
		return
	}
	p.loop = loop + 1
	if !lastUpload.IsZero() && seen.Sub(lastUpload) < batteryUploadGap {
		return
	}
	p.mv = append(p.mv, mv)
	if len(p.mv) > 5 {
		p.mv = p.mv[1:]
	}
}

// Median gives the median voltage of the last 5 publishes. It is false with fewer.
func (p *Publishes) Median() (int, bool) {
	if len(p.mv) < 5 {
		return 0, false
	}
	return slices.Sorted(slices.Values(p.mv))[2], true
}
