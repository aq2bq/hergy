package settings

import (
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"github.com/aq2bq/hergy/internal/i18n"
)

// ProfileRules describes the CLI-specific validation and launch projection
// supplied when a catalog is built.
type ProfileRules interface {
	Problems(agentkind.Kind, agentmodel.Settings, []string, map[string]string) []agentmodel.Problem
	Expand(agentkind.Kind, agentmodel.Settings, []string, map[string]string) ([]string, map[string]string, error)
}

// ModelSettingsProblems attaches the same diagnostics in file and form checks.
func ModelSettingsProblems(rules ProfileRules, name, kind string, model agentmodel.Settings, args []string, env map[string]string) []Problem {
	if model == (agentmodel.Settings{}) {
		return nil
	}
	if rules == nil {
		return []Problem{{Sev: Error, Field: "kind", Text: i18n.Tf("profile.model-rules-unavailable", name)}}
	}
	var out []Problem
	for _, problem := range rules.Problems(agentkind.FromProfile(kind), model, args, env) {
		out = append(out, Problem{
			Sev: Error, Field: problem.Field, Key: problem.Key, Args: problem.Args,
			Text: i18n.Tf("profile.model-field-problem", name, problem.Field, i18n.Tf(problem.Key, problem.Args...)),
		})
	}
	return out
}
