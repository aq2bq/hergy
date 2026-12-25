package profileyaml

import (
	"fmt"
	"strconv"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"github.com/aq2bq/hergy/internal/settings"
	"go.yaml.in/yaml/v3"
)

var modelSettingKeys = [...]string{"model", "effort", "fast"}

// SetModelSettingValue decodes one optional YAML value without coercing scalars.
func SetModelSettingValue(target *agentmodel.Settings, field string, value any) error {
	if value == nil {
		return nil
	}
	switch field {
	case "model", "effort":
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("must be a string")
		}
		if field == "model" {
			target.Model = agentmodel.Model(text)
		} else {
			target.Effort = agentmodel.Effort(text)
		}
	case "fast":
		fast, ok := value.(bool)
		if !ok {
			return fmt.Errorf("must be true or false")
		}
		target.Fast = agentmodel.FastFromBool(fast)
	}
	return nil
}

// ModelSettingsProblems is shared by profile loading, validation and editing.
func ModelSettingsProblems(name, kind string, model agentmodel.Settings, args []string, env map[string]string) []settings.Problem {
	driver := agentcli.Lookup(agentkind.FromProfile(kind))
	var out []settings.Problem
	for _, problem := range driver.ProfileSettingsProblems(model, args, env) {
		out = append(out, settings.Problem{
			Sev: settings.Error, Field: problem.Field,
			Text: fmt.Sprintf("profiles.%s.%s: %s", name, problem.Field, problem.Message),
		})
	}
	return out
}

func modelSettingNode(key string, values agentmodel.Settings) *yaml.Node {
	switch key {
	case "model":
		if values.Model != "" {
			return emitProfilesText(string(values.Model))
		}
	case "effort":
		if values.Effort != "" {
			return emitProfilesText(string(values.Effort))
		}
	case "fast":
		if value, set := values.Fast.Bool(); set {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(value)}
		}
	}
	return nil
}
