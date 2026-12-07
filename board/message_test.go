package board

import "testing"

func TestParseMessage(t *testing.T) {
	path := "/work/app/src/routes/settings/members/page.tsx"
	spaced := "/Users/x/Library/Application Support/app/settings.json"
	win := `C:\Users\x\project\src\file.go`
	cases := []struct {
		msg, blockedBy, question, command string
		path                              bool
	}{
		{"", "approval", "Waits for your approval", "", false},
		{"", "question", "Has a question for you", "", false},
		{"", "", "Waits for you", "", false},
		{"approve Edit: " + path, "approval", "Approve Edit?", path, true},
		{"approve Bash: git push origin main", "approval", "Approve Bash?", "git push origin main", false},
		{"approve a tool call", "approval", "Approve a tool call?", "", false},
		{"approve WebFetch", "approval", "Approve WebFetch?", "", false},
		{"approve Edit: ", "approval", "Approve Edit?", "", false},
		{"plan: ", "approval", "Approve the plan?", "", false},
		{"plan: Split the board text layer", "approval", "Approve the plan?", "Split the board text layer", false},
		{"Line one\nline two\nline three", "", "Line one", "line two line three", false},
		{"Which database should I migrate first?", "question", "Which database should I migrate first?", "", false},
		{"approve Edit: " + spaced, "approval", "Approve Edit?", spaced, true},
		{"approve Edit: " + win, "approval", "Approve Edit?", win, true},
		{"approve Read: ~/notes/a b.md", "approval", "Approve Read?", "~/notes/a b.md", true},
		{"approve Read: src/app/page.tsx", "approval", "Approve Read?", "src/app/page.tsx", true},
		{"approve Bash: git push", "approval", "Approve Bash?", "git push", false},
		{"approve the following change?", "approval", "Approve the following change?", "", false},
	}
	for _, c := range cases {
		q, cmd, p := parseMessage(c.msg, c.blockedBy)
		if q != c.question || cmd != c.command || p != c.path {
			t.Errorf("parseMessage(%q, %q) = %q, %q, %v; want %q, %q, %v", c.msg, c.blockedBy, q, cmd, p, c.question, c.command, c.path)
		}
	}
}

func TestSplitMessage(t *testing.T) {
	for _, tc := range []struct{ in, q, cmd string }{
		{"Allow Bash?\ngit push", "Allow Bash?", "git push"},
		{"Just one line", "Just one line", ""},
		{"", "", ""},
		{"\n\nQ\nC1\nC2", "Q", "C1 C2"},
	} {
		if q, cmd := splitMessage(tc.in); q != tc.q || cmd != tc.cmd {
			t.Errorf("%q: (%q, %q), want (%q, %q)", tc.in, q, cmd, tc.q, tc.cmd)
		}
	}
}
