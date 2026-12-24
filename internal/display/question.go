package display

import (
	"regexp"
	"strings"
)

// AskingLine keeps the legacy team-level summary. Each waiting member also
// carries a focused question or permission block, without terminal history.
func AskingLine(text string) string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "●"))
		if line != "" {
			lines = append(lines, line)
		}
	}
	for _, line := range lines {
		for _, mark := range []string{"よいか", "ますか", "ですか", "?", "？"} {
			if strings.Contains(line, mark) {
				return line
			}
		}
	}
	if len(lines) > 0 {
		return lines[0]
	}
	return ""
}

var permissionYes = regexp.MustCompile(`(?i)^(?:[›❯>]\s*)?1\.\s+Yes(?:$|[, .].*)`)
var permissionAgain = regexp.MustCompile(`(?i)^(?:[›❯>]\s*)?2\.\s+Yes(?:$|[, .].*)`)
var permissionNo = regexp.MustCompile(`(?i)^(?:[›❯>]\s*)?3\.\s+No(?:$|[, .].*)`)

// PermissionQuestion exposes only a recognized approval block.
func PermissionQuestion(text string) string {
	var lines []string
	start, yes, no := -1, -1, -1
	for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
		// Here-documents can contain literal headings and menu choices. Text alone
		// cannot distinguish those from the terminal UI, so leave them in the terminal.
		if strings.Contains(line, "<<") {
			return ""
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		i := len(lines)
		lines = append(lines, strings.TrimRight(line, " \t"))
		lower := strings.ToLower(trimmed)
		if lower == "would you like to run the following command?" || lower == "bash command" || lower == "permission required" {
			if start >= 0 {
				return ""
			}
			start = i
		}
		if permissionYes.MatchString(trimmed) {
			if yes >= 0 {
				return ""
			}
			yes = i
		}
		if permissionNo.MatchString(trimmed) {
			if no >= 0 {
				return ""
			}
			no = i
		}
	}
	if start < 0 || yes <= start+1 || no != len(lines)-1 || no <= yes {
		return ""
	}
	// The choices must be consecutive at the tail, never separated by command text
	// or output from an earlier answered prompt.
	if no != yes+1 && (no != yes+2 || !permissionAgain.MatchString(strings.TrimSpace(lines[yes+1]))) {
		return ""
	}
	result := strings.Join(lines[start:], "\n")
	if len(lines)-start > 24 || len(result) > 4000 {
		return ""
	}
	return result
}
