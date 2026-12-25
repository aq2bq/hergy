package agentcli

import (
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/agentmodel"
)

// ProfileRules resolves the settings rule for a registered kind.
type ProfileRules struct{}

func (ProfileRules) Problems(kind agentkind.Kind, settings agentmodel.Settings, args []string, env map[string]string) []agentmodel.Problem {
	return Lookup(kind).ProfileSettingsProblems(settings, args, env)
}

func (ProfileRules) Expand(kind agentkind.Kind, settings agentmodel.Settings, args []string, env map[string]string) ([]string, map[string]string, error) {
	return Lookup(kind).ExpandProfileSettings(settings, args, env)
}
