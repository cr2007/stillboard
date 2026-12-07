// Package board paints the stillboard screens.
package board

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
)

// Coarse shows a duration as whole minutes (at least 1m) or whole hours.
func Coarse(d time.Duration) string {
	if d >= time.Hour {
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dm", max(1, int(d/time.Minute)))
}

// Fit cuts s and adds "..." until it fits in w pixels. It returns "" if no text fits.
func Fit(st screen.Style, s string, w int) string {
	if st.Width(s) <= w {
		return s
	}
	r := []rune(s)
	// the first cut length that does not fit; the one before it is the longest that fits
	i := sort.Search(len(r), func(i int) bool { return st.Width(string(r[:i])+"...") > w })
	if i == 0 {
		return ""
	}
	return string(r[:i-1]) + "..."
}

// Folder returns the last part of a path with / or \ separators.
func Folder(cwd string) string {
	cwd = strings.TrimRight(cwd, `/\`)
	return cwd[strings.LastIndexAny(cwd, `/\`)+1:]
}

var (
	maskAssign = regexp.MustCompile(`(?i)([A-Za-z0-9_-]*(?:key|token|secret|password))=("[^"]*"|'[^']*'|\S+)`)
	maskFlag   = regexp.MustCompile(`(?i)(--?[A-Za-z0-9_-]*(?:key|token|secret|password)[ \t]+)[^\s-]\S*`)
	maskAuth   = regexp.MustCompile(`(?i)(authorization:[ \t]*)[^\s'"]+(?:[ \t]+[^\s'"]+)?`)
	maskLong   = regexp.MustCompile(`[A-Za-z0-9_-]{20,}`)
	hasDigit   = regexp.MustCompile(`[0-9]`)
)

// Mask hides likely secrets in a command line.
func Mask(s string) string {
	s = maskAssign.ReplaceAllString(s, "${1}=***")
	s = maskFlag.ReplaceAllString(s, "${1}***")
	s = maskAuth.ReplaceAllString(s, "${1}***")
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		s = strings.ReplaceAll(s, home+"/", "~/")
	}
	return maskLong.ReplaceAllStringFunc(s, func(m string) string {
		if hasDigit.MatchString(m) {
			return "***"
		}
		return m
	})
}
