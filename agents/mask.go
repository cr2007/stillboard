package agents

import (
	"os"
	"regexp"
	"strings"
)

// Parts of a secret name. A long word may have any text before it. A short word must start the name or come after a
// sign ("DB_PASS"), or follow a lower-case letter with a capital ("dbPass"), so that "compass" stays.
const (
	longWord   = `[A-Za-z0-9_.-]*(?:passwd|password|passphrase|secret|token|authorization|credentials?|cookie|signature|api[ -]key|key)`
	shortWord  = `(?:[A-Za-z0-9_.-]*[0-9_.-])?(?:pass|pwd|auth|sig)`
	camelWord  = `[A-Za-z0-9_.-]*(?-i:[a-z](?:Pass|Pwd|Auth|Sig))`
	secretWord = `(?:` + longWord + `|` + shortWord + `|` + camelWord + `)`

	// quoted is a quoted value, also one whose end quote tuios cut off.
	quoted      = `"[^"]*"|'[^']*'|["'][^\n]*`
	secretValue = `(?:` + quoted + `|\$\([^)\n]*\)|[^\s'"]+)`
	// flagValue does not take the next flag: "--token --x" stays, "--password -x1" is masked.
	flagValue = `(?:` + quoted + `|-?[^\s'"-]\S*)`
)

// maskRules keep group 1, replace the match after it with "***", then keep group 2 (empty if the rule has none).
var maskRules = []*regexp.Regexp{
	regexp.MustCompile(`(?i)((?:authorization|cookie)[ \t]*:[ \t]*)[^'"\n]+`),                // HTTP header
	regexp.MustCompile(`(?i)(["']?\b` + secretWord + `["']?[ \t]*[=:][ \t]*)` + secretValue), // name=value, "name": value
	regexp.MustCompile(`(?i)(--?` + secretWord + `[ \t]+)` + flagValue),                      // --token value
	regexp.MustCompile(`(\b[A-Z][A-Z0-9]*_[A-Z0-9_]*(?:PASS|PASSWD|PASSWORD|PASSPHRASE|PWD|SECRET|TOKEN|AUTH|CREDENTIALS?|KEY|COOKIE)[ \t]+)` +
		secretValue), // set -x API_TOKEN value
	regexp.MustCompile(`(?i)(bearer[ \t]+)[A-Za-z0-9._~+/=-]{8,}`),
	regexp.MustCompile(`((?:^|\s)(?:-u|--user)(?:[ \t]+|=)?['"]?[^\s:'"]*:)[^\s'"]+`),              // curl -u user:pass
	regexp.MustCompile(`((?:^|\s)(?:-u|--user)(?:[ \t]+|=)?['"][^'":]*:)[^'"\n]*`),                 // curl -u 'user:two words'
	regexp.MustCompile(`((?:sshpass|docker[ \t]+login)\b[^\n|;&]*?[ \t]-p[ \t]*)` + secretValue),   // sshpass -p, docker login -p
	regexp.MustCompile(`(\b(?:mysql|mariadb)\w*\b[^\n|;&]*?[ \t]-p)\S+`),                           // mysql -pvalue, mariadb -pvalue
	regexp.MustCompile(`((?:^|[\s/])(?:un)?zip\b[^\n|;&]*?[ \t]-P[ \t]*)` + secretValue),           // zip -P, unzip -P
	regexp.MustCompile(`(\bsmbclient\b[^\n|;&]*?[ \t](?:-U|--user)[ \t=]*[^\s'"%]*%)[^\s'"]+`),     // smbclient -U user%pass
	regexp.MustCompile(`(\bsmbclient\b[^\n|;&]*?[ \t](?:-U|--user)[ \t=]*['"][^'"%\n]*%)[^'"\n]*`), // smbclient -U 'user%two words'
	regexp.MustCompile(`(secret[ \t]+set[ \t]+\S+[ \t]+(?:--body|-b)[ \t=]+)` + secretValue),       // gh secret set
	regexp.MustCompile(`(://[^\s:/@]*:)\S*(@)`),                                                    // scheme://user:pass@host; a password can hold / and @
	regexp.MustCompile(`(://)[^\s:/@]+(@)`),                                                        // scheme://token@host
}

// maskLong is a word long enough to be a token. [Mask] hides it only if it has a digit.
var maskLong = regexp.MustCompile(`[A-Za-z0-9_-]{20,}`)

// Mask hides likely secrets in a command line or a pane name, and writes the home folder as "~".
// A false mask is better than a leak.
func Mask(s string) string {
	for _, re := range maskRules {
		s = re.ReplaceAllString(s, "${1}***${2}")
	}
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		s = strings.ReplaceAll(s, home+"/", "~/")
	}
	return maskLong.ReplaceAllStringFunc(s, func(m string) string {
		if strings.ContainsAny(m, "0123456789") {
			return "***"
		}
		return m
	})
}
