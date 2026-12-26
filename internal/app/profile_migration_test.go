package app_test

import (
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/profileyaml"
)

func TestModelSettingsPreserveLegacyInvocations(t *testing.T) {
	const path = "../settings/profileyaml/testdata/legacy-model-profiles.yaml"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := profileyaml.ParseProfiles(string(raw), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 12 {
		t.Fatalf("got %d profiles, want 12", len(profiles))
	}
	for _, name := range slices.Sorted(maps.Keys(profiles)) {
		t.Run(name, func(t *testing.T) {
			before := profiles[name]
			driver := agentcli.Lookup(agentkind.FromProfile(before.Kind))
			legacy := driver.ReadProfileSettings(before.Args, before.Env)
			if name != "fixture-l" && legacy.Settings.Model == "" {
				t.Fatal("the model was not moved into settings")
			}
			edited := raw
			for _, op := range []profileyaml.Op{
				profileyaml.SetModel(name, legacy.Settings.Model), profileyaml.SetEffort(name, legacy.Settings.Effort), profileyaml.SetFast(name, legacy.Settings.Fast),
				profileyaml.ArgsEdit{Name: name, Args: legacy.Args}, profileyaml.EnvEdit{Name: name, Pairs: orderedTestEnv(legacy.Env)},
			} {
				edited, err = profileyaml.EditYAML(edited, path, op)
				if err != nil {
					t.Fatal(err)
				}
			}
			parsed, err := profileyaml.ParseProfiles(string(edited), path)
			if err != nil {
				t.Fatal(err)
			}
			after := parsed[name]
			args, env, err := driver.ExpandProfileSettings(after.ModelSettings, after.Args, after.Env)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(args, before.Args) || !maps.Equal(env, before.Env) {
				t.Errorf("args: %q -> %q\nenv: %q -> %q", before.Args, args, before.Env, env)
			}
		})
	}
}

func orderedTestEnv(env map[string]string) []settings.EnvPair {
	var out []settings.EnvPair
	for _, key := range slices.Sorted(maps.Keys(env)) {
		out = append(out, settings.EnvPair{Key: key, Value: env[key]})
	}
	return out
}
