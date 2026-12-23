package agents

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestMask(t *testing.T) {
	cases := map[string]string{
		"export API_KEY=abc123 && run":                     "export API_KEY=*** && run",
		"deploy --password=hunter2":                        "deploy --password=***",
		"GITHUB_TOKEN=x9 gh pr list":                       "GITHUB_TOKEN=*** gh pr list",
		"curl -H 'Authorization: Bearer xyz' url":          "curl -H 'Authorization: ***' url",
		"push --token ghp_a1B2c3D4e5F6g7H8i9J0k":           "push --token ***",
		"cd some_long_folder_name_without_digits":          "cd some_long_folder_name_without_digits",
		`PASSWORD="two words" run`:                         `PASSWORD=*** run`,
		"deploy --password hunter2":                        "deploy --password ***",
		"curl -H \"Authorization: Bearer abc\"\nnext line": "curl -H \"Authorization: ***\"\nnext line",
		"psql postgres://app:hunter2@db/x":                 "psql postgres://app:***@db/x",
		"curl -u admin:hunter2 https://h/x":                "curl -u admin:*** https://h/x",
		"curl -H 'X-Api-Key: abcdef' url":                  "curl -H 'X-Api-Key: ***' url",
		`echo '{"password": "hunter2"}'`:                   `echo '{"password": ***}'`,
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

// TestMaskTable has one table for the forms that must hide a secret and the words that must stay. All secrets are invented.
func TestMaskTable(t *testing.T) {
	const s = "Zq7hunter"
	hide := []string{
		"dbPass=" + s, "accessKey: " + s, "tailscale up --authkey=" + s, "password: " + s, "passwd=" + s, "DB_PASS=" + s, "MYSQL_PWD=" + s, "GPG_PASSPHRASE=" + s,
		"gpg --batch --passphrase " + s + " -d f", "curl --pass " + s + " https://h", "AWS_CREDENTIALS=" + s,
		"NPM_AUTH=" + s, "npm config set //r/:_auth=" + s, `api_key = "` + s + `"`, "mysql -u root -p" + s + " db",
		"sshpass -p " + s + " ssh h", "redis-cli -u redis://:" + s + "@db:6379", "git clone https://" + s + "@example.com/x.git",
		"psql postgres://app:" + s + "/x@db/x", "psql postgres://app:p@" + s + "@db/x", "curl -uadmin:" + s + " https://h",
		"curl --user=admin:" + s + " https://h", "curl -u 'admin:" + s + " x' https://h", `deploy --password "two ` + s + `"`,
		`run PASSWORD="two ` + s, `run --token 'two ` + s, "deploy --password -" + s, "http GET h 'Bearer " + s + "'",
		"curl -H 'Cookie: session=" + s + "' h", "curl 'https://h/x?apikey=" + s + "&a=1'", "docker login -u me -p " + s,
		"set -x API_TOKEN " + s, "API_KEY=$(echo " + s + ")", "gh secret set NAME --body " + s, `{"password": "` + s + `"}`,
		"curl -H 'Authorization: Bearer " + s + "' h", "curl -H 'X-Api-Key: " + s + "' h",
		"mariadb -u root -p" + s + " db", "mariadb-dump -p" + s + " db", "zip -r -P " + s + " a.zip d", "unzip -P" + s + " a.zip",
		"smbclient //h/s -U me%" + s, "smbclient //h/s --user=me%" + s, "smbclient //h/s -U 'me%two " + s + "'",
	}
	for _, in := range hide {
		if got := Mask(in); strings.Contains(got, s) {
			t.Errorf("LEAK %q -> %q", in, got)
		}
	}
	for _, in := range []string{
		"pass the tests", "token count", "author: Sam", "git log --author sam", "cd /home/x/src/stillboard", "git push origin release-1.2",
		"mkdir -p a/b && git log -u", "see https://example.com/a:b@c", "tests passed", "open the keyboard map",
		"compass: north", "bypass=1", "MAX_RETRIES=3", "ssh -p 22 host", "docker run -p 8080:80 web",
		"mariadb -u root -P 3306 db", "zip -r a.zip docs", "grep -P a+ a.zip", "unzip a.zip -d out", "smbclient //h/s -U me",
	} {
		if got := Mask(in); got != in {
			t.Errorf("false mask %q -> %q", in, got)
		}
	}
}

func TestNameMasked(t *testing.T) {
	a := Agent{Window: "w", Name: "deploy --token Zq7hunter"}
	if l := Build([]Agent{a}, time.Now()).Label(a); strings.Contains(l, "Zq7hunter") {
		t.Errorf("label %q", l)
	}
}
