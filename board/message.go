package board

import (
	"regexp"
	"strings"
)

// pathStart matches the start of a path: "/", "~/" or a drive letter such as "C:\".
var pathStart = regexp.MustCompile(`^(?:/|~/|[A-Za-z]:[\\/])`)

// parseMessage reads the tuios message forms of a masked agent message. It gives the question to show and the
// command under it. path is true when the command starts as a path, also with spaces or backslashes: then the end
// of it is the important part.
func parseMessage(msg, blockedBy string) (question, command string, path bool) {
	question, command = splitMessage(msg)
	switch {
	case question == "" && blockedBy == "approval":
		return "Waits for your approval", "", false
	case question == "" && blockedBy == "question":
		return "Has a question for you", "", false
	case question == "":
		return "Waits for you", "", false
	case command != "": // more than one line: not a hook form
	case strings.HasPrefix(question, "approve "):
		tool, detail, _ := strings.Cut(strings.TrimPrefix(question, "approve "), ":")
		question, command = "Approve "+strings.TrimSuffix(strings.TrimSpace(tool), "?")+"?", strings.TrimSpace(detail)
	case strings.HasPrefix(question, "plan:"):
		question, command = "Approve the plan?", strings.TrimSpace(strings.TrimPrefix(question, "plan:"))
	}
	// one token with "/" and no space is a relative path
	return question, command, pathStart.MatchString(command) || strings.Contains(command, "/") && !strings.ContainsAny(command, " \t")
}

// splitMessage gives the first non-empty line as the question,
// and the other non-empty lines, joined with a space, as the command.
func splitMessage(s string) (question, command string) {
	var rest []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if question == "" {
			question = l
		} else {
			rest = append(rest, l)
		}
	}
	return question, strings.Join(rest, " ")
}
