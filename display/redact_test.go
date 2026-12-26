package display

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

// No form of the address and no copy of the name gets through scrub, and the error chain stays.
func TestScrubHidesAll(t *testing.T) {
	l := &Link{addr: "0A:1B:2C:3D:4E:5F", name: "Desk Panel"}
	for _, s := range []string{
		"connect 0A:1B:2C:3D:4E:5F: refused",
		"connect 0a:1b:2c:3d:4e:5f: refused",
		"read /org/bluez/hci0/dev_0A_1B_2C_3D_4E_5F/service0010: not connected",
		"device 0a-1b-2c-3d-4e-5f lost",
		"read key 0a1b2c3d4e5f.key: bad",
		"other 11:22:33:44:55:66 gone",
		"write (Desk Panel): gone",
		"write desk panel failed",
	} {
		err := l.scrub(fmt.Errorf("%s: %w", s, io.EOF))
		got := strings.ToLower(err.Error())
		for _, leak := range []string{"0a:1b", "0a1b", "0a_1b", "0a-1b", "11:22", "desk panel"} {
			if strings.Contains(got, leak) {
				t.Errorf("scrub(%q) = %q: %q shows", s, err, leak)
			}
		}
		if !errors.Is(err, io.EOF) {
			t.Errorf("scrub(%q) lost the error chain", s)
		}
	}
}

// Scrub hides a short name, a name inside a word and any key file name, and it keeps the rest of the text.
func TestScrubForms(t *testing.T) {
	const addr, uuid = "0A:1B:2C:3D:4E:5F", "1A2B3C4D-0000-4000-8000-00805F9B34FB"
	for _, c := range []struct{ addr, name, in, want string }{
		{addr, "Tg", "write Tg: le-connection-abort-by-local", "write <display>: le-connection-abort-by-local"},
		{addr, "Desk", "MyDesk2 is gone", "My<display>2 is gone"},
		{addr, "Desk", "read key 00ff11ee22dd.key: permission denied", "read key <display>.key: permission denied"},
		{"", "", "lost 001122334455 and 11_22_33_44_55_66", "lost <display> and <display>"},
		{uuid, "", "write " + uuid + ": i/o timeout", "write <display>: i/o timeout"},
		{addr, "Desk", "code 0x0011223344: 11 hex 00112233445 stay", "code 0x0011223344: 11 hex 00112233445 stay"},
	} {
		err := Scrub(errors.New(c.in), c.addr, c.name)
		if got := err.Error(); got != c.want {
			t.Errorf("Scrub(%q, %q) = %q, want %q", c.in, c.name, got, c.want)
		}
	}
	// the errors of stillboard keep their text and stay the same value
	for _, e := range ownWords {
		if got := Scrub(e, addr, "OD123456"); got != e {
			t.Errorf("Scrub(%q) = %q, want no change", e, got)
		}
	}
}
