package agents

import (
	"os"
	"regexp"
	"strings"
)

// secretWord is the name of a secret value: a word such as "token" with any text before it, or a short word such as "pass"
// that starts the name, comes after a sign, or has a capital: "DB_PASS" and "dbPass", but not "compass".
const secretWord = `(?:[A-Za-z0-9_.-]*(?:passwd|password|passphrase|secret|token|authorization|credentials?|cookie|signature|` +
	`api[ -]key|key)|(?:[A-Za-z0-9_.-]*[0-9_.-])?(?:pass|pwd|auth|sig)|[A-Za-z0-9_.-]*(?-i:[a-z](?:Pass|Pwd|Auth|Sig)))`

// secretValue is a value after a secret name: quoted (also a quote that tuios cut), a $(...) call, or one word.
const secretValue = `(?:"[^"]*"|'[^']*'|["'][^\n]*|\$\([^)\n]*\)|[^\s'"]+)`

var (
	maskHeader = regexp.MustCompile(`(?i)((?:authorization|cookie)[ \t]*:[ \t]*)[^'"\n]+`)
	maskAssign = regexp.MustCompile(`(?i)(["']?\b` + secretWord + `["']?[ \t]*[=:][ \t]*)` + secretValue)
	maskFlag   = regexp.MustCompile(`(?i)(--?` + secretWord + `[ \t]+)(?:"[^"]*"|'[^']*'|["'][^\n]*|-?[^\s'"-]\S*)`)
	// maskCaps is a shell variable in capitals with its value after a space, as in "set -x API_TOKEN value".
	maskCaps   = regexp.MustCompile(`(\b[A-Z][A-Z0-9]*_[A-Z0-9_]*(?:PASS|PASSWD|PASSWORD|PASSPHRASE|PWD|SECRET|TOKEN|AUTH|CREDENTIALS?|KEY|COOKIE)[ \t]+)` + secretValue)
	maskBearer = regexp.MustCompile(`(?i)(bearer[ \t]+)[A-Za-z0-9._~+/=-]{8,}`)
	maskUser   = regexp.MustCompile(`((?:^|\s)(?:-u|--user)(?:[ \t]+|=)?['"]?[^\s:'"]*:)[^\s'"]+`)            // curl -u user:pass
	maskUserQ  = regexp.MustCompile(`((?:^|\s)(?:-u|--user)(?:[ \t]+|=)?['"][^'":]*:)[^'"\n]*`)               // curl -u 'user:two words'
	maskDashP  = regexp.MustCompile(`((?:sshpass|docker[ \t]+login)\b[^\n|;&]*?[ \t]-p[ \t]*)` + secretValue) // sshpass -p, docker login -p
	maskMySQL  = regexp.MustCompile(`(\bmysql\w*\b[^\n|;&]*?[ \t]-p)\S+`)                                     // mysql -pvalue
	maskGHSet  = regexp.MustCompile(`(secret[ \t]+set[ \t]+\S+[ \t]+(?:--body|-b)[ \t=]+)` + secretValue)
	maskURLPw  = regexp.MustCompile(`(://[^\s:/@]*:)\S*@`) // scheme://user:pass@, a password can hold / and @
	maskURLUsr = regexp.MustCompile(`(://)[^\s:/@]+@`)     // scheme://token@host
	maskLong   = regexp.MustCompile(`[A-Za-z0-9_-]{20,}`)
	hasDigit   = regexp.MustCompile(`[0-9]`)
)

// Mask hides likely secrets in a command line or a pane name. A false mask is better than a leak.
func Mask(s string) string {
	for _, re := range []*regexp.Regexp{maskHeader, maskAssign, maskFlag, maskCaps, maskBearer, maskUser, maskUserQ, maskDashP,
		maskMySQL, maskGHSet} {
		s = re.ReplaceAllString(s, "${1}***")
	}
	s = maskURLPw.ReplaceAllString(s, "${1}***@")
	s = maskURLUsr.ReplaceAllString(s, "${1}***@")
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
