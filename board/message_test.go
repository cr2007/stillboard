package board

import "testing"

func TestParseMessage(t *testing.T) {
	path := "/work/app/src/routes/settings/members/page.tsx"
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
		{"plan: Split the board text layer", "approval", "Approve the plan?", "Split the board text layer", false},
		{"Line one\nline two\nline three", "", "Line one", "line two line three", false},
		{"Which database should I migrate first?", "question", "Which database should I migrate first?", "", false},
	}
	for _, c := range cases {
		q, cmd, p := parseMessage(c.msg, c.blockedBy)
		if q != c.question || cmd != c.command || p != c.path {
			t.Errorf("parseMessage(%q, %q) = %q, %q, %v; want %q, %q, %v", c.msg, c.blockedBy, q, cmd, p, c.question, c.command, c.path)
		}
	}
}
