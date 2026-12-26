// Package prose describes Markdown definitions without rewriting their text.
package prose

import (
	"strings"
	"unicode/utf8"
)

// Document keeps the exact text read from a definition.
type Document struct{ Text string }

// Title returns the first line without its Markdown heading marker, or fallback
// when that line is empty. It never searches later lines for a title.
func (d Document) Title(fallback string) string {
	line, _, _ := strings.Cut(d.Text, "\n")
	line = strings.TrimSpace(line)
	marker := len(line) - len(strings.TrimLeft(line, "#"))
	if marker > 0 && marker <= 6 && (marker == len(line) || line[marker] == ' ' || line[marker] == '\t') {
		line = strings.TrimSpace(line[marker:])
	}
	if line == "" {
		return fallback
	}
	return line
}

// Chars counts Unicode code points, including whitespace and Markdown syntax.
// CRLF counts as LF, without changing Text.
func (d Document) Chars() int {
	return utf8.RuneCountInString(strings.ReplaceAll(d.Text, "\r\n", "\n"))
}
