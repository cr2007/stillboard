package display

import (
	"fmt"
	"time"

	"github.com/cr2007/go-opendisplay/advert"
)

const (
	batteryMaxAge    = 6 * time.Hour
	batteryUploadGap = 2 * time.Minute
)

// Battery is the reading in use. It is zero when there is none.
type Battery struct {
	MV int
	At time.Time
}

// Take says whether an advert seen at seen replaces b.
// b must have no reading or be 6 h old or older.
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
