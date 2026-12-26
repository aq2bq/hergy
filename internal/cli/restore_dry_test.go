package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheatFirstStepsWithoutSettingsOrRex(t *testing.T) {
	f := newFixture(t)
	t.Setenv("REX_BIN_DIR", filepath.Join(f.cfg, "no-rex"))
	t.Setenv("PATH", "")
	for _, config := range []string{"missing", "broken"} {
		t.Run(config, func(t *testing.T) {
			if config == "broken" {
				writeFile(t, filepath.Join(f.cfg, "hergy", "config.yaml"), "version: [\n")
			}
			out := mustRun(t, "cheat")
			newAt := strings.Index(out, "hergy new myteam")
			editAt := strings.Index(out, "edit team.yaml")
			upAt := strings.Index(out, "hergy up myteam")
			if newAt < 0 || editAt <= newAt || upAt <= editAt {
				t.Errorf("cheat must open with new, edit, then up:\n%s", out)
			}
			wantCLIContains(t, mustRun(t, "cheat", "--ai"), "hergy cheat --ai\n")
		})
	}
}

func TestHireDryResolvesTheRecordedTeamAndKeepsWorkersFromHiring(t *testing.T) {
	f := newFixture(t)
	workersProject(t, f)
	registerCLIRun(t, f.proj, "alias", "dev")
	out := mustRun(t, "hire", "researcher", "--purpose", "調査", "--task", "read", "--dry")
	wantCLIContains(t, out, "team instance: alias (from dev)", "member: alias-researcher", "hergy tell alias-lead",
		"A worker adds no teammates")
	if strings.Contains(out, "hergy hire ") {
		t.Errorf("worker was instructed to hire:\n%s", out)
	}
}

func TestHireDrySelectsOnlyAnEligibleHirer(t *testing.T) {
	f := newFixture(t)
	workersProject(t, f)
	team := filepath.Join(f.proj, ".hergy", "teams", "dev", "team.yaml")
	writeFile(t, team, `version: 1
description: Fixture hiring permissions
members:
  - {name: lead, role: lead, profile: seeker}
  - {name: other, role: lead, profile: seeker}
workers:
  - {from: lead, purpose: investigate, profile: seeker}
  - {from: other, purpose: build, profile: developer}
turns:
  - human -> lead
  - lead -> other
  - other -> human
`)
	base := []string{"hire", "helper", "--task", "read", "--team", "dev", "--dry"}
	ok := mustRun(t, append(base, "--purpose", "investigate")...)
	wantCLIContains(t, ok, "member: dev-helper", "hergy tell dev-lead")
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"nobody", []string{"--purpose", "unknown"}, []string{"unknown", "lead: investigate", "other: build"}},
		{"wrong member", []string{"--purpose", "build", "--from", "lead"}, []string{"lead", "build", "investigate"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, stderr, code := run(append(base, tc.args...)...); code == 0 {
				t.Fatal("hire accepted an ineligible hirer")
			} else {
				wantCLIContains(t, stderr, tc.want...)
				if strings.Contains(stderr, "--from") && tc.name == "nobody" {
					t.Errorf("the error suggests a hirer when nobody can hire: %s", stderr)
				}
			}
		})
	}
	writeFile(t, team, strings.ReplaceAll(readFile(t, team), "purpose: build", "purpose: investigate"))
	_, stderr, code := run(append(base, "--purpose", "investigate")...)
	if code == 0 {
		t.Fatal("hire selected a hirer from two candidates")
	}
	wantCLIContains(t, stderr, "--from", "lead, other")
	if strings.Contains(stderr, "dev-lead") || strings.Contains(stderr, "dev-other") {
		t.Errorf("candidates must use short member names: %s", stderr)
	}
}

func TestRepromptDryRequiresATeamWhenNothingIsRecorded(t *testing.T) {
	newFixture(t)
	_, stderr, code := run("reprompt", "lead", "--dry")
	if code == 0 {
		t.Fatal("reprompt planned without a team")
	}
	wantCLIContains(t, stderr, "--dry does not read Rex", "--team")
}

func TestUpResumeWithoutHistoryShowsEveryBlockedMember(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	out := mustRun(t, "up", "demo", "--resume", "--dry", "--json")
	var got struct {
		Members []struct {
			Name   string `json:"Name"`
			Resume string `json:"Resume"`
		} `json:"Members"`
		Next string `json:"Next"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Next != "" || len(got.Members) != 2 {
		t.Fatalf("resume plan: %s", out)
	}
	for i, name := range []string{"demo-lead", "demo-builder"} {
		if got.Members[i].Name != name || got.Members[i].Resume != "no record in the last run" {
			t.Errorf("resume plan for %s: %s", name, out)
		}
	}
	stdout, stderr, code := run("up", "demo", "--resume")
	if code == 0 {
		t.Fatal("up started a team without resume history")
	}
	wantCLIContains(t, stdout, "demo-lead: no record in the last run", "demo-builder: no record in the last run")
	wantCLIContains(t, stderr, "Some members cannot resume")
	onlyCLIRexReads(t, root)
	if _, err := os.Stat(filepath.Join(f.state, "hergy", "teams", "demo.json")); !os.IsNotExist(err) {
		t.Errorf("blocked resume wrote a registration: %v", err)
	}
}

func TestUpResumeWithAnAliasAndOverrides(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"), `version: 1
description: Resume fixture
members:
  - {name: lead, role: lead, profile: claude-default}
  - {name: builder, role: builder, profile: claude-default}
  - {name: missing, role: builder, profile: claude-default}
  - {name: changed, role: builder, profile: claude-default}
  - {name: unsupported, role: builder, profile: gemini-fixture}
turns:
  - human -> lead
  - lead -> builder
  - builder -> missing
  - missing -> changed
  - changed -> unsupported
  - unsupported -> human
`)
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"), `version: 1
profiles:
  claude-default: {kind: claude}
  gemini-fixture: {kind: gemini}
`)
	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	writeFile(t, filepath.Join(claude, "projects", "fixture", claudeFixtureID+".jsonl"), "")
	writeTranscriptLog(t, f, "alias", strings.Join([]string{
		cliResumeRecord(t, f.proj, "lead", "claude", claudeFixtureID),
		cliResumeRecord(t, f.proj, "missing", "claude", ""),
		cliResumeRecord(t, f.proj, "changed", "codex", codexFixtureID),
	}, "\n"))
	base := []string{"up", "demo", "--as", "alias", "--resume", "--dry"}
	out := mustRun(t, base...)
	wantCLIContains(t, out, "alias-lead: resume ("+claudeFixtureID+")", "alias-builder: no record in the last run",
		"alias-missing: no recorded session reference", "alias-changed: start fresh (agent kind changed)",
		"alias-unsupported: start fresh (agent kind does not support resume)")
	out = mustRun(t, append(base, "--fresh", "builder", "--fresh", "missing")...)
	wantCLIContains(t, out, "alias-builder: start fresh", "next: up demo --as alias --resume")
	_, stderr, code := run(append(base, "--fresh", "lead", "--resume-from", "alias-lead="+claudeFixtureID)...)
	if code == 0 {
		t.Fatal("resume accepted conflicting choices")
	}
	wantCLIContains(t, stderr, "--resume-from and --fresh cannot be used together for member lead")
	out = mustRun(t, append(base, "--resume-from", "lead=missing-conversation")...)
	wantCLIContains(t, out, "conversation not in storage (missing-conversation)")
}

func cliResumeRecord(t *testing.T, project, member, kind, id string) string {
	t.Helper()
	record := map[string]any{
		"team": "alias", "generation": "previous", "project": project, "phase": "started",
		"at": "2026-01-01T00:00:00Z", "name": member, "herdr": "alias-" + member, "kind": kind,
	}
	if id != "" {
		record["reference"] = map[string]string{"source": "fixture", "agent": kind, "kind": "id", "value": id}
	}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
