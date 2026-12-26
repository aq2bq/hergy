package profileyaml

import (
	"slices"
	"strconv"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"github.com/aq2bq/hergy/internal/i18n"
	"go.yaml.in/yaml/v3"
)

type modelField struct {
	key    string
	decode func(*yaml.Node, *agentmodel.Settings) error
	encode func(agentmodel.Settings) *yaml.Node
}

// Model fields appear between kind and args in this order. Encoding an unset
// field yields no node, so writing and editing use the same scalar values.
var modelFields = [...]modelField{
	{
		key: "model",
		decode: func(node *yaml.Node, values *agentmodel.Settings) error {
			text, err := readModelText(node)
			values.Model = agentmodel.Model(text)
			return err
		},
		encode: func(values agentmodel.Settings) *yaml.Node {
			return optionalModelText(string(values.Model))
		},
	},
	{
		key: "effort",
		decode: func(node *yaml.Node, values *agentmodel.Settings) error {
			text, err := readModelText(node)
			values.Effort = agentmodel.Effort(text)
			return err
		},
		encode: func(values agentmodel.Settings) *yaml.Node {
			return optionalModelText(string(values.Effort))
		},
	},
	{
		key: "fast",
		decode: func(node *yaml.Node, values *agentmodel.Settings) error {
			var value any
			if err := node.Decode(&value); err != nil {
				return err
			}
			fast, ok := value.(bool)
			if !ok {
				return i18n.Errorf("profile.fast-value-boolean")
			}
			values.Fast = agentmodel.FastFromBool(fast)
			return nil
		},
		encode: func(values agentmodel.Settings) *yaml.Node {
			value, set := values.Fast.Bool()
			if !set {
				return nil
			}
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(value)}
		},
	},
}

func readModelText(node *yaml.Node) (string, error) {
	var value any
	if err := node.Decode(&value); err != nil {
		return "", err
	}
	text, ok := value.(string)
	if !ok || text == "" {
		return "", i18n.Errorf("profile.model-value-string")
	}
	return text, nil
}

func optionalModelText(text string) *yaml.Node {
	if text == "" {
		return nil
	}
	return emitProfilesText(text)
}

// ProfileKeys lists the keys accepted in a profile, in emission order.
func ProfileKeys() []string {
	keys := []string{"kind"}
	for _, field := range modelFields {
		keys = append(keys, field.key)
	}
	return append(keys, "args", "env")
}

func knownModelField(key string) bool {
	return slices.ContainsFunc(modelFields[:], func(field modelField) bool { return field.key == key })
}

// ModelFieldError locates a model setting that could not be read.
type ModelFieldError struct {
	Field string
	Line  int
	Err   error
}

// ReadModelSettings reads the optional fields from their effective YAML values.
func ReadModelSettings(lookup func(string) *yaml.Node) (agentmodel.Settings, []ModelFieldError) {
	var values agentmodel.Settings
	var problems []ModelFieldError
	for _, field := range modelFields {
		node := lookup(field.key)
		if node == nil {
			continue
		}
		if err := field.decode(node, &values); err != nil {
			problems = append(problems, ModelFieldError{Field: field.key, Line: node.Line, Err: err})
		}
	}
	return values, problems
}

// ModelSettingEdits writes the changed model fields in the profile's field order.
func ModelSettingEdits(name string, before, after agentmodel.Settings) []Op {
	var edits []Op
	for i := range modelFields {
		field := &modelFields[i]
		old, next := field.encode(before), field.encode(after)
		if !sameModelScalar(old, next) {
			edits = append(edits, modelSettingEdit{name: name, field: field, value: next})
		}
	}
	return edits
}

func sameModelScalar(a, b *yaml.Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Tag == b.Tag && a.Value == b.Value
}
