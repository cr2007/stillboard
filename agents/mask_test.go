package agents

import (
	"regexp"
	"strings"
	"testing"
)

func TestMask(t *testing.T) {
	cases := map[string]string{
		"export API_KEY=abc123 && run":                     "export API_KEY=*** && run",
		"deploy --password=hunter2":                        "deploy --password=***",
		"GITHUB_TOKEN=x9 gh pr list":                       "GITHUB_TOKEN=*** gh pr list",
		"curl -H 'Authorization: Bearer xyz' url":          "curl -H 'Authorization: ***' url",
		"push --token ghp_a1B2c3D4e5F6g7H8i9J0k":           "push --token ***",
		"git push origin release-1.2":                      "git push origin release-1.2",
		"cd some_long_folder_name_without_digits":          "cd some_long_folder_name_without_digits",
		`PASSWORD="two words" run`:                         `PASSWORD=*** run`,
		"deploy --password hunter2":                        "deploy --password ***",
		"curl -H \"Authorization: Bearer abc\"\nnext line": "curl -H \"Authorization: ***\"\nnext line",
		"psql postgres://app:hunter2@db/x":                 "psql postgres://app:***@db/x",
		"curl -u admin:hunter2 https://h/x":                "curl -u admin:*** https://h/x",
		"curl -H 'X-Api-Key: abcdef' url":                  "curl -H 'X-Api-Key: ***' url",
		`echo '{"password": "hunter2"}'`:                   `echo '{"password": "***"}'`,
		"mkdir -p a/b && git log -u":                       "mkdir -p a/b && git log -u",
		"see https://example.com/a:b@c":                    "see https://example.com/a:b@c",
		"echo ghp_a1B2c3D4e5F6g7H8i9J0k":                   "echo ***",
	}
	for in, want := range cases {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMaskHome(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	t.Setenv("USERPROFILE", "/home/someone") // os.UserHomeDir reads this on Windows
	if got, want := Mask("cat /home/someone/notes/a.txt"), "cat ~/notes/a.txt"; got != want {
		t.Errorf("home: %q, want %q", got, want)
	}
}

var tokChars = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func FuzzMask(f *testing.F) {
	for _, s := range []string{"abc123", "-x", "_", "hunter2", "KEY"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, tok string) {
		if !tokChars.MatchString(tok) {
			return
		}
		if got := Mask("API_KEY=" + tok); strings.Contains(got, "="+tok) {
			t.Errorf("Mask(%q) = %q", "API_KEY="+tok, got)
		}
	})
}
