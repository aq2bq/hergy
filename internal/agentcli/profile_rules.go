package agentcli

import (
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/agentmodel"
)

// ProfileRules resolves the settings rule for a registered kind.
type ProfileRules struct{}

// Problems reports the selected driver's profile problems.
func (ProfileRules) Problems(kind string, settings agentmodel.Settings, args []string, env map[string]string) []agentmodel.Problem {
	return Lookup(agentkind.FromProfile(kind)).ProfileSettingsProblems(settings, args, env)
}

// Expand converts the selected driver's settings to an invocation.
func (ProfileRules) Expand(kind string, settings agentmodel.Settings, args []string, env map[string]string) ([]string, map[string]string, error) {
	return Lookup(agentkind.FromProfile(kind)).ExpandProfileSettings(settings, args, env)
}
