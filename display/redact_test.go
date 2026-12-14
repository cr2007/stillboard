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
