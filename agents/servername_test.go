package agents

import "testing"

// validServer takes the tuios name rule exactly: the edge characters and 14 characters pass; any other
// character, and 15 characters, fail.
func TestValidServerEdges(t *testing.T) {
	for _, s := range []string{"azAZ09-_", "aaaaaaaaaaaaaa", "z", "Z", "9"} {
		if !validServer(s) {
			t.Errorf("validServer(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"aaaaaaaaaaaaaaa", `a\b`, "a/b", "a.b", "a:b", "a[b", "a{b", "a`b", "a@b", "a b"} {
		if validServer(s) {
			t.Errorf("validServer(%q) = true, want false", s)
		}
	}
}
