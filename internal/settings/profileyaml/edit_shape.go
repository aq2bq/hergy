package profileyaml

import (
	"github.com/aq2bq/hergy/internal/yamledit"
	"go.yaml.in/yaml/v3"
)

// IsNullCollection reports whether a collection carries a null tag that the
// YAML decoder ignores when reading the collection's entries.
func IsNullCollection(node *yaml.Node) bool {
	return node != nil && (node.Kind == yaml.SequenceNode || node.Kind == yaml.MappingNode) && node.ShortTag() == "!!null"
}

// EditableEnvKey reports whether the key has a scalar spelling the editor can
// use to identify the environment row in source.
func EditableEnvKey(node *yaml.Node) bool {
	return node.Kind == yaml.ScalarNode && node.ShortTag() != "!!binary" && node.ShortTag() != "!!null"
}

func uneditableProfileField(profiles *yaml.Node) string {
	if profiles == nil || profiles.Kind != yaml.MappingNode {
		return ""
	}
	for i := 1; i < len(profiles.Content); i += 2 {
		profile := profiles.Content[i]
		if IsNullCollection(yamledit.MappingValue(profile, "args")) {
			return "args"
		}
		env := yamledit.MappingValue(profile, "env")
		if IsNullCollection(env) {
			return "env"
		}
		if env == nil || env.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j < len(env.Content); j += 2 {
			if !EditableEnvKey(env.Content[j]) {
				return "env"
			}
		}
	}
	return ""
}
