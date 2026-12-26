package profilecheck

import (
	"maps"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/profileyaml"
)

func TestEditorRejectsUneditableProfileArgsAndEnv(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		args       []string
		env        map[string]string
		field      string
		line       int
	}{
		{
			name: "aliased environment key",
			body: "  base: {kind: codex, env: {&LABEL ACTUAL: foo}}\n  sample: {kind: codex, env: {*LABEL : bar}}\n",
			env:  map[string]string{"ACTUAL": "bar"}, field: "env.0.key", line: 4,
		},
		{
			name: "binary environment key",
			body: "  sample: {kind: codex, env: {!!binary QUJD: foo}}\n",
			env:  map[string]string{"ABC": "foo"}, field: "env.0.key", line: 3,
		},
		{
			name:  "null environment key",
			body:  "  sample: {kind: codex, env: {null: foo}}\n",
			field: "env.0.key", line: 3,
		},
		{
			name: "null-tagged args sequence",
			body: "  sample: {kind: codex, args: !!null [--help]}\n",
			args: []string{"--help"}, field: "args.0", line: 3,
		},
		{
			name: "null-tagged environment mapping",
			body: "  sample: {kind: codex, env: !!null {VAR: foo}}\n",
			env:  map[string]string{"VAR": "foo"}, field: "env.0.key", line: 3,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const path = "profiles.yaml"
			text := "version: 1\nprofiles:\n" + tc.body
			profiles, err := profileyaml.ParseProfiles(text, path)
			if err != nil {
				t.Fatal(err)
			}
			launch := profiles["sample"]
			if !slices.Equal(launch.Args, tc.args) || !maps.Equal(launch.Env, tc.env) {
				t.Fatalf("launch args=%q env=%v, want args=%q env=%v", launch.Args, launch.Env, tc.args, tc.env)
			}

			part := "env"
			if tc.field == "args.0" {
				part = "args"
			}
			want := i18n.Tf("error.edit_shape", path, part)
			edit := profileyaml.KindEdit{Name: "sample", Kind: "claude"}
			if _, err := profileyaml.EditYAML([]byte(text), path, edit); err == nil || err.Error() != want {
				t.Errorf("structured edit error = %v, want %q", err, want)
			}
			entries, problems := ReadAll(text, path, nil)
			if !slices.ContainsFunc(problems, func(p settings.Problem) bool {
				return p.Sev == settings.Error && p.Field == tc.field && p.Line == tc.line && p.Text == want
			}) {
				t.Errorf("editor entries = %+v, problems = %+v, want %s on line %d", entries, problems, tc.field, tc.line)
			}
		})
	}
}

func TestProfileEditorUsesLaunchValuesAndVersion(t *testing.T) {
	const path = "profiles.yaml"
	const profilesText = "\nprofiles:\n  sample:\n    kind: codex\n    args: [--help, '123']\n    env: {Z: last, \"null\": present, A: first}\n"
	for _, version := range []string{"1", "1.0", "0x1"} {
		t.Run(version, func(t *testing.T) {
			text := "version: " + version + profilesText
			profiles, err := profileyaml.ParseProfiles(text, path)
			if err != nil {
				t.Fatal(err)
			}
			entries, problems := ReadAll(text, path, nil)
			if hasError(problems) || len(entries) != 1 {
				t.Fatalf("editor entries = %+v, problems = %+v", entries, problems)
			}
			launch, entry := profiles["sample"], entries[0]
			if !slices.Equal(launch.Args, entry.Args) || !maps.Equal(launch.Env, envMap(entry.Env)) {
				t.Errorf("editor args=%q env=%v, launch args=%q env=%v", entry.Args, entry.Env, launch.Args, launch.Env)
			}
			if want := []settings.EnvPair{{Key: "Z", Value: "last"}, {Key: "null", Value: "present"}, {Key: "A", Value: "first"}}; !slices.Equal(entry.Env, want) {
				t.Errorf("editor env = %v, want %v in source order", entry.Env, want)
			}
		})
	}

	text := "version: \"1\"" + profilesText
	_, launchErr := profileyaml.ParseProfiles(text, path)
	if launchErr == nil {
		t.Fatal("launch accepted a string version")
	}
	entries, problems := ReadAll(text, path, nil)
	if len(entries) != 0 || len(problems) != 1 || problems[0].Sev != settings.Error || problems[0].Line != 1 || problems[0].Text != launchErr.Error() {
		t.Errorf("editor entries = %+v, problems = %+v, want launch error %q on line 1", entries, problems, launchErr)
	}
	edit := profileyaml.KindEdit{Name: "sample", Kind: "claude"}
	if _, err := profileyaml.EditYAML([]byte(text), path, edit); err == nil || err.Error() != launchErr.Error() {
		t.Errorf("structured edit error = %v, want launch error %q", err, launchErr)
	}
}
