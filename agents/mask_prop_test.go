package agents

import (
	"strings"
	"testing"
)

// Class: a secret that shows on the panel (see docs/bug-classes.md).
// Rule: a secret in any of the command forms that Mask knows does not show in the masked text, with any text around
// it and any key name.

// secretForms put the key name n and the secret v in a command. Each %[1]s is n, each %[2]s is v.
var secretForms = []string{
	"%[1]sKEY=%[2]s", "%[1]sToken=\"%[2]s and more\"", "%[1]s_SECRET='%[2]s'", "--%[1]spassword %[2]s",
	"-%[1]stoken=%[2]s", "Authorization: Bearer %[2]s", "authorization:%[2]s", "X-%[1]sApi-Key: %[2]s",
	`{"%[1]spassword": "%[2]s"}`, `'%[1]stoken' : '%[2]s'`, "postgres://%[1]sapp:%[2]s@db/x",
	"curl -u %[1]sadmin:%[2]s https://h/x", "curl --user me:%[2]s h",
}

// secretChars keeps the characters of s that a secret token can have in every form.
func secretChars(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_.+=~", r)) {
			return r
		}
		return -1
	}, s)
}

func FuzzMaskSecret(f *testing.F) {
	f.Add("psql", "", "hunter2", uint8(10), "") // 2ce54cb: four more forms
	f.Add("curl -H", "", "abcdef", uint8(7), "url")
	f.Add("echo", "", "hunter2", uint8(8), "")
	f.Add("", "admin", "hunter2", uint8(11), "")
	f.Add("deploy", "", "two", uint8(1), "run")  // 3c8c6b8: a quoted value with spaces
	f.Add("deploy", "", "hunter2", uint8(3), "") // 3c8c6b8: a flag value
	f.Fuzz(func(t *testing.T, pre, name, secret string, form uint8, post string) {
		v := "Zq" + secretChars(secret)
		n := strings.Map(func(r rune) rune {
			if r < 128 && (r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '_') {
				return r
			}
			return -1
		}, name)
		if len(v) < 6 || strings.Contains(pre+post, "Zq") {
			return
		}
		pre, post = strings.TrimSpace(strings.ReplaceAll(pre, "\n", " ")), strings.TrimSpace(strings.ReplaceAll(post, "\n", " "))
		cmd := strings.TrimSpace(pre + " " + strings.ReplaceAll(strings.ReplaceAll(secretForms[int(form)%len(secretForms)], "%[1]s", n), "%[2]s", v) + " " + post)
		if got := Mask(cmd); strings.Contains(got, v) {
			t.Fatalf("Mask(%q) = %q: the secret shows", cmd, got)
		}
	})
}
