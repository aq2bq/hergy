package templateyaml

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestMergeTopologyChangesByIdentity(t *testing.T) {
	base := "description: old\nmembers:\n  - {name: a, role: first, profile: default}\n  - {name: b, role: next, profile: default}\nworkers:\n  - {from: a, purpose: report, profile: default}\nturns:\n  - human -> a\n  - a -> b\n"
	local := strings.NewReplacer("role: first", "role: lead", "purpose: report", "purpose: temporary", "  - a -> b\n", "").Replace(base)
	current := strings.NewReplacer("description: old", "description: shared", "a -> b", "a->b").Replace(base)
	current = strings.Replace(current, "profile: default", "profile: shared", 1)
	current = strings.Replace(current, "workers:\n", "workers:\n  - {from: b, purpose: another, profile: default}\n", 1)
	text, err := MergeTopology(base, local, current)
	if err != nil {
		t.Fatal(err)
	}
	var graph struct {
		Description string              `yaml:"description"`
		Members     []map[string]string `yaml:"members"`
		Workers     []map[string]string `yaml:"workers"`
		Turns       []string            `yaml:"turns"`
	}
	if err := yaml.Unmarshal([]byte(text), &graph); err != nil {
		t.Fatal(err)
	}
	if graph.Description != "shared" || graph.Members[0]["role"] != "lead" || graph.Members[0]["profile"] != "shared" ||
		len(graph.Workers) != 2 || graph.Workers[0]["purpose"] != "another" || graph.Workers[1]["purpose"] != "temporary" ||
		len(graph.Turns) != 1 || graph.Turns[0] != "human -> a" {
		t.Fatalf("merged: %s", text)
	}
	for _, changed := range []string{
		strings.Replace(base, "role: first", "role: other", 1),
		strings.Replace(base, "  - {name: a, role: first, profile: default}\n", "", 1),
		strings.Replace(base, "purpose: report, profile: default", "purpose: report, profile: new", 1),
	} {
		if _, err := MergeTopology(base, local, changed); err == nil {
			t.Fatalf("expected conflict with %s", changed)
		}
	}
}

func TestMergeTopologyPreservesRunOrderWhenSourceChangesDescription(t *testing.T) {
	base := "description: old\nmembers:\n  - {name: lead, role: first, profile: default}\n  - {name: b, role: next, profile: default}\n"
	edited := strings.Replace(base, "name: lead", "name: chief", 1)
	text, err := MergeTopology(base, edited, strings.Replace(base, "old", "new", 1))
	if err != nil || !strings.Contains(text, "name: chief") || strings.Index(text, "name: chief") > strings.Index(text, "name: b") {
		t.Fatalf("rename reordered members: %v\n%s", err, text)
	}
}
