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
	l := &Link{known: []string{"0A:1B:2C:3D:4E:5F", "0A1B2C3D4E5F"}, name: "Desk Panel"}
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

// The advert name is raw bytes. A name with invalid UTF-8 must not panic, and it is hidden.
func TestScrubInvalidName(t *testing.T) {
	l := &Link{name: "000\x83"}
	if got := l.scrub(errors.New("dev 000\x83 gone")).Error(); got != "dev <display> gone" {
		t.Errorf("got %q, want %q", got, "dev <display> gone")
	}
}

// A name under 4 characters is often a common word: scrub keeps it.
func TestScrubShortName(t *testing.T) {
	l := &Link{name: "Tag"}
	if got := l.scrub(errors.New("a Tag here")).Error(); got != "a Tag here" {
		t.Errorf("got %q", got)
	}
}
