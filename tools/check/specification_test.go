package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSpecificationListsDriverConstraints(t *testing.T) {
	doc, err := projectSpecification("../..")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		kind  string
		terms []string
	}{
		{"claude", []string{"--settings", "fastMode"}},
		{"codex", []string{"service_tier", "features.fast_mode"}},
		{"opencode", []string{"provider/model", "#variant", "OPENCODE_CONFIG_CONTENT"}},
		{"agy", []string{"effort", "suffix"}},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			prefix := "| " + tableCode(tc.kind) + " |"
			for line := range strings.SplitSeq(string(doc), "\n") {
				if !strings.HasPrefix(line, prefix) {
					continue
				}
				for _, term := range tc.terms {
					if !strings.Contains(line, term) {
						t.Errorf("driver row has no %q: %s", term, line)
					}
				}
				return
			}
			t.Fatalf("no row for %s", tc.kind)
		})
	}
}

func TestSpecificationStatesMatchGoDeclarations(t *testing.T) {
	const root = "../.."
	raw, err := os.ReadFile(filepath.Join(root, specificationPath))
	if err != nil {
		t.Fatal(err)
	}
	documented := documentedSpecStates(string(raw))
	for _, source := range stateSources {
		t.Run(source.group, func(t *testing.T) {
			decls, err := stateDeclarations(root, source)
			if err != nil {
				t.Fatal(err)
			}
			values, err := readStateValues(decls, source)
			if err != nil {
				t.Fatal(err)
			}
			var declared []string
			for _, value := range values {
				declared = append(declared, value.name)
			}
			if got := documented[source.group]; !slices.Equal(got, declared) {
				t.Errorf("%s: documented %v, Go declares %v", source.path, got, declared)
			}
			delete(documented, source.group)
		})
	}
	if len(documented) > 0 {
		t.Errorf("state tables without Go declarations: %v", slices.Sorted(maps.Keys(documented)))
	}
}

func documentedSpecStates(doc string) map[string][]string {
	states := map[string][]string{}
	var group string
	inTable := false
	for line := range strings.SplitSeq(doc, "\n") {
		if heading, ok := strings.CutPrefix(line, "#### "); ok {
			group = heading
			inTable = false
		}
		if line == "| State | Meaning |" {
			inTable = true
			continue
		}
		if !strings.HasPrefix(line, "|") {
			inTable = false
		}
		if inTable {
			if name, ok := strings.CutPrefix(line, "| `"); ok {
				state, _, _ := strings.Cut(name, "` |")
				states[group] = append(states[group], state)
			}
		}
	}
	return states
}

func TestSpecificationStateChangeMakesGeneratedDocumentStale(t *testing.T) {
	r := &runner{root: t.TempDir(), write: true}
	copySpecificationSources(t, r.root)
	before, err := projectSpecification(r.root)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.wordsOutput(specificationPath, before); err != nil {
		t.Fatal(err)
	}
	source := "internal/staffing/plan.go"
	p := filepath.Join(r.root, source)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, "\nconst ExtraAction = Reprompt + 1 // Deliberate fixture state.\n"...)
	writeTree(t, r.root, source, string(raw))

	after, err := projectSpecification(r.root)
	if err != nil {
		t.Fatal(err)
	}
	r.write = false
	if err := r.wordsOutput(specificationPath, after); err == nil || !strings.Contains(err.Error(), specificationPath) {
		t.Fatalf("state change should invalidate %s, got %v", specificationPath, err)
	}
	if states := documentedSpecStates(string(after)); !slices.Contains(states["Action"], "ExtraAction") {
		t.Fatalf("projected Action states %v do not include ExtraAction", states["Action"])
	}
}

func copySpecificationSources(t *testing.T, to string) {
	t.Helper()
	for _, source := range stateSources {
		copySpecificationSource(t, to, source.path)
	}
	for _, note := range specificationNotes {
		copySpecificationSource(t, to, note.path)
	}
}

func copySpecificationSource(t *testing.T, to, path string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("../..", path))
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, to, path, string(raw))
}
