package board

import (
	"strings"
	"testing"
)

// Class: message forms that the overlay reads wrong (see docs/bug-classes.md).
// Rule: for any message the overlay gets a question and a command with no edge space and no line break. The hook form
// "approve TOOL: DETAIL" gives the tool and the detail, each trimmed, with any space around the colon. A detail that
// starts as a path ("/", "~/", a drive letter), or is one token with a "/", is a path.

// pathForms are the starts of a path, as a person or a hook writes them.
var pathForms = []string{"/", "~/", `C:\`, "c:/", "D:\\Program Files\\"}

func FuzzParseMessage(f *testing.F) {
	f.Add("approve Edit:/work/a.go", "Edit", "/work/a b/c.go", uint8(0))               // 043e505: no space after the colon
	f.Add("plan:  split the text layer ", "Read?", "notes/a.md", uint8(4))             // 043e505: the plan detail is trimmed
	f.Add("Line one\n\n line two \nline three", "Edit", `x\My Project\y.go`, uint8(2)) // 8477498: spaces in a path
	f.Add("approve WebFetch", "Bash", "src/app/page.tsx", uint8(5))                    // 7328105: one token with a slash
	f.Fuzz(func(t *testing.T, msg, tool, detail string, form uint8) {
		// any message: trimmed, one line each
		for _, by := range []string{"", "approval", "question"} {
			q, cmd, _ := parseMessage(msg, by)
			for _, s := range []string{q, cmd} {
				if s != strings.TrimSpace(s) || strings.Contains(s, "\n") {
					t.Fatalf("parseMessage(%q, %q) = %q, %q: edge space or line break", msg, by, q, cmd)
				}
			}
			if q == "" {
				t.Fatalf("parseMessage(%q, %q): no question", msg, by)
			}
		}
		// the hook form, with any space round the colon
		if strings.ContainsAny(tool, ":\n\r") || strings.ContainsAny(detail, "\n\r") || strings.TrimSpace(tool) == "" {
			return
		}
		spaces := []string{"", " ", "  "}
		hook := "approve " + tool + spaces[form%3] + ":" + spaces[form/3%3] + detail
		q, cmd, path := parseMessage(hook, "approval")
		if want := "Approve " + strings.TrimSuffix(strings.TrimSpace(tool), "?") + "?"; q != want || cmd != strings.TrimSpace(detail) {
			t.Fatalf("parseMessage(%q) = %q, %q; want %q, %q", hook, q, cmd, want, strings.TrimSpace(detail))
		}
		// a path detail, with any spaces inside it
		d := strings.TrimSpace(detail)
		if d == "" || strings.HasPrefix(d, "/") || strings.HasPrefix(d, "~") || len(d) > 1 && d[1] == ':' {
			return
		}
		p := pathForms[int(form)%len(pathForms)] + d
		if _, cmd, path = parseMessage("approve "+tool+": "+p, "approval"); cmd != p || !path {
			t.Fatalf("parseMessage(approve %s: %q) = %q, path %v; want a path", tool, p, cmd, path)
		}
		if tok := "a/" + strings.Fields(d)[0]; !func() bool { _, _, p := parseMessage("approve "+tool+": "+tok, "approval"); return p }() {
			t.Fatalf("one token %q with a slash is not a path", tok)
		}
	})
}
