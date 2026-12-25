package profileyaml

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/agentmodel"
	"github.com/aq2bq/hergy/internal/settings"
)

func TestModelSettingsPreserveLegacyInvocations(t *testing.T) {
	const path = "testdata/legacy-model-profiles.yaml"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := ParseProfiles(string(raw), path)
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
			for _, op := range []Op{
				SetModel(name, legacy.Settings.Model), SetEffort(name, legacy.Settings.Effort), SetFast(name, legacy.Settings.Fast),
				SetArgs(name, legacy.Args), SetEnvInOrder(name, orderedTestEnv(legacy.Env)),
			} {
				edited, err = EditYAML(edited, path, op)
				if err != nil {
					t.Fatal(err)
				}
			}
			parsed, err := ParseProfiles(string(edited), path)
			if err != nil {
				t.Fatal(err)
			}
			after := parsed[name]
			args, env, err := driver.ExpandProfileSettings(after.ModelSettings, after.Args, after.Env, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(args, before.Args) || !maps.Equal(env, before.Env) {
				t.Errorf("args: %q -> %q\nenv: %q -> %q", before.Args, args, before.Env, env)
			}
		})
	}
}

func TestModelSettingsYAMLBooleansAndComments(t *testing.T) {
	raw := []byte("version: 1\r\nprofiles:\r\n  p:\r\n    kind: claude\r\n    fast: true # keep\r\n")
	edited, err := EditYAML(raw, "profiles.yaml", SetFast("p", agentmodel.FastOff))
	if err != nil {
		t.Fatal(err)
	}
	if string(edited) != strings.Replace(string(raw), "true", "false", 1) {
		t.Fatalf("edit did not preserve the source: %q", edited)
	}
	profiles, err := ParseProfiles(string(edited), "profiles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if profiles["p"].ModelSettings.Fast != agentmodel.FastOff {
		t.Fatalf("fast did not decode as off: %+v", profiles["p"])
	}
	emitted, err := EmitProfiles(profiles)
	if err != nil || !strings.Contains(emitted, "fast: false") {
		t.Fatalf("emit = %q (%v)", emitted, err)
	}
}

func orderedTestEnv(env map[string]string) []settings.EnvPair {
	var out []settings.EnvPair
	for _, key := range slices.Sorted(maps.Keys(env)) {
		out = append(out, settings.EnvPair{Key: key, Value: env[key]})
	}
	return out
}
