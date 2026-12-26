package settings

import "strings"

// PromptTemplateSource identifies where a member's prompt template was written.
type PromptTemplateSource uint8

// The possible sources of a member template.
const (
	DefaultPromptTemplate PromptTemplateSource = iota
	TeamPromptTemplate
	MemberPromptTemplate
)

// SelectPromptTemplate chooses the member's template over the team template's and the default.
func (m MemberNode) SelectPromptTemplate(teamTemplate, fallback string) (string, PromptTemplateSource) {
	switch {
	case m.HasPrompt:
		return m.Prompt, MemberPromptTemplate
	case teamTemplate != "":
		return teamTemplate, TeamPromptTemplate
	default:
		return fallback, DefaultPromptTemplate
	}
}

// MissingPromptTemplatePart returns the first required placeholder absent from a template.
func MissingPromptTemplatePart(template string) string {
	for _, part := range []string{"role_doc", "docs"} {
		if !strings.Contains(template, "%{"+part+"}") {
			return part
		}
	}
	return ""
}
