package profilecheck

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/profileyaml"
)

// TestReadAllCollectsEveryProblemAndItsLine: one pass reads the entries in the
// file's order and gathers every problem with the line it stands on, rather
// than stopping at the first (r-c683).
func TestMain(m *testing.M) {
	if err := i18n.Init(); err != nil {
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestProfileKindMustBeAStringForLaunchAndEditor(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		accept     bool
	}{
		{name: "boolean kind", kind: "true"},
		{name: "numeric kind", kind: "123"},
		{name: "binary kind", kind: "!!binary Y29kZXg="},
		{name: "quoted custom kind", kind: `"true"`, accept: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const path = "profiles.yaml"
			text := "version: 1\nprofiles:\n  sample:\n    kind: " + tc.kind + "\n"
			_, problems := ReadAll(text, path, nil)
			if hasError(problems) == tc.accept {
				t.Errorf("editor diagnostics = %+v, accept = %t", problems, tc.accept)
			}
			profiles, err := profileyaml.ParseProfiles(text, path)
			if (err == nil) != tc.accept {
				t.Fatalf("launch reader parsed kind %q with error %v, accept = %t", profiles["sample"].Kind, err, tc.accept)
			}
			if tc.accept && profiles["sample"].Kind != "true" {
				t.Fatalf("launch kind = %q, want true", profiles["sample"].Kind)
			}
		})
	}
}

func TestProfileReadersKeepYAMLCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, doc    string
		args         []string
		env          map[string]string
		model        agentmodel.Settings
		editorAccept bool
	}{
		{
			name:         "kind alias",
			doc:          "version: 1\nprofiles:\n  base: {kind: &cli codex}\n  sample: {kind: *cli}\n",
			editorAccept: true,
		},
		{
			name: "args list alias",
			doc:  "version: 1\nprofiles:\n  base: {kind: codex, args: &argv [--help]}\n  sample: {kind: codex, args: *argv}\n",
			args: []string{"--help"},
		},
		{
			name: "binary arg",
			doc:  "version: 1\nprofiles:\n  sample: {kind: codex, args: [!!binary LS12]}\n",
			args: []string{"--v"},
		},
		{
			name: "env merge",
			doc:  "version: 1\nprofiles:\n  base: {kind: codex, env: &env {MODE: test}}\n  sample: {kind: codex, env: {<<: *env, COLOR: blue}}\n",
			env:  map[string]string{"MODE": "test", "COLOR": "blue"},
		},
		{
			name:  "profile merge",
			doc:   "version: 1\nprofiles:\n  base: &base {kind: codex, args: [--help], model: demo}\n  sample: {<<: *base}\n",
			args:  []string{"--help"},
			model: agentmodel.Settings{Model: "demo"},
		},
		{
			name:         "fractional version",
			doc:          "version: 1.0\nprofiles:\n  sample: {kind: codex}\n",
			editorAccept: true,
		},
		{
			name:         "model field aliases",
			doc:          "version: 1\nprofiles:\n  base: {kind: codex, model: &model demo, effort: &effort medium, fast: &fast false}\n  sample: {kind: codex, model: *model, effort: *effort, fast: *fast}\n",
			model:        agentmodel.Settings{Model: "demo", Effort: "medium", Fast: agentmodel.FastOff},
			editorAccept: true,
		},
		{
			name:         "binary model",
			doc:          "version: 1\nprofiles:\n  sample: {kind: codex, model: !!binary ZGVtbw==}\n",
			model:        agentmodel.Settings{Model: "demo"},
			editorAccept: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const path = "profiles.yaml"
			profiles, err := profileyaml.ParseProfiles(tc.doc, path)
			if err != nil {
				t.Fatal(err)
			}
			profile := profiles["sample"]
			if profile.Kind != "codex" || !slices.Equal(profile.Args, tc.args) || !maps.Equal(profile.Env, tc.env) || profile.ModelSettings != tc.model {
				t.Fatalf("launch profile = %+v", profile)
			}
			entries, problems := ReadAll(tc.doc, path, agentcli.ProfileRules{})
			if hasError(problems) == tc.editorAccept {
				t.Fatalf("editor diagnostics = %+v, accept = %t", problems, tc.editorAccept)
			}
			if tc.editorAccept {
				entry := entries[len(entries)-1]
				if entry.Name != "sample" || entry.Kind != profile.Kind || entry.ModelSettings != profile.ModelSettings {
					t.Fatalf("editor entry = %+v, launch profile = %+v", entry, profile)
				}
			}
		})
	}
}

func TestReadAllCollectsEveryProblemAndItsLine(t *testing.T) {
	text := "version: 1\n" +
		"# 手で書いたファイル\n" +
		"profiles:\n" +
		"  codex:\n" +
		"    kind: codex\n" +
		"  Bad Name:\n" +
		"    kind: \"\"\n" +
		"    args: [1, --ok]\n" +
		"    env:\n" +
		"      A: one\n" +
		"      A: two\n" +
		"      B: 3\n"
	entries, problems := ReadAll(text, "profiles.yaml", agentcli.ProfileRules{})
	if len(entries) != 2 {
		t.Fatalf("the file reads as %d entries, want 2", len(entries))
	}
	if entries[0].Name != "codex" || entries[0].Line != 4 {
		t.Errorf("the first entry is %q on line %d", entries[0].Name, entries[0].Line)
	}
	if !slices.Equal(entries[1].Args, []string{"", "--ok"}) || entries[1].Env[0].Key != "A" {
		t.Errorf("the second entry reads as %+v", entries[1])
	}
	want := []struct {
		text string
		line int
	}{
		{i18n.Tf("error.profile_name_pattern", "profiles.Bad Name"), 6},
		{i18n.Tf("error.not_plain_kind", "profiles.Bad Name.kind"), 7},
		{i18n.Tf("error.arg_not_string", "profiles.Bad Name.args", 0), 8},
		{i18n.Tf("error.env_key_twice", "profiles.Bad Name", "A"), 11},
		{i18n.Tf("error.env_not_string", "profiles.Bad Name.env", "B"), 12},
		{i18n.Tf("validate.profile_named_after_kind", "codex"), 4},
	}
	for _, one := range want {
		found := false
		for _, problem := range problems {
			if problem.Text == one.text && problem.Line == one.line {
				found = true
			}
		}
		if !found {
			t.Errorf("no %q on line %d: %+v", one.text, one.line, problems)
		}
	}
	var warnings int
	for _, problem := range problems {
		if problem.Sev == settings.Warning {
			warnings++
		}
	}
	if warnings != 1 {
		t.Errorf("the file has %d warnings, want the one name that is its kind", warnings)
	}
}

// TestWarnsAboutAProfileThatWritesGYActor: hergy sets GY_ACTOR in every pane it
// makes, so a profile's own value never reaches the agent. The file still reads,
// so it is a warning, on the env key's field (r-1c42).
func TestWarnsAboutAProfileThatWritesGYActor(t *testing.T) {
	text := "version: 1\n" +
		"profiles:\n" +
		"  dev:\n" +
		"    kind: claude\n" +
		"    env:\n" +
		"      GY_ACTOR: builder\n" +
		"      FOO: bar\n"
	_, problems := ReadAll(text, "profiles.yaml", agentcli.ProfileRules{})
	want := i18n.Tf("validate.profile_env_actor", "dev")
	found := 0
	for _, problem := range problems {
		if problem.Text != want {
			continue
		}
		found++
		if problem.Sev != settings.Warning {
			t.Errorf("the GY_ACTOR problem is %v, want a warning", problem.Sev)
		}
		if problem.Field != "env.0.key" {
			t.Errorf("the GY_ACTOR problem is on field %q, want env.0.key", problem.Field)
		}
	}
	if found != 1 {
		t.Fatalf("the file has %d GY_ACTOR warnings, want 1: %+v", found, problems)
	}
	if hasError(problems) {
		t.Errorf("a warning stops the file: %+v", problems)
	}
	draft := settings.ProfileDraft{Name: "dev", Kind: "claude", Env: []settings.EnvPair{{Key: "GY_ACTOR", Value: "builder"}}}
	if got := CheckDraft(draft, nil, "", agentcli.ProfileRules{}); len(got) != 1 || got[0].Text != want || got[0].Sev != settings.Warning {
		t.Errorf("CheckDraft on a draft that writes GY_ACTOR = %+v, want one warning %q", got, want)
	}
}

// TestReadAllNamesTheFileProblems: a file that does not read at all says why,
// on the line the reading stopped.
func TestReadAllNamesTheFileProblems(t *testing.T) {
	for _, test := range []struct{ text, want string }{
		{"", i18n.Tf("error.file_empty", "profiles.yaml", "profiles.yaml")},
		{"profiles:\n  a:\n    kind: claude\n", i18n.Tf("error.version_missing", "profiles.yaml", "profiles.yaml")},
		{"version: 2\nprofiles:\n", i18n.Tf("error.version_wrong", "profiles.yaml", 2, "profiles.yaml")},
		{"version: 1\nprofiles:\n  a:\n    kind: claude\n    colour: red\n", "colour not found"},
	} {
		entries, problems := ReadAll(test.text, "profiles.yaml", agentcli.ProfileRules{})
		if len(entries) != 0 && !strings.Contains(test.want, "colour") {
			t.Errorf("%q read as %d entries", test.text, len(entries))
		}
		if len(problems) == 0 || !strings.Contains(problems[0].Text, test.want) {
			t.Errorf("%q reads as %+v, want %q", test.text, problems, test.want)
		}
	}
}

// TestCheckDraftSaysTheScreensSentences: a draft is checked with the same
// sentences the file's own reading uses, including the new one for a variable
// written twice.
func TestCheckDraftSaysTheScreensSentences(t *testing.T) {
	saved := []Entry{{Name: "coder", Kind: "claude"}}
	problems := CheckDraft(settings.ProfileDraft{
		Name: "planner", Kind: "codex",
		Env: []settings.EnvPair{{Key: "A", Value: "1"}, {Key: "A", Value: "2"}},
	}, saved, "", agentcli.ProfileRules{})
	want := map[string]bool{i18n.Tf("error.env_key_twice", "profiles.planner", "A"): false}
	for _, problem := range problems {
		if problem.Field == "env.1.key" && problem.Text == i18n.Tf("error.env_key_twice", "profiles.planner", "A") {
			want[i18n.Tf("error.env_key_twice", "profiles.planner", "A")] = true
		}
	}
	if !want[i18n.Tf("error.env_key_twice", "profiles.planner", "A")] {
		t.Errorf("the twice-written variable is not named: %+v", problems)
	}
	if got := CheckDraft(settings.ProfileDraft{Name: "coder", Kind: "claude"}, saved, "coder", agentcli.ProfileRules{}); len(got) != 0 {
		t.Errorf("a draft that only keeps its name is refused: %+v", got)
	}
}

// TestRenameKeepsEveryOtherLine: a rename writes the key's own line, and the
// comment above it, the profile under it and the next profile stay as they
// were.
func TestRenameKeepsEveryOtherLine(t *testing.T) {
	text := "version: 1\nprofiles:\n  # 計画\n  planner:\n    kind: claude\n    args: [--x]  # 重い\n  coder:\n    kind: codex\n"
	out, err := profileyaml.EditYAML([]byte(text), "profiles.yaml", profileyaml.RenameEdit{Name: "planner", NewName: "plan"})
	if err != nil {
		t.Fatalf("the rename was refused: %v", err)
	}
	want := strings.Replace(text, "  planner:", "  plan:", 1)
	if string(out) != want {
		t.Errorf("the rename wrote:\n%s\nwant:\n%s", out, want)
	}
	if _, err := profileyaml.EditYAML([]byte(text), "profiles.yaml", profileyaml.RenameEdit{Name: "coder", NewName: "planner"}); err == nil {
		t.Errorf("a rename onto a name that is there was allowed")
	}
	if _, err := profileyaml.EditYAML([]byte(text), "profiles.yaml", profileyaml.RenameEdit{Name: "nosuch", NewName: "x"}); err == nil {
		t.Errorf("a rename of a profile that is not there was allowed")
	}
}

type fixtureModelRules struct{}

func (fixtureModelRules) Problems(_ string, _ agentmodel.Settings, _ []string, _ map[string]string) []agentmodel.Problem {
	return []agentmodel.Problem{{Field: "model", Key: "profile.model-duplicate", Args: []any{"model"}}}
}
func (fixtureModelRules) Expand(_ string, _ agentmodel.Settings, args []string, env map[string]string) ([]string, map[string]string, error) {
	return args, env, nil
}

func TestModelConflictHasTheSameProblemInFileAndDraft(t *testing.T) {
	text := `version: 1
profiles:
  demo:
    kind: codex
    model: new
    args: [--model, old]
`
	entries, fromFile := ReadAll(text, "profiles.yaml", fixtureModelRules{})
	if len(entries) != 1 || len(fromFile) != 1 || fromFile[0].Field != "model" || fromFile[0].Line != 5 {
		t.Fatalf("file problems = %+v", fromFile)
	}
	entry := entries[0]
	fromDraft := CheckDraft(settings.ProfileDraft{
		Name: entry.Name, Kind: entry.Kind, Args: entry.Args, ModelSettings: entry.ModelSettings,
	}, entries, entry.Name, fixtureModelRules{})
	if len(fromDraft) != 1 || fromDraft[0].Text != fromFile[0].Text || fromDraft[0].Field != fromFile[0].Field {
		t.Fatalf("draft problems = %+v, want %+v", fromDraft, fromFile)
	}
}

// hasError reports whether any problem stops the file.
func hasError(problems []settings.Problem) bool {
	for _, problem := range problems {
		if problem.Sev == settings.Error {
			return true
		}
	}
	return false
}
