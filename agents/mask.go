package agents

import (
	"os"
	"regexp"
	"strings"
)

// secretWord is a word that ends the name of a secret value: password, token, api key and so on.
const secretWord = `pass(?:wd|word|phrase)?|pwd|secret|token|auth(?:orization)?|credentials?|api[_ -]?key|key|cookie|sig(?:nature)?`

// secretValue is a value after a secret name: quoted (also a quote that tuios cut), a $(...) call, or one word.
const secretValue = `(?:"[^"]*"|'[^']*'|["'][^\n]*|\$\([^)\n]*\)|[^\s'"]+)`

var (
	maskHeader = regexp.MustCompile(`(?i)((?:authorization|cookie)[ \t]*:[ \t]*)[^'"\n]+`)
	maskAssign = regexp.MustCompile(`(?i)(["']?[A-Za-z0-9_.-]*(?:` + secretWord + `)["']?[ \t]*[=:][ \t]*)` + secretValue)
	maskFlag   = regexp.MustCompile(`(?i)(--?[A-Za-z0-9_.-]*(?:` + secretWord + `)[ \t]+)(?:"[^"]*"|'[^']*'|["'][^\n]*|-?[^\s'"-]\S*)`)
	// maskCaps is a shell variable in capitals with its value after a space, as in "set -x API_TOKEN value".
	maskCaps   = regexp.MustCompile(`(\b[A-Z][A-Z0-9]*_[A-Z0-9_]*(?:` + strings.ToUpper(secretWord) + `)[ \t]+)` + secretValue)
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
