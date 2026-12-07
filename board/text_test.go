package board

import (
	"strings"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
)

func TestCoarse(t *testing.T) {
	cases := map[time.Duration]string{
		-time.Minute: "1m", 0: "1m", 59 * time.Second: "1m", 4 * time.Minute: "4m",
		59*time.Minute + 59*time.Second: "59m", time.Hour: "1h", 150 * time.Minute: "2h", 26 * time.Hour: "26h",
	}
	for d, want := range cases {
		if got := Coarse(d); got != want {
			t.Errorf("Coarse(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestFit(t *testing.T) {
	st := screen.LabelBase
	long := strings.Repeat("folder-name-", 10)
	got := Fit(st, long, 100)
	if st.Width(got) > 100 || !strings.HasSuffix(got, "...") {
		t.Errorf("Fit long = %q (width %d)", got, st.Width(got))
	}
	if got := Fit(st, "ok", 100); got != "ok" {
		t.Errorf("Fit short = %q", got)
	}
	if got := Fit(st, long, 5); got != "" {
		t.Errorf("Fit tiny = %q, want empty", got)
	}
}

func TestFolder(t *testing.T) {
	cases := map[string]string{
		"/work/webshop": "webshop", "/work/webshop/": "webshop", `C:\work\shop`: "shop", "": "", "/": "",
	}
	for in, want := range cases {
		if got := Folder(in); got != want {
			t.Errorf("Folder(%q) = %q, want %q", in, got, want)
		}
	}
}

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
	}
	for in, want := range cases {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMaskHome(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	if got, want := Mask("cat /home/someone/notes/a.txt"), "cat ~/notes/a.txt"; got != want {
		t.Errorf("home: %q, want %q", got, want)
	}
}

func TestFitHuge(t *testing.T) {
	got := Fit(screen.LabelBase, strings.Repeat("x", 8000), 200)
	if screen.LabelBase.Width(got) > 200 || !strings.HasSuffix(got, "...") {
		t.Errorf("Fit huge = width %d, %q", screen.LabelBase.Width(got), got)
	}
}
