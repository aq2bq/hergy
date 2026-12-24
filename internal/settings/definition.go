package settings

import (
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

// Definition is the configured graph, team template, and ledger rules.
type Definition struct {
	Name        domainname.DefinitionName
	Description string
	Graph       *Graph
	Prompt      string
	Ledger      []Ledger
}

// ReadDescription trims a definition's description and checks its one-line form.
func ReadDescription(text string) (string, string) {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return "", "error.description_missing"
	case strings.Contains(text, "\n"):
		return "", "error.description_multiline"
	default:
		return text, ""
	}
}

// TemplateProblem reports a rejected explicit override. An absent override
// is represented by the caller and still inherits the next template.
func TemplateProblem(template, memberLabel string) *Problem {
	if strings.TrimSpace(template) == "" {
		if memberLabel == "" {
			return &Problem{Sev: Error, Key: "error.prompt_empty_team"}
		}
		return &Problem{Sev: Error, Key: "error.prompt_empty_member", Args: []any{memberLabel}}
	}
	if strings.Contains(template, "%{spawn}") {
		return &Problem{Sev: Error, Key: "error.spawn_placeholder_gone"}
	}
	return nil
}
