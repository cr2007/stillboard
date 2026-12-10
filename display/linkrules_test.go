package display

import (
	"slices"
	"strings"
	"testing"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
)

// A link that is lost twice gets one retry only: Send gives the error after two updates.
func TestLostLinkTwice(t *testing.T) {
	l, d, lockPath := linkNew(t)
	d.updateErrs = []error{opendisplay.ErrDisconnected, opendisplay.ErrSessionLost}
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err == nil {
		t.Fatal("Send = nil, want the error of the retry")
	}
	if n := d.count("update"); n != 2 || d.opens != 2 {
		t.Fatalf("%d updates, %d opens, want 2 and 2; calls %v", n, d.opens, d.calls)
	}
	linkLockFree(t, lockPath)
}

// A refused other display gets its link closed: it does not stay connected.
func TestOtherDisplayClosed(t *testing.T) {
	l, d, _ := linkKnown(t)
	l.stopScan()
	l.foundAt = time.Time{} // no fresh report: ble.Open scans
	d.found.Address = "11:22:33:44:55:66"
	before := len(d.calls)
	if _, err := l.Send(t.Context(), linkFrame(), linkPer); err == nil || !strings.Contains(err.Error(), "another display") {
		t.Fatalf("send to another display: %v", err)
	}
	if !slices.Contains(d.calls[before:], "close") {
		t.Fatalf("calls %v, want a close of the other display", d.calls[before:])
	}
}
