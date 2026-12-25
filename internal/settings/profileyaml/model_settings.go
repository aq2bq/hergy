package profileyaml

import (
	"strconv"

	"github.com/aq2bq/hergy/internal/i18n"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"go.yaml.in/yaml/v3"
)

var modelSettingKeys = [...]string{"model", "effort", "fast"}

// SetModelSettingValue decodes one optional YAML value without coercing scalars.
func SetModelSettingValue(target *agentmodel.Settings, field string, value any) error {
	switch field {
	case "model", "effort":
		text, ok := value.(string)
		if !ok || text == "" {
			return i18n.Errorf("profile.model-value-string")
		}
		if field == "model" {
			target.Model = agentmodel.Model(text)
		} else {
			target.Effort = agentmodel.Effort(text)
		}
	case "fast":
		fast, ok := value.(bool)
		if !ok {
			return i18n.Errorf("profile.fast-value-boolean")
		}
		target.Fast = agentmodel.FastFromBool(fast)
	}
	return nil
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
