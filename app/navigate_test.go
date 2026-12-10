package app

import "testing"

func TestSameOrigin(t *testing.T) {
	cases := []struct {
		url, origin string
		want        bool
	}{
		{"mygo://localhost/", "mygo://localhost", true},
		{"mygo://localhost", "mygo://localhost", true},
		{"mygo://localhost/settings?x=1#top", "mygo://localhost", true},
		{"MYGO://LOCALHOST/", "mygo://localhost", true},
		{"http://localhost:5173/", "http://localhost:5173", true},
		{"http://localhost:5173/a?b#c", "http://localhost:5173", true},

		{"mygo://localhost.evil/", "mygo://localhost", false},
		{"mygo://evil.localhost/", "mygo://localhost", false},
		{"mygo://localhost@evil/", "mygo://localhost", false},
		{"mygo://localhost:8080/", "mygo://localhost", false},
		{"mygo://other/", "mygo://localhost", false},
		{"http://mygo.localhost/", "mygo://localhost", false},
		{"file:///etc/passwd", "mygo://localhost", false},
		{"about:blank", "mygo://localhost", false},
		{"data:text/html,x", "mygo://localhost", false},
		{"javascript:alert(1)", "mygo://localhost", false},
		{"https://example.com/", "mygo://localhost", false},
		{"http://localhost/", "mygo://localhost", false},
		{"http://localhost:5174/", "http://localhost:5173", false},
		{"https://localhost:5173/", "http://localhost:5173", false},
		{"mygo:localhost", "mygo://localhost", false},
		{"", "mygo://localhost", false},
		{"%zz", "mygo://localhost", false},
	}
	for _, c := range cases {
		if got := sameOrigin(c.url, c.origin); got != c.want {
			t.Errorf("sameOrigin(%q, %q) = %v, want %v", c.url, c.origin, got, c.want)
		}
	}
}

func TestAppOrigin(t *testing.T) {
	if got := appOrigin(false, "http://localhost:5173/"); got != "mygo://localhost" {
		t.Errorf("release: %q", got)
	}
	if got := appOrigin(true, ""); got != "mygo://localhost" {
		t.Errorf("dev without a dev server: %q", got)
	}
	if got := appOrigin(true, "http://localhost:5173/"); got != "http://localhost:5173" {
		t.Errorf("dev: %q", got)
	}
}
