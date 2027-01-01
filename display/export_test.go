package display

import (
	"context"

	"github.com/cr2007/go-opendisplay/transport/ble"
)

// Device is the open display of a [Link], for the fake radio of package display_test.
type Device = device

// SetRadio gives l a fake radio in place of BlueZ. Only this function knows the private fields of l.
func (l *Link) SetRadio(open func(ctx context.Context, target string) (Device, ble.Found, error),
	dial func(context.Context, ble.Found) (Device, error), scan func(context.Context, func(ble.Found)) error) {
	l.open, l.dial, l.scan = open, dial, scan
}
