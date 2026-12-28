package display

import (
	"errors"
	"fmt"
	"testing"

	"github.com/cr2007/go-opendisplay/transport/ble"
)

// TestPlain: each rule of [Plain] with a real error text, and the errors that keep their own text.
func TestPlain(t *testing.T) {
	t.Parallel()
	const (
		off     = "Bluetooth is off on this computer. Turn it on. stillboard then connects by itself."
		blocked = "Bluetooth is blocked on this computer. Turn on its switch, or run: rfkill unblock bluetooth"
		adapter = "This computer has no working Bluetooth adapter. Connect one, or check its driver."
		denied  = "stillboard may not use Bluetooth on this computer. On macOS, allow it in System Settings, Privacy and Security, Bluetooth. Then start stillboard again."
		asleep  = "Waits for the panel to wake."
		silent  = "The display does not answer. Make sure that it is on, charged and near this computer. stillboard tries again by itself."
		broke   = "The Bluetooth link broke. stillboard tries again by itself. If this continues, turn Bluetooth off and on."
		other   = "The display link failed. stillboard tries again by itself."
	)
	text := errors.New
	for _, c := range []struct {
		err  error
		want string
	}{
		{text("connect <display>: bluetooth: adaptor is not powered"), off},
		{text("scan: bluetooth adapter is powered off"), off},
		{text("scan: Resource Not Ready"), off},
		{text("connect <display>: org.bluez.Error.NotReady"), off},
		{text("connect <display>: org.bluez.Error.Blocked"), blocked},
		{text("enable bluetooth adapter: blocked by rfkill"), blocked},
		{text("enable bluetooth adapter: No default controller available"), adapter},
		{text("scan: no Bluetooth adapter"), adapter},
		{text("scan: adapter not found"), adapter},
		{text("scan: unauthorized"), denied},
		{text("connect <display>: org.bluez.Error.NotAuthorized: Not Authorized"), denied},
		{text("dial unix /run/dbus/system_bus_socket: permission denied"), denied},
		{fmt.Errorf("connect: %w", ErrAsleep), asleep},
		{ble.ErrNotFound, silent},
		{fmt.Errorf("%w: <display> did not answer the scan", ble.ErrNotFound), silent},
		{fmt.Errorf("%w: %w", ble.ErrNotFound, text("no advert for 3 min")), silent},
		{fmt.Errorf("%w: %w", ble.ErrNotFound, text("bluetooth adapter is powered off")), off}, // the first rule wins
		// The scrub hid the word in the outer text.
		{ble.Redact(text("scan: bluetooth adapter is powered off"), ble.Found{Name: "Powered"}), off},
		{text("connect <display>: no answer from BlueZ in 20s"), broke},
		{text(`connect <display>: Method "Get" with signature "ss" on interface "org.freedesktop.DBus.Properties" doesn't exist`), broke},
		{text("connect <display>: Operation already in progress"), broke},
		{text("connect <display>: Software caused connection abort"), broke},
		{text("connect <display>: le-connection-abort-by-local"), broke},
		{errNoBuzzer, "This display has no buzzer."},
		{fmt.Errorf("%w: buzzer command refused: the buzzer has no drive pin in the config", ErrRefused), "The display configuration has no buzzer pin."},
		{fmt.Errorf("%w: command 0x0077 refused (0xff)", ErrRefused), "The display refused the command."},
		{text("write to the display: EOF"), other},
		{ErrNotMono, ErrNotMono.Error()},
		{errUnclaimed, errUnclaimed.Error()},
		{ErrInUse, ErrInUse.Error()},
		{fmt.Errorf("the display reports a size of 0 x 0 px; %w", errBadSize), "the display reports a size of 0 x 0 px; stillboard supports 1 to 4000 px"},
	} {
		if got := Plain(c.err); got != c.want {
			t.Errorf("Plain(%q) = %q, want %q", c.err, got, c.want)
		}
	}
}
