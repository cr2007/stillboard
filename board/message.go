package board

import "strings"

// parseMessage reads the tuios message forms of a masked agent message. It gives the question to show and the
// command under it. path is true when the command is one token with a "/": then the end of it is the important part.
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
		tool, detail, _ := strings.Cut(strings.TrimPrefix(question, "approve "), ": ")
		question, command = "Approve "+tool+"?", detail
	case strings.HasPrefix(question, "plan: "):
		question, command = "Approve the plan?", strings.TrimPrefix(question, "plan: ")
	}
	return question, command, strings.Contains(command, "/") && !strings.ContainsAny(command, " \t")
}
