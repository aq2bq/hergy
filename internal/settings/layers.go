package settings

import domainplace "github.com/aq2bq/hergy/internal/domain/place"

// LayerPresence records which layers contain a named resource.
type LayerPresence struct {
	Project bool
	Global  bool
}

// LayerResolution identifies the effective layer and any hidden layer.
type LayerResolution struct {
	Effective domainplace.Selection
	Hidden    domainplace.Selection
}

// Resolve chooses the project resource first. The caller supplies the place
// to display when neither layer contains the resource.
func (p LayerPresence) Resolve(missing domainplace.Selection) LayerResolution {
	if p.Project {
		result := LayerResolution{Effective: "project"}
		if p.Global {
			result.Hidden = "global"
		}
		return result
	}
	if p.Global {
		return LayerResolution{Effective: "global"}
	}
	return LayerResolution{Effective: missing}
}

// NameChoice identifies a name and its first layer in the supplied order.
type NameChoice struct {
	Name  string
	Layer int
}

// ResolveNames keeps the first occurrence of each name in layer and file order.
func ResolveNames(layers ...[]string) []NameChoice {
	var choices []NameChoice
	seen := make(map[string]bool)
	for i, names := range layers {
		for _, name := range names {
			if !seen[name] {
				choices = append(choices, NameChoice{Name: name, Layer: i})
				seen[name] = true
			}
		}
	}
	return choices
}
