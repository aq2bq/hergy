package profileyaml

import (
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"go.yaml.in/yaml/v3"
)

// argsOf accepts only strings, so an unquoted number is an error; quote numbers.
func argsOf(value []any, label string) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	out := make([]string, 0, len(value))
	for i, item := range value {
		text, err := argumentOf(item, label, i)
		if err != nil {
			return nil, err
		}
		out = append(out, text)
	}
	return out, nil
}

// ReadArgument decodes an individual source argument for field-level diagnostics.
func ReadArgument(node *yaml.Node, label string, index int) (string, error) {
	var value any
	if err := node.Decode(&value); err != nil {
		return "", i18n.Errorf("error.arg_not_string", label, index)
	}
	return argumentOf(value, label, index)
}

func argumentOf(value any, label string, index int) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", i18n.Errorf("error.arg_not_string", label, index)
	}
	if !settings.ValidArgument(text) {
		return "", i18n.Errorf("error.arg_nul", label, index)
	}
	return text, nil
}

// envOf accepts only a mapping of variable name to string value.
func envOf(value map[string]any, label string) (map[string]string, error) {
	if len(value) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(value))
	for key, item := range value {
		if err := checkEnvKey(key, label); err != nil {
			return nil, err
		}
		text, err := envValueOf(item, label, key)
		if err != nil {
			return nil, err
		}
		out[key] = text
	}
	return out, nil
}

// ReadEnvKey decodes one YAML mapping key as the launch reader does.
func ReadEnvKey(node *yaml.Node, label string) (string, error) {
	var key string
	if err := node.Decode(&key); err != nil {
		return "", i18n.Errorf("error.not_variable_name", label, node.Value)
	}
	return key, checkEnvKey(key, label)
}

func checkEnvKey(key, label string) error {
	if !settings.ValidEnvName(key) {
		return i18n.Errorf("error.not_variable_name", label, key)
	}
	return nil
}

// ReadEnvValue decodes one environment value for field-level diagnostics.
func ReadEnvValue(node *yaml.Node, label, key string) (string, error) {
	var value any
	if err := node.Decode(&value); err != nil {
		return "", i18n.Errorf("error.env_not_string", label, key)
	}
	return envValueOf(value, label, key)
}

func envValueOf(value any, label, key string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", i18n.Errorf("error.env_not_string", label, key)
	}
	return text, nil
}
