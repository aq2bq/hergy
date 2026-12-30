package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/app"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/options"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/source"
)

// fixture is one temporary project with a global config directory outside the
// home directory, so paths inside the project go relative and paths under the
// config directory stay absolute.
type fixture struct {
	proj  string
	cfg   string
	state string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{proj: filepath.Join(root, "proj"), cfg: filepath.Join(root, "cfg")}
	f.state = filepath.Join(root, "state")
	for _, dir := range []string{f.proj, f.cfg} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "-C", f.proj, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	t.Chdir(f.proj)
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "rex"), []byte("#!/bin/sh\nprintf '%s\\n' '{\"sessions\":[]}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_BIN_DIR", bin)
	t.Setenv("REX_SERVER", "unix://"+filepath.Join(root, "rex.sock"))
	t.Setenv("REX_BLOCK", "")
	t.Setenv("XDG_CONFIG_HOME", f.cfg)

	t.Setenv("XDG_STATE_HOME", f.state)
	t.Setenv("HOME", filepath.Join(root, "home"))

	t.Setenv("HERGY_GY", filepath.Join(f.cfg, "no-gy"))

	t.Setenv("CODEX_HOME", "")
	return f
}

// readFile returns a file's contents, failing the test when it is missing.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// writeFile writes a file, creating its directories.
func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// run invokes one command line and returns what a person would see.
func run(argv ...string) (stdout, stderr string, code int) {
	var out, errBuf bytes.Buffer
	code = Run(argv, &out, &errBuf)
	return out.String(), errBuf.String(), code
}

// mustRun runs a command that is expected to succeed.
func mustRun(t *testing.T, argv ...string) string {
	t.Helper()
	stdout, stderr, code := run(argv...)
	if code != 0 {
		t.Fatalf("%v: exit %d\nstderr:\n%s", argv, code, stderr)
	}
	return stdout
}
func wantLines(t *testing.T, got string, want ...string) {
	t.Helper()
	wantText := strings.Join(want, "\n") + "\n"
	if got != wantText {
		t.Fatalf("output differs\n got:\n%s\nwant:\n%s", got, wantText)
	}
}
func TestNewShape(t *testing.T) {
	f := newFixture(t)
	got := mustRun(t, "new", "demo")
	wantLines(t, got,
		"team template: demo",
		"dir: .hergy/teams/demo",
		"file: .hergy/teams/demo/team.yaml",
		"file: .hergy/teams/demo/agreement.md",
		"role document: .hergy/roles/lead.md",
		"role document: .hergy/roles/builder.md",
		"profile: claude-default",
		"file: .hergy/profiles.yaml",
		"config: "+filepath.Join(f.cfg, "hergy", "config.yaml"),
		"next: up demo --dry",
	)
}

// TestNewUpDryPassesWithNoRoleAnywhere: with neither place holding a role or a
// profile, hergy new writes the starter ones, and the template it wrote runs
// through up --dry as it is (ac-b0ca, r-54b8).
func TestNewUpDryPassesWithNoRoleAnywhere(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	if got := mustRun(t, "up", "demo", "--dry"); !strings.HasSuffix(got, "next: up demo\n") {
		t.Fatalf("up --dry of the template new wrote does not end with its next step:\n%s", got)
	}
}

// TestNewLeavesTheRolesAndProfilesAlreadyThere: a role document or a profile
// either place already holds is chosen from, not written again into the place
// the template goes to: hergy new says which roles and profiles to write in
// team.yaml, and the next step is validate (r-54b8, d-86b1).
func TestNewLeavesTheRolesAndProfilesAlreadyThere(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.cfg, "hergy", "roles", "analyst.md"), "version: 1\nsections: []\n")
	writeFile(t, filepath.Join(f.cfg, "hergy", "profiles.yaml"), "version: 1\nprofiles:\n  coder:\n    kind: claude\n")
	got := mustRun(t, "new", "demo")
	for _, line := range []string{
		"note: " + i18n.Tf("new.roles_missing", "lead, builder", "analyst"),
		"note: " + i18n.Tf("new.profile_missing", "claude-default", "coder"),
		"next: validate",
	} {
		if !strings.Contains(got, line+"\n") {
			t.Errorf("new does not say %q:\n%s", line, got)
		}
	}
	if strings.Contains(got, "role document:") || strings.Contains(got, "profile: claude-default") {
		t.Errorf("new reports role documents or the starter profile it did not write:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(f.proj, ".hergy", "roles", "lead.md")); !os.IsNotExist(err) {
		t.Errorf("new wrote the project's lead.yaml over the global role: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.proj, ".hergy", "profiles.yaml")); !os.IsNotExist(err) {
		t.Errorf("new wrote the project's profiles.yaml: %v", err)
	}
	if strings.Contains(got, "next: up demo --dry") {
		t.Errorf("new names up --dry although the members' roles and profile are not resolved:\n%s", got)
	}
}

// TestNewCreatesTheGlobalConfigWhenMissing: a first new writes the global
// config.yaml (and the hergy/ directory) with version: 1 and the run's language,
// and reports the file as one more output line.
func TestNewCreatesTheGlobalConfigWhenMissing(t *testing.T) {
	f := newFixture(t)
	got := mustRun(t, "new", "demo")
	path := filepath.Join(f.cfg, "hergy", "config.yaml")
	wantLines(t, readFile(t, path), "version: 1", "lang: en")
	if !strings.Contains(got, "config: "+path+"\n") {
		t.Fatalf("new does not report the config.yaml it made:\n%s", got)
	}
}

// TestNewConfigLanguageFollowsTheRun: --lang decides the lang the created
// config.yaml names; without --lang the default, en, is used.
func TestNewConfigLanguageFollowsTheRun(t *testing.T) {
	t.Run("--lang ja", func(t *testing.T) {
		f := newFixture(t)
		mustRun(t, "new", "demo", "--lang", "ja")
		wantLines(t, readFile(t, filepath.Join(f.cfg, "hergy", "config.yaml")), "version: 1", "lang: ja")
	})
	t.Run("no --lang", func(t *testing.T) {
		f := newFixture(t)
		mustRun(t, "new", "demo")
		wantLines(t, readFile(t, filepath.Join(f.cfg, "hergy", "config.yaml")), "version: 1", "lang: en")
	})
}

// TestNewLeavesAnExistingConfigAlone: when config.yaml is already there, new
// neither rewrites it nor reports it, whatever --lang says.
func TestNewLeavesAnExistingConfigAlone(t *testing.T) {
	f := newFixture(t)
	path := filepath.Join(f.cfg, "hergy", "config.yaml")
	writeFile(t, path, "version: 1\nlang: ja\n")
	got := mustRun(t, "new", "demo", "--lang", "en")
	if after := readFile(t, path); after != "version: 1\nlang: ja\n" {
		t.Fatalf("new rewrote an existing config.yaml:\n%s", after)
	}
	if strings.Contains(got, "config:") {
		t.Fatalf("new reports a config.yaml it did not make:\n%s", got)
	}
}

// TestLsReadsInEnglishAfterJapaneseNew: ls reads in English
// even when new chose Japanese for the starter files.
func TestLsReadsInEnglishAfterJapaneseNew(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo", "--lang", "ja")
	got := mustRun(t, "ls")
	if !strings.Contains(got, "team template: demo\n") {
		t.Fatalf("ls after a Japanese new must read in English:\n%s", got)
	}
	if !strings.Contains(got, "  path: .hergy/teams/demo/team.yaml\n") {
		t.Fatalf("ls after a Japanese new must read in English:\n%s", got)
	}
}

// TestValidateAcceptsTheCreatedConfig: the config.yaml new writes is one
// validate reads without complaint.
func TestValidateAcceptsTheCreatedConfig(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	path := filepath.Join(f.cfg, "hergy", "config.yaml")
	got := mustRun(t, "validate")
	if !strings.Contains(got, "file: "+path+"\n  result: ok\n") {
		t.Fatalf("validate does not accept the created config.yaml:\n%s", got)
	}
	if !strings.Contains(got, "problems: 0\n") {
		t.Fatalf("validate found a problem in the created config.yaml:\n%s", got)
	}
}

// TestNewWritesTheProfileTheStarterTeamNames: the starter team's members name a
// profile, so new writes that profile into the layer's profiles.yaml when the
// layer cannot already resolve it (I7). The name says what it picks rather than
// the kind it runs, so validate's name warning has nothing to say about it.
func TestNewWritesTheProfileTheStarterTeamNames(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	wantLines(t, readFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml")),
		"version: 1", "profiles:", "  claude-default:", "    kind: claude")
	if got := readFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")); !strings.Contains(got, "profile: claude-default") {
		t.Errorf("the starter team.yaml does not name the profile:\n%s", got)
	}
	if got := mustRun(t, "validate"); !strings.Contains(got, "problems: 0\n") {
		t.Fatalf("validate found a problem in the template new wrote:\n%s", got)
	}
}

// TestNewKeepsAnExistingProfile: a layer that already resolves the name keeps its
// own profiles.yaml as it is, so a starter team is not a reason to write over a
// file that holds more than the starter profile.
func TestNewKeepsAnExistingProfile(t *testing.T) {
	f := newFixture(t)
	path := filepath.Join(f.proj, ".hergy", "profiles.yaml")
	writeFile(t, path, "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    args: [--model, opus]\n")
	mustRun(t, "new", "demo")
	if got := readFile(t, path); !strings.Contains(got, "--model") {
		t.Errorf("new rewrote a profiles.yaml that already names the profile:\n%s", got)
	}
}

// TestValidateWarnsAboutAProfileNamedAfterItsKind: a profile named after its
// kind looks like a choice of kind, where it is a choice of what the engine runs
// (I7), so validate says so under the file that holds the profile (d-a477). It
// is a warning: validate still finds no problem.
func TestValidateWarnsAboutAProfileNamedAfterItsKind(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n  claude:\n    kind: claude\n")
	got := mustRun(t, "validate")
	warning := "  warning: " + i18n.Tf("validate.profile_named_after_kind", "claude") + "\n"
	if want := "file: .hergy/profiles.yaml\n  result: ok\n" + warning; !strings.Contains(got, want) {
		t.Fatalf("validate does not warn under the profiles.yaml:\n%s", got)
	}
	if strings.Contains(got, i18n.Tf("validate.profile_named_after_kind", "claude-default")) {
		t.Errorf("validate warns about a name that is not its kind:\n%s", got)
	}
	if !strings.Contains(got, "problems: 0\n") {
		t.Errorf("the warning moved the exit code:\n%s", got)
	}
}

// TestValidateWarnsAboutThePlacesHergyNoLongerReads: 段 4 moved a team's
// agreement to agreement.md and a role document to the layer's roles/. A file
// left in one of the old places is not read, so validate names it and where it
// goes now, once per file, and moves no exit code (spec/32 D1). Each of the old
// places is tried on its own, so a fix that forgets one is still a warning here.
func TestValidateWarnsAboutThePlacesHergyNoLongerReads(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		args  []any
		write func(t *testing.T, f *fixture)
	}{
		{
			name: "a protocol.yaml that was not renamed",
			key:  "validate.old_team_agreement",
			args: []any{".hergy/teams/demo/protocol.yaml", ".hergy/teams/demo/agreement.md"},
			write: func(t *testing.T, f *fixture) {
				writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "protocol.yaml"), "version: 1\nsections: []\n")
			},
		},
		{
			name: "a role document left in the template's folder",
			key:  "validate.old_team_role",
			args: []any{".hergy/teams/demo/roles/keep.yaml", ".hergy/roles/keep.md"},
			write: func(t *testing.T, f *fixture) {
				writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "roles", "keep.yaml"), "version: 1\nsections: []\n")
			},
		},
		{
			name: "a common/ directory",
			key:  "validate.old_common",
			args: []any{".hergy/common"},
			write: func(t *testing.T, f *fixture) {
				writeFile(t, filepath.Join(f.proj, ".hergy", "common", "old.yaml"), "version: 1\nsections: []\n")
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			mustRun(t, "new", "demo")
			tc.write(t, f)
			got := mustRun(t, "validate")
			want := i18n.Tf(tc.key, tc.args...)
			if !strings.Contains(got, "warning: "+want+"\n") {
				t.Fatalf("validate does not warn about %s:\n%s", tc.name, got)
			}
			if !strings.Contains(got, "problems: 0\n") {
				t.Errorf("the warning about %s moved the exit code:\n%s", tc.name, got)
			}
		})
	}
}

// TestValidateNamesEveryPlaceItLookedForARoleDocument: a missing role document
// names every place it was looked for, in the one order a name is looked up
// (spec/32 D2). A person moving a template over sees both, rather than one
// place that may already hold the file.
func TestValidateNamesEveryPlaceItLookedForARoleDocument(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"), "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n  - name: lead\n    role: absent\n    profile: claude-default\nturns:\n  - human -> lead\n  - lead -> human\n")

	stdout, _, code := run("validate")
	if code == 0 {
		t.Fatalf("validate accepted a missing role document:\n%s", stdout)
	}
	places := strings.Join([]string{
		".hergy/roles/absent.md",
		filepath.Join(f.cfg, "hergy", "roles", "absent.md"),
	}, i18n.T("list.separator"))
	want := i18n.Tf("error.no_role_doc", "lead", "absent", places)
	if !strings.Contains(stdout, want) {
		t.Errorf("validate does not name every place it looked (%q):\n%s", want, stdout)
	}
}

// TestValidateNamesTheFileAndMemberForATemplateMissingADoor: a prompt template
// that drops a door stops (I4), and the sentence names the team.yaml it read and,
// when it is a member's own prompt:, the member (spec/32 D2).
func TestValidateNamesTheFileAndMemberForATemplateMissingADoor(t *testing.T) {
	const member = "members:\n  - name: lead\n    role: lead\n    profile: claude-default\n" +
		"turns:\n  - human -> lead\n  - lead -> human\n"
	cases := []struct {
		name, team string
		whereKey   string
		whereArgs  []any
	}{
		{
			name:     "the team's prompt:",
			team:     "version: 1\ndescription: a description for the test\nprompt: \"%{role_doc}\"\n" + member,
			whereKey: "prompt.template_team",
		},
		{
			name:      "a member's prompt:",
			team:      "version: 1\ndescription: a description for the test\n" + strings.Replace(member, "    profile: claude-default\n", "    profile: claude-default\n    prompt: \"%{role_doc}\"\n", 1),
			whereKey:  "prompt.template_member",
			whereArgs: []any{"lead"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"), "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n")
			writeFile(t, filepath.Join(f.proj, ".hergy", "roles", "lead.md"), "- one\n")
			writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"), tc.team)

			stdout, _, code := run("validate")
			if code == 0 {
				t.Fatalf("validate accepted a template with a door missing:\n%s", stdout)
			}
			where := i18n.Tf(tc.whereKey, tc.whereArgs...)
			want := i18n.Tf("error.prompt_missing_part", ".hergy/teams/demo/team.yaml", where, "docs")
			if !strings.Contains(stdout, want) {
				t.Errorf("validate does not name the file and %s (%q):\n%s", tc.name, want, stdout)
			}
		})
	}
}

// TestValidatePrintsOnePromptBreakAtATime: a template whose two members have no
// role document stops, and hergy validate prints the first stop alone with a
// problems count of one, as it always has, while a check hands over one stop for
// each member so a screen shows them all at once (N1).
func TestValidatePrintsOnePromptBreakAtATime(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"), "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: lead\n    role: absent\n    profile: claude-default\n"+
			"  - name: spec\n    role: gone\n    profile: claude-default\n"+
			"turns:\n  - human -> lead\n  - lead -> human\n  - lead -> spec\n  - spec -> human\n")

	got, _, code := run("validate")
	if code == 0 {
		t.Fatalf("validate accepted two members with no role document:\n%s", got)
	}
	if count := strings.Count(got, "  detail: "); count != 1 {
		t.Errorf("validate printed %d details, want the first stop alone:\n%s", count, got)
	}
	if !strings.Contains(got, "problems: 1\n") {
		t.Errorf("validate does not count one problem, as it always has:\n%s", got)
	}
	if !strings.Contains(got, "the role absent") {
		t.Errorf("validate does not print the first member's stop:\n%s", got)
	}
	if strings.Contains(got, "the role gone") {
		t.Errorf("validate printed the second member's stop too:\n%s", got)
	}
}

func TestLsShape(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	got := mustRun(t, "ls")
	wantLines(t, got,
		"team template: demo",
		"  path: .hergy/teams/demo/team.yaml",
	)
}

// TestNoOutputNamesTheLayer: the layer is hergy's own word and a person reads
// where a template is by its path, so no command names the layer (I11, 段 7).
func TestNoOutputNamesTheLayer(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	for _, argv := range [][]string{
		{"ls"},
		{"show", "demo"},
		{"up", "demo", "--dry"},
		{"new", "fresh"},
	} {
		out := mustRun(t, argv...)
		for _, word := range []string{"layer", "層"} {
			if strings.Contains(out, word) {
				t.Errorf("%v names the layer (%q):\n%s", argv, word, out)
			}
		}
	}
}
func TestValidateShape(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	got := mustRun(t, "validate")
	wantLines(t, got,
		"file: "+filepath.Join(f.cfg, "hergy", "config.yaml"),
		"  result: ok",
		"file: .hergy/profiles.yaml",
		"  result: ok",
		"file: .hergy/teams/demo/team.yaml",
		"  result: ok",
		"  warning: "+i18n.T("validate.description_placeholder"),
		"file: .hergy/roles/builder.md",
		"  result: ok",
		"file: .hergy/roles/lead.md",
		"  result: ok",
		"checked: 5",
		"problems: 0",
		i18n.T("validate.size_heading"),
		"  team template .hergy/teams/demo: 220 characters (the provisional budget is 1,200)",
		"  role .hergy/roles/builder.md: 233 characters (the provisional budget is 1,200)",
		"  role .hergy/roles/lead.md: 168 characters (the provisional budget is 1,200)",
		"This budget is provisional, for reducing the size of team templates and role documents; it does not stop hergy up.",
	)
}

// TestSharedAgreementIsNotReadAndStops: the agreement every team used to share
// (agreement.md beside the teams, in either place) does not reach a member's
// prompt any more; while one is left, the commands that build a prompt and
// validate stop on it, name the path and say where the rules go (d-31ad,
// r-7de2, ac-b7b6).
// sharedID finds the shared agreement's rule id S1 as an id of its own: hergy's
// ids are four random characters, and one of them (MJS1) may hold S1 inside it.
var sharedID = regexp.MustCompile(`(^|[^A-Z0-9])S1([^A-Z0-9]|$)`)

func TestSharedAgreementIsNotReadAndStops(t *testing.T) {
	shared := "# 共通\n\n## 台帳\n\n- 全員が読む。\n"
	for _, place := range []string{"project", "global"} {
		t.Run(place, func(t *testing.T) {
			f := newFixture(t)
			mustRun(t, "new", "demo")
			path := filepath.Join(f.proj, ".hergy", "agreement.yaml")
			shown := ".hergy/agreement.yaml"
			if place == "global" {
				path = filepath.Join(f.cfg, "hergy", "agreement.yaml")
				shown = path
			}
			writeFile(t, path, shared)

			cat := catalog.New(agentcli.ProfileRules{}, filepath.Join(f.cfg, "hergy"), filepath.Join(f.proj, ".hergy"), projectPath(f.proj), source.Disk{}, func(path string) string { return path })
			r, err := app.ReadTemplate(cat, projectPath(f.proj), "demo", "")
			if err != nil {
				t.Fatalf("the template does not read: %v", err)
			}
			for _, start := range r.Starts {
				if sharedID.MatchString(start.Prompt) || strings.Contains(start.Prompt, "全員が読む") {
					t.Errorf("%s's prompt carries the shared agreement:\n%s", start.Name.String(), start.Prompt)
				}
			}

			for _, argv := range [][]string{
				{"up", "demo", "--dry"},
				{"up", "demo"},
				{"hire", "w", "--purpose", "p", "--task", "t", "--team", "demo", "--dry"},
				{"reprompt", "lead", "--team", "demo", "--dry"},
			} {
				_, stderr, code := run(argv...)
				if code == 0 {
					t.Errorf("%v succeeded with the shared agreement left", argv)
					continue
				}
				for _, want := range []string{shown, "teams/<template>/agreement.md", "roles/<role>.md"} {
					if !strings.Contains(stderr, want) {
						t.Errorf("%v does not name %q:\n%s", argv, want, stderr)
					}
				}
			}

			_, stderr, code := run("up", "demo", "--dry", "--lang", "ja")
			if code == 0 {
				t.Fatal("up --dry --lang ja did not stop on the shared agreement")
			}
			for _, want := range []string{"<template>", "<role>"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("the English sentence does not read %q:\n%s", want, stderr)
				}
			}

			stdout, _, code := run("validate")
			if code == 0 {
				t.Fatal("validate did not stop on the shared agreement")
			}
			if !strings.Contains(stdout, "file: "+shown+"\n") || !strings.Contains(stdout, "problems: 1\n") {
				t.Errorf("validate does not name the file and count it:\n%s", stdout)
			}
			if sharedID.MatchString(stdout) {
				t.Errorf("validate counts a rule of the shared agreement:\n%s", stdout)
			}

			writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "agreement.md"), shared)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if got := mustRun(t, "up", "demo", "--dry"); !strings.Contains(got, "全員が読む。") {
				t.Errorf("the rule moved to the team's agreement does not reach the prompt:\n%s", got)
			}
		})
	}
}
func TestValidateShapeReportsABrokenFile(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	path := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	if err := os.WriteFile(path, []byte("version: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _, code := run("validate")
	if code == 0 {
		t.Fatalf("validate succeeded on a broken file:\n%s", got)
	}
	if !strings.Contains(got, "file: .hergy/teams/demo/team.yaml\n  result: broken\n") {
		t.Fatalf("validate does not report the break in the one shape:\n%s", got)
	}
	if !strings.Contains(got, "checked: 5\nproblems: 1\n") {
		t.Fatalf("validate summary is not in the one shape:\n%s", got)
	}
}
func TestShowShape(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	got := mustRun(t, "show", "demo")
	var fields strings.Builder
	for line := range strings.SplitSeq(got, "\n") {
		if line != "" && !strings.HasPrefix(line, "    ") {
			fields.WriteString(line + "\n")
		}
	}
	wantLines(t, fields.String(),
		"description: which case this team template is meant for, in one line",
		"team template: demo",
		"version: 1",
		"team.yaml: .hergy/teams/demo/team.yaml",
		"profiles: .hergy/profiles.yaml",
		"document: .hergy/teams/demo/agreement.md",
		"member: demo-lead",
		"  role: lead",
		"  kind: claude",
		"  profile: claude-default (.hergy/profiles.yaml)",
		"  env: GY_ACTOR",
		"  cwd: .",
		"  turns: builder, human",
		"  role document: .hergy/roles/lead.md",
		"  reads: .hergy/teams/demo/agreement.md",
		"  instruction delivery: system instructions via argument (--append-system-prompt)",
		"  instructions take effect: on restart",
		"  full instructions: |",
		"  bootstrap prompt: |",
		"member: demo-builder",
		"  role: builder",
		"  kind: claude",
		"  profile: claude-default (.hergy/profiles.yaml)",
		"  env: GY_ACTOR",
		"  cwd: .",
		"  turns: lead",
		"  role document: .hergy/roles/builder.md",
		"  reads: .hergy/teams/demo/agreement.md",
		"  instruction delivery: system instructions via argument (--append-system-prompt)",
		"  instructions take effect: on restart",
		"  full instructions: |",
		"  bootstrap prompt: |",
	)
	for _, text := range []string{"You are demo-lead", "You are demo-builder", "Read the system instructions and wait for the next message."} {
		if !strings.Contains(got, text) {
			t.Fatalf("show is missing %q", text)
		}
	}
}
func TestShowLabelsStayEnglish(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	got := mustRun(t, "show", "demo", "--lang", "ja")
	for _, line := range []string{"team template: demo", "member: demo-lead", "  role: lead", "  role document: .hergy/roles/lead.md"} {
		if !strings.Contains(got, line+"\n") {
			t.Fatalf("English output is missing %q:\n%s", line, got)
		}
	}
}
func TestUpDryShapePrintsThePromptUnescaped(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	got := mustRun(t, "up", "demo", "--dry")
	if strings.Contains(got, `\n`) {
		t.Fatalf("up --dry escapes the prompt:\n%s", got)
	}
	for _, line := range []string{
		"mode: boot",
		"team instance: demo",
		"timeout: 30000",
		"member: demo-lead",
		"  role: lead",
		"  role document: .hergy/roles/lead.md",
		"  reads: .hergy/teams/demo/agreement.md",
		"  full instructions: |",
		"  bootstrap prompt: |",
		"    You are demo-lead (lead) on team instance demo.",
		"    - Hand over a task the receiver can start without reading your conversation.",
		"    - Work along the gy-loop skill, so that work can resume from gy when a conversation ends.",
		"next: up demo",
	} {
		if !strings.Contains(got, line+"\n") {
			t.Fatalf("up --dry is missing %q:\n%s", line, got)
		}
	}
	if !strings.HasSuffix(got, "next: up demo\n") {
		t.Fatalf("up --dry does not end with next:\n%s", got)
	}
}
func TestUpDryJSONIsTheSameJSON(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	got := mustRun(t, "up", "demo", "--dry", "--json")
	var plan map[string]any
	if err := json.Unmarshal([]byte(got), &plan); err != nil {
		t.Fatalf("--json output is not JSON: %v\n%s", err, got)
	}
	for _, key := range []string{"mode", "team", "startup_timeout_ms", "members"} {
		if _, ok := plan[key]; !ok {
			t.Fatalf("--json plan is missing %q: %v", key, plan)
		}
	}
	if plan["mode"] != "boot" || plan["team"] != "demo" {
		t.Fatalf("--json plan has the wrong header: %v", plan)
	}
	if strings.Contains(got, "next:") {
		t.Fatalf("--json output must be the JSON alone:\n%s", got)
	}
}

func TestInstructionPreviewsKeepFullPromptAndShowStartup(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	profile := filepath.Join(f.proj, ".hergy", "profiles.yaml")
	writeFile(t, profile, "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    args: [--append-system-prompt=keep]\n")
	for _, args := range [][]string{{"show", "demo", "--json"}, {"up", "demo", "--dry", "--json"}} {
		var output struct {
			Members []struct {
				Prompt       string `json:"prompt"`
				Instructions struct {
					Method       string `json:"method"`
					Body         string `json:"body"`
					Reason       string `json:"reason"`
					Startup      string `json:"startup_message"`
					ReasonDetail string `json:"reason_detail"`
				}
			}
		}
		if err := json.Unmarshal([]byte(mustRun(t, args...)), &output); err != nil || len(output.Members) != 2 {
			t.Fatalf("%v: missing member previews: %v", args, err)
		}
		for _, member := range output.Members {
			delivery := member.Instructions
			if !strings.Contains(member.Prompt, "Team template agreement") || delivery.Body != member.Prompt ||
				delivery.Startup != member.Prompt || delivery.Method != "message" ||
				delivery.Reason != "argument_conflict" || !strings.Contains(delivery.ReasonDetail, "profile already sets") {
				t.Fatalf("%v: incomplete fallback preview: method %s, reason %s", args, delivery.Method, delivery.Reason)
			}
		}
	}
}

// memberEnv reads one member's env out of an --dry --json plan, by member name.
func memberEnv(t *testing.T, plan map[string]any, name string) map[string]string {
	t.Helper()
	members, _ := plan["members"].([]any)
	for _, raw := range members {
		member, _ := raw.(map[string]any)
		if member["name"] != name {
			continue
		}
		out := map[string]string{}
		env, _ := member["env"].(map[string]any)
		for key, value := range env {
			out[key], _ = value.(string)
		}
		return out
	}
	t.Fatalf("no member %q in the plan: %v", name, plan)
	return nil
}

// TestUpDryNamesTheActorInEveryPane: hergy puts GY_ACTOR in each member's pane,
// set to the member's herdr name, and a profile that writes GY_ACTOR itself does
// not win (r-1c42).
func TestUpDryNamesTheActorInEveryPane(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")

	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    env:\n      GY_ACTOR: from-the-profile\n      FOO: bar\n")
	got := mustRun(t, "up", "demo", "--dry", "--json")
	var plan map[string]any
	if err := json.Unmarshal([]byte(got), &plan); err != nil {
		t.Fatalf("--json output is not JSON: %v\n%s", err, got)
	}
	for _, name := range []string{"demo-lead", "demo-builder"} {
		env := memberEnv(t, plan, name)
		if env["GY_ACTOR"] != name {
			t.Errorf("%s's env has GY_ACTOR=%q, want %q: %v", name, env["GY_ACTOR"], name, env)
		}
		if env["FOO"] != "bar" {
			t.Errorf("%s's env lost the profile's own variable: %v", name, env)
		}
	}
	if text := mustRun(t, "up", "demo", "--dry"); !strings.Contains(text, "GY_ACTOR") {
		t.Errorf("up --dry does not show GY_ACTOR:\n%s", text)
	}
}

// TestUpDryActorFollowsTheTeamName: the name hergy passes is the herdr name of
// the run, so --as moves it with the member's name (r-1c42).
func TestUpDryActorFollowsTheTeamName(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	got := mustRun(t, "up", "demo", "--as", "dev2", "--dry", "--json")
	var plan map[string]any
	if err := json.Unmarshal([]byte(got), &plan); err != nil {
		t.Fatalf("--json output is not JSON: %v\n%s", err, got)
	}
	if env := memberEnv(t, plan, "dev2-lead"); env["GY_ACTOR"] != "dev2-lead" {
		t.Errorf("the actor with --as is %q, want dev2-lead", env["GY_ACTOR"])
	}
}

// TestHireDryNamesTheActorInTheWorkersPane: a worker's pane gets GY_ACTOR set to
// the worker's herdr name (r-1c42).
func TestHireDryNamesTheActorInTheWorkersPane(t *testing.T) {
	workersFixture(t)
	got := mustRun(t, "hire", "researcher", "--purpose", "調査", "--task", "read", "--team", "dev", "--dry", "--json")
	var plan map[string]any
	if err := json.Unmarshal([]byte(got), &plan); err != nil {
		t.Fatalf("--json output is not JSON: %v\n%s", err, got)
	}
	if env := memberEnv(t, plan, "dev-researcher"); env["GY_ACTOR"] != "dev-researcher" {
		t.Errorf("the worker's env has GY_ACTOR=%q, want dev-researcher", env["GY_ACTOR"])
	}
}

// TestBootstrapPromptNamesTheActor: the prompt hergy hands a member and a worker
// says the name gy is written under, in the language in use (r-1c42).
func TestBootstrapPromptNamesTheActor(t *testing.T) {
	workersFixture(t)
	if got := mustRun(t, "up", "dev", "--dry"); !strings.Contains(got, i18n.Tf("prompt.actor", "dev-lead")) {
		t.Errorf("the member's prompt does not name the actor:\n%s", got)
	}
	if got := mustRun(t, "hire", "researcher", "--purpose", "調査", "--task", "read", "--team", "dev", "--dry"); !strings.Contains(got, i18n.Tf("prompt.actor", "dev-researcher")) {
		t.Errorf("the worker's prompt does not name the actor:\n%s", got)
	}

	if got := mustRun(t, "up", "dev", "--dry", "--lang", "ja"); !strings.Contains(got, string(i18n.Textf("ja", "prompt.actor", "dev-lead"))) {
		t.Errorf("the Japanese prompt does not name the actor:\n%s", got)
	}
}

// TestValidateWarnsAboutAProfileThatWritesGYActor: a profile's own GY_ACTOR
// never reaches the agent, because hergy sets that name; validate warns and the
// exit code stays 0 (r-1c42).
func TestValidateWarnsAboutAProfileThatWritesGYActor(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    env:\n      GY_ACTOR: builder\n")
	got, _, code := run("validate")
	if code != 0 {
		t.Fatalf("validate failed on a profile that writes GY_ACTOR:\n%s", got)
	}
	if !strings.Contains(got, i18n.Tf("validate.profile_env_actor", "claude-default")) {
		t.Fatalf("validate does not warn about GY_ACTOR:\n%s", got)
	}
}

func TestNotFoundTeamEndsWithNext(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	stdout, stderr, code := run("up", "nosuch")
	if code == 0 {
		t.Fatal("up nosuch succeeded")
	}
	if stdout != "" {
		t.Fatalf("up nosuch wrote to stdout: %q", stdout)
	}
	wantLines(t, stderr,
		"error: there is no team template nosuch (looked in: .hergy/teams/nosuch/team.yaml, "+
			filepath.Join(f.cfg, "hergy", "teams", "nosuch", "team.yaml")+"; candidates: demo); pick one of the candidates",
		"next: up demo",
	)
}
func TestNotFoundTeamWithoutCandidatesHasNoNext(t *testing.T) {
	newFixture(t)
	_, stderr, code := run("up", "nosuch")
	if code == 0 {
		t.Fatal("up nosuch succeeded")
	}
	if strings.Contains(stderr, "next:") {
		t.Fatalf("a not-found error without candidates has a next:\n%s", stderr)
	}
}

// TestUpWithoutANameCountsTheProjectsTemplates: a name that is omitted reads
// the project's templates only, so the number the stop reports is the project's
// (0 here), while a template outside the project is still a candidate (D1,
// spec/35).
func TestUpWithoutANameCountsTheProjectsTemplates(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.cfg, "hergy", "teams", "g", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n  - name: a\n    role: lead\n    profile: claude-default\n")
	_, stderr, code := run("up")
	if code == 0 {
		t.Fatal("up without a name succeeded with no project template")
	}
	want := i18n.Tf("error.team_count_candidates", 0, "g")
	if !strings.Contains(stderr, want) {
		t.Fatalf("up without a name does not count the project's templates:\n%s", stderr)
	}
	if !strings.Contains(stderr, "next: up g\n") {
		t.Fatalf("up without a name does not offer the one candidate:\n%s", stderr)
	}
}

// TestUpWithoutAnyTemplateSaysHowToMakeOne: with no template anywhere, the
// stop says there are none and names the next command (D1, spec/35).
func TestUpWithoutAnyTemplateSaysHowToMakeOne(t *testing.T) {
	newFixture(t)
	_, stderr, code := run("up")
	if code == 0 {
		t.Fatal("up without a name succeeded with no templates")
	}
	want := i18n.T("error.team_count_none") + "\n" + i18n.Tf("next", "new <name>")
	if !strings.Contains(stderr, want) {
		t.Fatalf("up without any template does not say how to make one:\n%s", stderr)
	}
}
func TestJSONNeedsDry(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	_, stderr, code := run("up", "demo", "--json")
	if code == 0 {
		t.Fatal("up --json without --dry succeeded")
	}
	if !strings.Contains(stderr, "error: --json needs --dry") {
		t.Fatalf("up --json without --dry does not say why:\n%s", stderr)
	}
}

// TestHomePathsUseTilde checks the ~/ form: with XDG_CONFIG_HOME unset, the
// global directory is under the home directory and must show as ~/...
func TestHomePathsUseTilde(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(root, "proj")
	home := filepath.Join(root, "home")
	for _, dir := range []string{proj, home} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(proj)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", home)
	got := mustRun(t, "new", "gteam")
	if !strings.Contains(got, "dir: ~/.config/hergy/teams/gteam\n") {
		t.Fatalf("a path under the home directory is not shown with ~:\n%s", got)
	}
}

// TestNewWritesIntoTheProjectInsideARepository: hergy new writes where the person
// is (K2): inside a git repository that is the project's own layer, so no layer
// flag is needed for the common case.
func TestNewWritesIntoTheProjectInsideARepository(t *testing.T) {
	f := newFixture(t)
	got := mustRun(t, "new", "demo")
	if !strings.Contains(got, "dir: .hergy/teams/demo\n") {
		t.Fatalf("new did not write into the project inside a git repository:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")); err != nil {
		t.Fatalf("the team template is not in the project: %v", err)
	}
}

// TestLayerFlagsAreGone: --local and --global are gone from the team commands
// (段 3): typing one stops with the sentence that says a team template name
// resolves to the project's own first, rather than with "unknown option".
func TestLayerFlagsAreGone(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	for _, flag := range []string{"--local", "--global"} {
		stdout, stderr, code := run("up", "demo", flag, "--dry")
		if code == 0 {
			t.Fatalf("hergy up demo %s succeeded", flag)
		}
		if stdout != "" {
			t.Errorf("hergy up demo %s printed to stdout:\n%s", flag, stdout)
		}
		if !strings.Contains(stderr, flag+" is gone") {
			t.Errorf("hergy up demo %s: the error is %q, want the sentence that says the flag is gone", flag, stderr)
		}
	}

	for _, flag := range []string{"--local", "--global"} {
		_, stderr, code := run("new", "fresh", flag)
		if code == 0 {
			t.Fatalf("hergy new fresh %s succeeded", flag)
		}
		if !strings.Contains(stderr, flag+" is gone") || !strings.Contains(stderr, i18n.T("error.new_writes")) {
			t.Errorf("hergy new fresh %s: the error is %q, want the flag sentence and a line saying where new writes", flag, stderr)
		}
	}
}

// TestValidateWarnsAboutAHiddenGlobalTemplate: a global template that a
// project template of the same name hides is warned about, where a person
// reading the global file finds it (段 3); the project's own template is the
// one hergy uses (I11).
func TestValidateWarnsAboutAHiddenGlobalTemplate(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")

	writeFile(t, filepath.Join(f.cfg, "hergy", "teams", "demo", "team.yaml"),
		"version: 1\ndescription: a description for the test\nprompt: \"%{role_doc}%{docs}\"\nmembers:\n  - name: a\n    role: lead\n    profile: claude-default\nturns:\n  - human -> a\n  - a -> human\n")

	out := mustRun(t, "validate")
	want := "warning: a team template with this name is also in the project, so this one is not used (demo)"
	if !strings.Contains(out, want) {
		t.Fatalf("validate does not warn about the hidden global template:\n%s", out)
	}
}

// TestNewWritesIntoTheGlobalLayerOutsideARepository: outside a git repository
// there is no project, so hergy new writes into the global layer.
func TestNewWritesIntoTheGlobalLayerOutsideARepository(t *testing.T) {
	f := newFixture(t)
	outside := filepath.Join(filepath.Dir(f.proj), "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(outside)
	got := mustRun(t, "new", "demo")
	if !strings.Contains(got, "dir: ") || !strings.Contains(got, "demo") {
		t.Fatalf("new printed no directory:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(f.cfg, "hergy", "teams", "demo", "team.yaml")); err != nil {
		t.Fatalf("the team template is not in the global layer: %v", err)
	}
}

// TestNewWritesShortMemberNames: hergy new writes the member names as the short
// member names, without quotes; hergy adds the team name when it boots them.
func TestNewWritesShortMemberNames(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	text := readFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"))
	for _, want := range []string{"  - name: lead\n", "  - name: builder\n"} {
		if !strings.Contains(text, want) {
			t.Fatalf("team.yaml does not carry the short name %q:\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"%{team}", `"lead"`, "demo-lead"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("team.yaml still carries %q:\n%s", unwanted, text)
		}
	}
}

// TestUpAsDryUsesTheTeamName: --as names the team, and the initial prompt shows
// that name; without --as the team template name is the team name.
func TestUpAsDryUsesTheTeamName(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")

	plain := mustRun(t, "up", "demo", "--dry")
	for _, line := range []string{
		"team instance: demo",
		"member: demo-lead",
		"    You are demo-lead (lead) on team instance demo.",
		"    - lead: Lead (lead) — demo-lead (you)",
	} {
		if !strings.Contains(plain, line+"\n") {
			t.Fatalf("up demo --dry is missing %q:\n%s", line, plain)
		}
	}
	if !strings.HasSuffix(plain, "next: up demo\n") {
		t.Fatalf("up demo --dry does not end with next:\n%s", plain)
	}

	named := mustRun(t, "up", "demo", "--as", "alpha", "--dry")
	for _, line := range []string{
		"team instance: alpha (from demo)",
		"team.yaml: .hergy/teams/demo/team.yaml",
		"member: alpha-lead",
		"member: alpha-builder",
		"    You are alpha-lead (lead) on team instance alpha.",
		"    - lead: Lead (lead) — alpha-lead (you)",
		"    - builder: Builder (builder) — alpha-builder",
	} {
		if !strings.Contains(named, line+"\n") {
			t.Fatalf("up demo --as alpha --dry is missing %q:\n%s", line, named)
		}
	}
	if !strings.HasSuffix(named, "next: up demo --as alpha\n") {
		t.Fatalf("up demo --as alpha --dry does not end with next:\n%s", named)
	}
}

// TestUpAsDev2PrefixesTheMemberNames: --as changes only the prefix; the member names stay
// lead and worker, and the herdr names, roster and self-intro become dev2-*.
func TestUpAsDev2PrefixesTheMemberNames(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "dev")
	got := mustRun(t, "up", "dev", "--as", "dev2", "--dry")
	for _, line := range []string{
		"team instance: dev2 (from dev)",
		"member: dev2-lead",
		"member: dev2-builder",
		"    You are dev2-lead (lead) on team instance dev2.",
		"    - lead: Lead (lead) — dev2-lead (you)",
		"    - builder: Builder (builder) — dev2-builder",
	} {
		if !strings.Contains(got, line+"\n") {
			t.Fatalf("up dev --as dev2 --dry is missing %q:\n%s", line, got)
		}
	}
	if !strings.HasSuffix(got, "next: up dev --as dev2\n") {
		t.Fatalf("up dev --as dev2 --dry does not end with next:\n%s", got)
	}
}

// TestUpDryPromptSendsHiringThroughHergy: the member's bootstrap prompt tells it
// to add a worker through hergy in either terminal multiplexer.
func TestUpDryPromptSendsHiringThroughHergy(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	got := mustRun(t, "up", "demo", "--dry")
	for _, want := range []string{"Add workers with `hergy hire`.", "terminal multiplexer command"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the member's prompt does not mention %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "herdr agent start") {
		t.Fatal("the member's prompt still mentions the herdr-specific start command")
	}
}

// TestUpStopsOnTeamPlaceholderInMemberName: the team name is added to every
// member name automatically, so a literal %{team} in a member name is refused
// with a message that says not to write it, --as or not.
func TestUpStopsOnTeamPlaceholderInMemberName(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: \"%{team}-lead\"\n    role: lead\n    profile: dev\n")

	for _, argv := range [][]string{
		{"up", "demo", "--dry"},
		{"up", "demo", "--as", "alpha", "--dry"},
	} {
		stdout, stderr, code := run(argv...)
		if code == 0 {
			t.Fatalf("%v succeeded with %%{team} in a member name", argv)
		}
		if stdout != "" {
			t.Fatalf("%v wrote to stdout: %q", argv, stdout)
		}
		if !strings.Contains(stderr, "%{team}") || !strings.Contains(stderr, "automatically") {
			t.Fatalf("%v does not explain the %%{team} rule:\n%s", argv, stderr)
		}
	}
}

// TestHireCommandCarriesTheTeam: the hire command written into a prompt names
// the team by team name (never --as; hire takes a team name), and --from carries
// the short member name, not the herdr name.
func TestHireCommandCarriesTheTeam(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"),
		"version: 1\ndescription: a description for the test\nprompt: \"%{role_doc}%{docs}%{name}\\n%{workers}\"\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: dev\n"+
			"workers:\n  - from: lead\n    purpose: research\n    profile: dev\n"+
			"turns:\n  - human -> lead\n  - lead -> human\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  dev:\n    kind: claude\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "roles", "lead.md"),
		"- hand the turn to whoever acts next\n")

	plain := mustRun(t, "up", "demo", "--dry")
	if !strings.Contains(plain, "--team demo --lang en") {
		t.Fatalf("the hire command without --as is wrong:\n%s", plain)
	}
	if !strings.Contains(plain, "--from lead") {
		t.Fatalf("the hire command does not take the short member name:\n%s", plain)
	}
	if strings.Contains(plain, "--as") {
		t.Fatalf("the hire command carries --as:\n%s", plain)
	}
	if strings.Contains(plain, "--profile") {
		t.Fatalf("the hire command still carries --profile:\n%s", plain)
	}

	named := mustRun(t, "up", "demo", "--as", "alpha", "--dry")
	if !strings.Contains(named, "--team alpha --lang en") {
		t.Fatalf("the hire command with --as is wrong:\n%s", named)
	}
	if strings.Contains(named, "--team demo") {
		t.Fatalf("the hire command names the team template, not the team:\n%s", named)
	}
	if !strings.Contains(named, "--from lead") {
		t.Fatalf("the hire command with --as does not take the short member name:\n%s", named)
	}
}

// workersFixture writes a dev team whose lead may hire for 調査 (seeker) and
// 実装 (developer), and points the fake herdr at the running team.
func workersFixture(t *testing.T) {
	t.Helper()
	f := newFixture(t)
	workersProject(t, f)

}

// workersProject lays the team template and the profiles the hire tests use,
// in a project of its own, and says nothing about a team running.
func workersProject(t *testing.T, f *fixture) {
	t.Helper()
	mustRun(t, "new", "dev")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "dev", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: seeker\n"+
			"workers:\n"+
			"  - from: lead\n    purpose: 調査\n    profile: seeker\n"+
			"  - from: lead\n    purpose: 実装\n    profile: developer\n"+
			"turns:\n  - human -> lead\n  - lead -> human\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  seeker:\n    kind: claude\n  developer:\n    kind: codex\n")
}

// TestHireDryPlansWithoutHerdr: hire --dry is planned from the team template
// and reads no herdr, so a team that is not running still gets the worker's
// prompt (r-fe31, ac-73a9). The team is the one --team names; a name the launch
// record does not know is a team template name.
func TestHireDryPlansWithoutHerdr(t *testing.T) {
	f := newFixture(t)
	workersProject(t, f)

	got := mustRun(t, "hire", "researcher", "--purpose", "調査", "--task", "read", "--team", "dev", "--dry", "--json")
	var plan struct {
		Team    string `json:"team"`
		Members []struct {
			Name   string `json:"name"`
			Prompt string `json:"prompt"`
		} `json:"members"`
	}
	if err := json.Unmarshal([]byte(got), &plan); err != nil {
		t.Fatalf("--json output is not JSON: %v\n%s", err, got)
	}
	if plan.Team != "dev" {
		t.Errorf("the plan is for team %q, want dev", plan.Team)
	}
	if len(plan.Members) != 1 || plan.Members[0].Name != "dev-researcher" {
		t.Fatalf("the plan's members are %v, want the one dev-researcher", plan.Members)
	}
	if !strings.Contains(plan.Members[0].Prompt, "## Task\nread") {
		t.Errorf("the worker's prompt is not the plan's own:\n%s", plan.Members[0].Prompt)
	}

	if got := mustRun(t, "hire", "researcher", "--purpose", "調査", "--task", "read", "--team", "dev", "--dry"); !strings.Contains(got, "member: dev-researcher") {
		t.Errorf("hire --dry without --json does not show the worker:\n%s", got)
	}
}

// TestHireDryNeedsTeamWithoutALaunchRecord: --dry does not read herdr, so with no
// --team and no launch record to say which team it is, the command stops and asks
// for the name rather than guessing.
func TestHireDryNeedsTeamWithoutALaunchRecord(t *testing.T) {
	f := newFixture(t)
	workersProject(t, f)

	_, stderr, code := run("hire", "researcher", "--purpose", "調査", "--task", "read", "--dry")
	if code == 0 {
		t.Fatal("hire --dry without --team succeeded with no launch record")
	}
	if !strings.Contains(stderr, "--team") {
		t.Errorf("hire --dry without --team does not ask for the name:\n%s", stderr)
	}
}

// TestHireUsesTheProfilePairedWithThePurpose: hire takes the profile the
// member's workers: pairs with --purpose, so one purpose runs one engine and the
// next runs another.
func TestHireUsesTheProfilePairedWithThePurpose(t *testing.T) {
	workersFixture(t)

	researcher := mustRun(t, "hire", "researcher", "--purpose", "調査", "--task", "read", "--team", "dev", "--dry")
	for _, want := range []string{"member: dev-researcher", "kind: claude", "profile: seeker"} {
		if !strings.Contains(researcher, want) {
			t.Fatalf("hire --purpose 調査 is missing %q:\n%s", want, researcher)
		}
	}

	builder := mustRun(t, "hire", "builder", "--purpose", "実装", "--task", "build", "--team", "dev", "--dry")
	for _, want := range []string{"member: dev-builder", "kind: codex", "profile: developer"} {
		if !strings.Contains(builder, want) {
			t.Fatalf("hire --purpose 実装 is missing %q:\n%s", want, builder)
		}
	}
}

// TestUpDryPromptShowsWorkerPairs: the %{workers} note lists purpose-to-profile
// pairs, and the hire command it embeds needs no --profile. show and --dry
// --json carry the same pairs.
func TestUpDryPromptShowsWorkerPairs(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"),
		"version: 1\ndescription: a description for the test\nprompt: \"%{role_doc}%{docs}%{workers}\"\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: seeker\n"+
			"workers:\n"+
			"  - from: lead\n    purpose: 調査\n    profile: seeker\n"+
			"  - from: lead\n    purpose: 実装\n    profile: developer\n"+
			"turns:\n  - human -> lead\n  - lead -> human\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  seeker:\n    kind: claude\n  developer:\n    kind: codex\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "roles", "lead.md"),
		"- hand the turn to whoever acts next\n")

	got := mustRun(t, "up", "demo", "--dry", "--lang", "ja")
	for _, want := range []string{"## ワーカーの追加", "調査 → seeker", "実装 → developer", "hire <ワーカー名> --purpose <目的>"} {
		if !strings.Contains(got, want) {
			t.Fatalf("up --dry is missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "--profile") {
		t.Fatalf("the hire command in the prompt still carries --profile:\n%s", got)
	}

	shown := mustRun(t, "show", "demo", "--lang", "ja")
	if !strings.Contains(shown, "workers: 調査 → seeker, 実装 → developer\n") {
		t.Fatalf("show does not list the worker pairs:\n%s", shown)
	}

	raw := mustRun(t, "up", "demo", "--dry", "--json")
	var plan struct {
		Members []struct {
			Workers []struct {
				From    string `json:"from"`
				Purpose string `json:"purpose"`
				Profile string `json:"profile"`
			} `json:"workers"`
		} `json:"members"`
	}
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		t.Fatalf("--json output is not JSON: %v\n%s", err, raw)
	}
	if len(plan.Members) == 0 || len(plan.Members[0].Workers) != 2 {
		t.Fatalf("--json does not carry two workers: %s", raw)
	}
	first := plan.Members[0].Workers[0]
	if first.From != "lead" || first.Purpose != "調査" || first.Profile != "seeker" {
		t.Fatalf("--json first worker = %+v, want lead/調査/seeker", first)
	}
}

// TestCheatAIListsEveryCommand reads the command table from options and checks
// the agent cheatsheet names each one.
func TestCheatAIListsEveryCommand(t *testing.T) {
	newFixture(t)
	got := mustRun(t, "cheat", "--ai")
	for _, command := range commandNames() {
		if !strings.Contains(got, "hergy "+command) {
			t.Errorf("cheat --ai does not name the command %q", command)
		}
	}
}

// TestCheatRejectsOtherFlags: cheat takes --ai and --lang only, so any other
// flag is refused rather than ignored.
func TestCheatRejectsOtherFlags(t *testing.T) {
	newFixture(t)
	for _, argv := range [][]string{
		{"cheat", "--dry"},
		{"cheat", "--ai", "--dry"},
		{"cheat", "--ai", "--json"},
		{"cheat", "--global"},
		{"cheat", "extra"},
	} {
		_, stderr, code := run(argv...)
		if code == 0 {
			t.Fatalf("%v succeeded, want an error", argv)
		}
		if !strings.Contains(stderr, "error:") {
			t.Fatalf("%v does not say why:\n%s", argv, stderr)
		}
		if strings.Contains(stderr, "[[") {
			t.Fatalf("%v prints an untranslated key:\n%s", argv, stderr)
		}
	}
}

// TestCheatAIIsEnglishWhateverLang: --lang does not translate the agent
// cheatsheet.
func TestCheatAIIsEnglishWhateverLang(t *testing.T) {
	newFixture(t)
	got := mustRun(t, "cheat", "--ai", "--lang", "ja")
	if strings.Contains(got, "短い早見") || strings.Contains(got, "はじめの3手") {
		t.Fatalf("cheat --ai --lang ja is not English:\n%s", got)
	}
	if !strings.Contains(got, "hergy cheat --ai") {
		t.Fatalf("cheat --ai --lang ja is not the agent cheatsheet:\n%s", got)
	}
}

// TestLsWithoutHerdrShowsOnlyTemplates: when herdr cannot be read (outside
// herdr), ls shows the team templates and no running teams.
func TestLsWithoutHerdrShowsOnlyTemplates(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "qw")
	got := mustRun(t, "ls")
	if strings.Contains(got, "running:") {
		t.Fatalf("ls without herdr shows running teams:\n%s", got)
	}
	if !strings.Contains(got, "team template: qw\n") {
		t.Fatalf("ls without herdr does not show the team template:\n%s", got)
	}
}

// TestLsSaysWhenANameIsAlsoOutsideTheProject: a name written both in the project
// and outside it is read from the project, and ls says so, naming the place by
// its path rather than by the layer (段 7, H8).
func TestLsSaysWhenANameIsAlsoOutsideTheProject(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	writeFile(t, filepath.Join(f.cfg, "hergy", "teams", "demo", "team.yaml"),
		"version: 1\ndescription: outside the project\nmembers:\n  - name: a\n    role: lead\n    profile: claude-default\n")
	got := mustRun(t, "ls")
	want := i18n.Tf("note.elsewhere", filepath.Join(f.cfg, "hergy", "teams", "demo", "team.yaml"))
	if !strings.Contains(got, want+"\n") {
		t.Fatalf("ls does not say the name is also outside the project:\n%s", got)
	}
	if !strings.Contains(got, "  path: .hergy/teams/demo/team.yaml\n") {
		t.Fatalf("ls does not read the project's template:\n%s", got)
	}
}

// TestTeamCommandsRejectAs: --as is up's flag alone, so a team command refuses
// it rather than ignoring it.
func TestTeamCommandsRejectAs(t *testing.T) {
	newFixture(t)
	for _, argv := range [][]string{
		{"status", "demo", "--as", "a"},
		{"down", "demo", "--as", "a"},
		{"refresh", "lead", "--as", "a"},
		{"reprompt", "lead", "--as", "a"},
		{"hire", "w", "--as", "a"},
	} {
		_, stderr, code := run(argv...)
		if code == 0 {
			t.Fatalf("%v succeeded, want an error", argv)
		}
		if !strings.Contains(stderr, "error:") {
			t.Fatalf("%v does not say why:\n%s", argv, stderr)
		}
	}
}

// commandNames projects the command words from the CLI syntax table.
func commandNames() []string { return options.Commands() }
