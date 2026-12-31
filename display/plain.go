package display

import (
	"errors"
	"slices"
	"strings"

	"github.com/cr2007/go-opendisplay/transport/ble"
)

// ownWords are the errors of stillboard that already tell the person what happened: [Plain] keeps their text.
var ownWords = []error{ErrNotMono, ErrSize, errUnclaimed, errNoKey, ErrInUse, errOtherDisplay, errBadSize}

// plainRules give the message of a link error: by the error is, else by a lower-case part of its text in has.
var plainRules = []struct {
	is       error
	has      []string
	text     string
	computer bool // a fault of the Bluetooth of this computer: a new try fails until the person acts
}{
	{has: []string{"not powered", "powered off", "resource not ready", "notready"}, computer: true,
		text: "Bluetooth is off on this computer. Turn it on. stillboard then connects by itself."},
	{has: []string{"blocked", "rfkill"}, computer: true,
		text: "Bluetooth is blocked on this computer. Turn on its switch, or run: rfkill unblock bluetooth"},
	{has: []string{"no default controller", "no bluetooth adapter", "adapter not found"}, computer: true,
		text: "This computer has no working Bluetooth adapter. Connect one, or check its driver."},
	{has: []string{"unauthorized", "not authorized", "permission denied"}, computer: true,
		text: "stillboard may not use Bluetooth on this computer. On macOS, allow it in System Settings, Privacy and Security, Bluetooth. Then start stillboard again."},
	{has: []string{"no buzzer"}, text: "This display has no buzzer."},
	{has: []string{"no drive pin"}, text: "The display configuration has no buzzer pin."},
	{is: ErrRefused, text: "The display refused the command."},
	{is: ErrAsleep, text: "Waits for the panel to wake."},
	{is: ble.ErrNotFound,
		text: "The display does not answer. Make sure that it is on, charged and near this computer. stillboard tries again by itself."},
	{has: []string{"no answer from bluez", "doesn't exist", "in progress", "connection abort", "le-connection-abort"},
		text: "The Bluetooth link broke. stillboard tries again by itself. If this continues, turn Bluetooth off and on."},
}

// Plain gives the message of the link error err for the person: what happened, then what to do. The first rule that
// matches wins. An error in [ownWords] keeps its text.
func Plain(err error) string {
	is := func(target error) bool { return errors.Is(err, target) }
	if slices.ContainsFunc(ownWords, is) {
		return err.Error()
	}
	var b strings.Builder // each text of the chain: an inner text keeps a word that the scrub of a name hid
	for e := err; e != nil; e = errors.Unwrap(e) {
		b.WriteString(strings.ToLower(e.Error()) + "\n")
	}
	s := b.String()
	in := func(part string) bool { return strings.Contains(s, part) }
	for _, r := range plainRules {
		if r.is != nil && is(r.is) || slices.ContainsFunc(r.has, in) {
			return r.text
		}
	}
	return "The display link failed. stillboard tries again by itself."
}

// NoBluetooth reports whether [Plain] gives err a rule of the Bluetooth of this computer: off, blocked, no adapter or
// no permission. A new try fails until the person acts.
func NoBluetooth(err error) bool {
	if err == nil {
		return false
	}
	text := Plain(err)
	for _, r := range plainRules {
		if r.computer && r.text == text {
			return true
		}
	}
	return false
}
