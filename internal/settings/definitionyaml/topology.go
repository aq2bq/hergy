package definitionyaml

import (
	"fmt"
	"maps"
	"slices"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/yamledit"
	"go.yaml.in/yaml/v3"
)

// MergeTopology carries one run's figure edits forward when its source changes.
// Match rows by their graph identity, never by YAML line or array position.
// Only the three graph sequences can override the current definition.
func MergeTopology(base, edited, current string) (string, error) {
	if base == current {
		return edited, nil
	}
	var roots []*yaml.Node
	for _, text := range []string{base, edited, current} {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
			return "", err
		}
		if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
			return "", i18n.Errorf("error.edit_not_mapping", "team.yaml")
		}
		roots = append(roots, doc.Content[0])
	}
	for _, section := range []string{"members", "workers", "turns"} {
		if yamledit.MappingValue(roots[0], section) == nil && yamledit.MappingValue(roots[1], section) == nil {
			continue
		}
		var sets [3]topologyRows
		for i, root := range roots {
			rows, err := readTopologyRows(ensureSequence(root, section), section)
			if err != nil {
				return "", err
			}
			sets[i] = rows
		}
		merged, err := mergeRows(sets[0], sets[1], sets[2])
		if err != nil {
			return "", fmt.Errorf("%s: %w", section, err)
		}
		ensureSequence(roots[2], section).Content = merged
	}
	out, err := yaml.Marshal(roots[2])
	return string(out), err
}

type topologyRow struct {
	node   *yaml.Node
	fields map[string]string
}

type topologyRows struct {
	order []string
	byID  map[string]topologyRow
}

func readTopologyRows(seq *yaml.Node, section string) (topologyRows, error) {
	rows := topologyRows{byID: make(map[string]topologyRow)}
	for _, node := range seq.Content {
		row := topologyRow{node: node, fields: make(map[string]string)}
		var id string
		if section == "turns" {
			a, b, err := parseTurn(node.Value, section)
			if err != nil {
				return rows, err
			}
			id = a.String() + " -> " + b.String()
		} else {
			if err := node.Decode(&row.fields); err != nil {
				return rows, err
			}
			id = row.fields["name"]
			if section == "workers" {
				id = row.fields["from"] + "/" + row.fields["purpose"]
			}
		}
		if _, exists := rows.byID[id]; exists {
			return rows, topologyConflict(id)
		}
		rows.order = append(rows.order, id)
		rows.byID[id] = row
	}
	return rows, nil
}

func topologyConflict(id string) error {
	return fmt.Errorf("%s: %s", id, i18n.T("web.prompt.definition_changed"))
}

func mergeRows(base, edited, current topologyRows) ([]*yaml.Node, error) {
	merged := make(map[string]*yaml.Node)
	order := slices.Clone(current.order)
	for _, id := range current.order {
		old, was := base.byID[id]
		local, kept := edited.byID[id]
		now := current.byID[id]
		switch {
		case !was && kept && !maps.Equal(local.fields, now.fields):
			return nil, topologyConflict(id)
		case was && !kept:
			if !maps.Equal(old.fields, now.fields) {
				return nil, topologyConflict(id)
			}
			continue
		case was && kept:
			for key, value := range local.fields {
				if old.fields[key] == value || now.fields[key] == value {
					continue
				}
				if now.fields[key] != old.fields[key] {
					return nil, topologyConflict(id + "." + key)
				}
				putKey(now.node, key, value)
			}
		}
		merged[id] = now.node
	}
	for _, id := range edited.order {
		if _, exists := current.byID[id]; exists {
			continue
		}
		local := edited.byID[id]
		if old, was := base.byID[id]; !was {
			merged[id] = local.node
			order = append(order, id)
		} else if !maps.Equal(local.fields, old.fields) {
			return nil, topologyConflict(id)
		}
	}
	// Keep renamed and moved rows in place unless the source itself changed
	// the order. In that case keep its order and append run-only additions.
	if slices.Equal(base.order, current.order) {
		order = edited.order
	}
	var out []*yaml.Node
	for _, id := range order {
		if node := merged[id]; node != nil {
			out = append(out, node)
		}
	}
	return out, nil
}
