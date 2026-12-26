package display

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/cr2007/go-opendisplay/transport/ble"
)

// macLike is a MAC address with separators, or 12 hex digits in a row (the key file name).
var macLike = regexp.MustCompile(`(?i)([0-9a-f]{2}[:_-]){5}[0-9a-f]{2}|[0-9a-f]{12}`)

// masked is an error with a scrubbed text.
type masked struct {
	msg string
	err error
}

// Error gives the scrubbed text.
func (m *masked) Error() string { return m.msg }

// Unwrap gives the error before the scrub.
func (m *masked) Unwrap() error { return m.err }

// Scrub gives err with address, name (any length, also inside a word), each MAC address and each run of 12 hex
// digits as "<display>". The result wraps err. A false mask is better than a leak.
func Scrub(err error, address, name string) error {
	if err == nil {
		return nil
	}
	orig := err.Error()
	// Step 1: the address, also in a form that is no MAC, as the UUID of macOS.
	s := ble.Redact(errors.New(orig), ble.Found{Address: address}).Error()
	// Step 2: each copy of the name.
	if name != "" {
		// invalid bytes of the name can join a byte next to them into one rune, which the pattern misses: a raw copy first
		if !utf8.ValidString(name) {
			s = strings.ReplaceAll(s, name, "<display>")
		}
		// the advert name is raw bytes: each invalid byte goes as U+FFFD, which matches that byte in s
		s = regexp.MustCompile("(?i)"+regexp.QuoteMeta(string([]rune(name)))).ReplaceAllLiteralString(s, "<display>")
	}
	// Step 3: each other address and key file name.
	s = macLike.ReplaceAllLiteralString(s, "<display>")
	if s == orig {
		return err
	}
	return &masked{s, err}
}
