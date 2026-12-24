package settings

import "strings"

// TemplateSource identifies where a member's prompt template was written.
type TemplateSource uint8

// The possible sources of a member template.
const (
	DefaultTemplate TemplateSource = iota
	TeamTemplate
	MemberTemplate
)

// SelectTemplate chooses the member's template over the team's and the default.
func (m MemberNode) SelectTemplate(team, fallback string) (string, TemplateSource) {
	switch {
	case m.HasPrompt:
		return m.Prompt, MemberTemplate
	case team != "":
		return team, TeamTemplate
	default:
		return fallback, DefaultTemplate
	}
}

// MissingTemplatePart returns the first required placeholder absent from a template.
func MissingTemplatePart(template string) string {
	for _, part := range []string{"role_doc", "docs"} {
		if !strings.Contains(template, "%{"+part+"}") {
			return part
		}
	}
	return ""
}
