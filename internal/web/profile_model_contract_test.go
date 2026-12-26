package web

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/apicontract"
	"github.com/aq2bq/hergy/internal/settings/profileyaml"
	"go.yaml.in/yaml/v3"
)

func TestProfileModelFieldsRoundTripThroughWeb(t *testing.T) {
	examples := map[string]struct{ initial, edited any }{
		"model":  {"first-model", "second-model"},
		"effort": {"low", "high"},
		"fast":   {true, false},
	}
	var keys []string
	initial, edited, cleared := map[string]any{}, map[string]any{}, map[string]any{}
	var input strings.Builder
	input.WriteString("version: 1\nprofiles:\n  sample:\n    kind: codex\n")
	for _, key := range profileyaml.ProfileKeys() {
		if key == "kind" || key == "args" || key == "env" {
			continue
		}
		keys = append(keys, key)
		caseValues, ok := examples[key]
		if !ok {
			t.Fatalf("YAML profile field %q needs a Web round-trip example", key)
		}
		literal, err := json.Marshal(caseValues.initial)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&input, "    %s: %s\n", key, literal)
		initial[key], edited[key] = caseValues.initial, caseValues.edited
		if _, text := caseValues.initial.(string); text {
			cleared[key] = ""
		}
	}
	if len(examples) != len(keys) {
		t.Fatalf("Web examples cover %d fields, YAML defines %d", len(examples), len(keys))
	}
	checkProfileModelSchemas(t, keys)

	f := newFixture(t)
	path := filepath.Join(f.proj, ".hergy", "profiles.yaml")
	f.write(t, "profiles.yaml", input.String())
	server := f.server(t)
	checkProfileModelYAML(t, path, input.String(), keys, initial)
	checkProfileModelList(t, f, server, keys, initial)

	const target = "/api/profile/sample"
	for _, step := range []struct {
		name          string
		before, input map[string]any
		after         map[string]any
	}{
		{"edit including false", initial, edited, edited},
		{"clear using empty text and omitted boolean", edited, cleared, nil},
		{"save with all fields omitted", nil, nil, nil},
	} {
		t.Run(step.name, func(t *testing.T) {
			response, current := f.apiJSON(t, server, http.MethodGet, target+"?place=project", nil)
			if response.StatusCode != http.StatusOK {
				t.Fatalf("get profile = %d, %v", response.StatusCode, current)
			}
			draft := current["doc"].(map[string]any)
			checkProfileModelValues(t, "profile doc", draft, keys, step.before)
			for _, key := range keys {
				delete(draft, key)
			}
			maps.Copy(draft, step.input)
			response, saved := f.apiJSON(t, server, http.MethodPut, target, map[string]any{
				"place": p2Project, "original": "sample", "hash": current["hash"], "doc": draft,
			})
			if response.StatusCode != http.StatusOK {
				t.Fatalf("save profile = %d, %v", response.StatusCode, saved)
			}
			docs := saved["doc"].(map[string]any)["profiles"].([]any)
			if len(docs) != 1 {
				t.Fatalf("saved profile docs = %v", docs)
			}
			checkProfileModelValues(t, "saved doc", docs[0].(map[string]any), keys, step.after)
			checkProfileModelYAML(t, path, readFile(t, path), keys, step.after)
			checkProfileModelList(t, f, server, keys, step.after)
		})
	}
	for key := range cleared {
		t.Run("empty YAML "+key, func(t *testing.T) {
			text := "version: 1\nprofiles:\n  sample:\n    kind: codex\n    " + key + ": \"\"\n"
			if _, err := profileyaml.ParseProfiles(text, path); err == nil {
				t.Fatalf("empty %q in YAML was accepted", key)
			}
		})
	}
}

func checkProfileModelSchemas(t *testing.T, keys []string) {
	t.Helper()
	spec, err := apicontract.Spec()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ProfileDoc", "ProfileSummary", "ProfileDraft"} {
		props := spec.Components.Schemas[name].Value.Properties
		for _, key := range keys {
			if props[key] == nil {
				t.Errorf("%s does not declare YAML profile field %q", name, key)
			}
		}
	}
}

func checkProfileModelList(t *testing.T, f *fixture, server *Server, keys []string, want map[string]any) {
	t.Helper()
	response, list := f.apiJSON(t, server, http.MethodGet, "/api/profile", nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("list profiles = %d, %v", response.StatusCode, list)
	}
	for _, candidate := range list["items"].([]any) {
		item := candidate.(map[string]any)
		if item["name"] != "sample" {
			continue
		}
		place := item["places"].(map[string]any)[p2Project].(map[string]any)
		checkProfileModelValues(t, "list doc", place["doc"].(map[string]any), keys, want)
		checkProfileModelValues(t, "list summary", item["summary"].(map[string]any), keys, want)
		return
	}
	t.Fatal("profile list did not contain sample")
}

func checkProfileModelYAML(t *testing.T, path, text string, keys []string, want map[string]any) {
	t.Helper()
	readYAML := func(where, text string) {
		t.Helper()
		var file struct {
			Profiles map[string]map[string]any `yaml:"profiles"`
		}
		if err := yaml.Unmarshal([]byte(text), &file); err != nil {
			t.Fatal(err)
		}
		checkProfileModelValues(t, where, file.Profiles["sample"], keys, want)
	}
	readYAML("file YAML", text)
	profiles, err := profileyaml.ParseProfiles(text, path)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := profileyaml.EmitProfiles(profiles)
	if err != nil {
		t.Fatal(err)
	}
	readYAML("YAML from parsed domain values", encoded)
}

func checkProfileModelValues(t *testing.T, where string, got map[string]any, keys []string, want map[string]any) {
	t.Helper()
	for _, key := range keys {
		value, present := got[key]
		expected, wanted := want[key]
		if present != wanted || value != expected {
			t.Errorf("%s %s = %v (present %t), want %v (present %t)", where, key, value, present, expected, wanted)
		}
	}
}
