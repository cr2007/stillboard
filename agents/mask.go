package agents

import (
	"os"
	"regexp"
	"strings"
)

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
