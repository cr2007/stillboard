package app

import (
	"strings"
	"testing"
)

// Class: a file, folder or page that others can reach (see docs/bug-classes.md).
// Rule: the window takes a URL only when its text starts with the app origin, in any case, and the origin ends there:
// a path, a query, a fragment or nothing comes next. So a browser reads the same origin from it.

func FuzzSameOrigin(f *testing.F) {
	for _, s := range []string{"mygo://localhost/", "MYGO://LOCALHOST/x?y#z", "mygo://localhost.evil/", "mygo://localhost@evil/",
		"mygo://localhost:8080/", "mygo:localhost", "%zz", "mygo://localhost\\@evil/", "mygo://user:pw@localhost/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		for _, origin := range []string{"mygo://localhost", "http://localhost:5173"} {
			if !sameOrigin(raw, origin) {
				continue
			}
			if l := strings.ToLower(raw); !strings.HasPrefix(l, origin) || len(l) > len(origin) && !strings.ContainsRune("/?#", rune(l[len(origin)])) {
				t.Fatalf("sameOrigin(%q, %q) = true", raw, origin)
			}
		}
	})
}
