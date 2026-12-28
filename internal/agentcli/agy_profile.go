package agentcli

import (
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
)

var agyEfforts = []string{"none", "low", "medium", "high", "xhigh", "max"}

var agyProfile = profileSettings{
	constraints: "The `effort` value must match any recognized effort suffix in the model name.",
	choices:     ProfileChoices{Efforts: agyEfforts},
	catalog:     modelCatalog{command: []string{"agy", "models"}, parse: agyModelChoices},
	fields:      ProfileFields{Model: true, Effort: true},
	read: func(_ agentmodel.Settings, args []string, env map[string]string) LegacyProfileSettings {
		return readModelArgs(args, env, agyModelFlags)
	},
	expand: func(settings agentmodel.Settings, args []string, env map[string]string) ([]string, map[string]string, error) {
		return slices.Concat(agyModelFlags.append(nil, settings), args), env, nil
	},
	check: func(settings agentmodel.Settings, args []string, env map[string]string) []agentmodel.Problem {
		legacy := readModelArgs(args, env, agyModelFlags)
		model, effort := settings.Model, settings.Effort
		if model == "" {
			model = legacy.Settings.Model
		}
		if effort == "" {
			effort = legacy.Settings.Effort
		}
		if _, suffix := agyModelEffort(string(model)); suffix != "" && effort != "" && suffix != string(effort) {
			return []agentmodel.Problem{modelProblem("effort", "profile.effort-model-conflict")}
		}
		return nil
	},
}

func agyModelEffort(name string) (base, effort string) {
	i := strings.LastIndexByte(name, '-')
	if i > 0 && slices.Contains(agyEfforts, name[i+1:]) {
		return name[:i], name[i+1:]
	}
	return name, ""
}
