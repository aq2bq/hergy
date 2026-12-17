package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestResumeNamesMembersAndReasons(t *testing.T) {
	f := newFixture(t)
	log := f.statefulHerdr(t)
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "p9")
	mustRun(t, "new", "demo")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"), `version: 1
description: Resume test
members:
  - {name: lead, role: lead, profile: claude-default}
  - {name: absent, role: lead, profile: claude-default}
  - {name: unrecorded, role: lead, profile: claude-default}
  - {name: changed, role: lead, profile: claude-default}
  - {name: unsupported, role: lead, profile: other}
turns:
  - human -> lead
  - lead -> absent
  - absent -> unrecorded
  - unrecorded -> changed
  - changed -> unsupported
  - unsupported -> human
`)
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"), `version: 1
profiles:
  claude-default: {kind: claude, args: ["--model", "example"]}
  other: {kind: gemini}
`)
	writeResumeRecords(t, f, "alias", []resumeRecord{
		{"lead", "claude", "lead-session"},
		{"unrecorded", "claude", ""},
		{"changed", "codex", "changed-session"},
		{"unsupported", "gemini", ""},
	})

	storage := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", storage)
	writeFile(t, filepath.Join(storage, "projects", "fixture", "lead-session.jsonl"), "")
	writeFile(t, filepath.Join(storage, "projects", "fixture", "unrecorded-choice.jsonl"), "")
	args := []string{"up", "demo", "--as", "alias", "--resume"}
	dry := mustRun(t, append(args, "--dry")...)
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("dry resume contacted herdr: %v", err)
	}
	var blockedOut, blockedErr bytes.Buffer
	if code := Run(args, &blockedOut, &blockedErr); code != 1 ||
		!strings.Contains(blockedErr.String(), "Some members cannot resume") ||
		!strings.Contains(blockedOut.String(), "alias-absent: no record in the last run") ||
		!strings.Contains(blockedOut.String(), "alias-unrecorded: no recorded session reference") {
		t.Fatalf("blocked resume: exit %d, out %q, stderr %q", code, &blockedOut, &blockedErr)
	}
	if strings.Contains(readFile(t, log), "tab create") {
		t.Fatal("blocked resume created a tab")
	}
	freshMissing := append(slices.Clone(args), "--fresh", "absent", "--fresh", "unrecorded")
	for _, invalid := range [][]string{
		{"--fresh", "not-in-roster"},
		{"--fresh", "lead", "--resume-from", "alias-lead=lead-session"},
		{"--resume-from", "lead=missing-session"},
	} {
		var out, stderr bytes.Buffer
		if code := Run(append(slices.Clone(freshMissing), invalid...), &out, &stderr); code != 1 {
			t.Fatalf("invalid resume: exit %d, out %q, stderr %q", code, &out, &stderr)
		}
		if len(invalid) == 4 && !strings.Contains(stderr.String(), "--resume-from and --fresh cannot be used together for member lead") {
			t.Errorf("conflicting selections: %s", &stderr)
		}
		if invalid[0] == "--resume-from" && !strings.Contains(out.String(), "conversation not in storage (missing-session)") {
			t.Fatalf("the selected missing session was not identified: %s", &out)
		}
	}
	if strings.Contains(readFile(t, log), "tab create") {
		t.Fatal("invalid override created a tab")
	}
	up := mustRun(t, append(slices.Clone(args), "--fresh", "absent", "--resume-from", "unrecorded=unrecorded-choice")...)
	for _, output := range []string{dry, up} {
		for _, want := range []string{
			"alias-lead: resume (lead-session)",
			"alias-changed: start fresh (agent kind changed)",
			"alias-unsupported: start fresh (agent kind does not support resume)",
		} {
			if !strings.Contains(output, want) {
				t.Errorf("output missing %q: %s", want, output)
			}
		}
	}
	commands := readFile(t, log)
	for call := range strings.SplitSeq(commands, "\n") {
		switch {
		case strings.HasPrefix(call, "agent start alias-lead "):
			if !strings.Contains(call, " -- --resume lead-session --model example ") {
				t.Errorf("lead launch args: %s", call)
			}
		case strings.HasPrefix(call, "agent start alias-unrecorded "):
			if !strings.Contains(call, " -- --resume unrecorded-choice --model example ") {
				t.Errorf("selected launch args: %s", call)
			}
		case strings.HasPrefix(call, "agent start alias-"):
			if strings.Contains(call, "--resume") {
				t.Errorf("fresh member got resume args: %s", call)
			}
		}
	}
	if !strings.Contains(commands, "lead-session") || !strings.Contains(commands, "agent prompt ") {
		t.Fatalf("missing resumed launch or bootstrap: %s", commands)
	}

	assertRecordedResumeTarget(t, f)

	var out, stderr bytes.Buffer
	if code := Run(args, &out, &stderr); code != 1 || !strings.Contains(stderr.String(), "named alias is already running") {
		t.Fatalf("running team: exit %d, out %q, stderr %q", code, &out, &stderr)
	}
	down := mustRun(t, "down", "alias", "-C", f.proj)
	if !strings.Contains(down, "next: hergy up demo --as alias --resume -C '"+f.proj+"'") {
		t.Fatalf("down resume command: %s", down)
	}
}

func assertRecordedResumeTarget(t *testing.T, f *fixture) {
	t.Helper()
	data := readFile(t, filepath.Join(f.state, "hergy", "sessions", "alias.jsonl"))
	type sessionID struct{ Agent, Kind, Value string }
	want := sessionID{Agent: "claude", Kind: "session_id", Value: "lead-session"}
	var retained []string
	for line := range strings.SplitSeq(strings.TrimSpace(data), "\n") {
		var row struct {
			Generation, Herdr, Phase string
			Resume                   *sessionID `json:"resume_reference"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}
		if row.Generation == "previous" || (row.Phase != "starting" && row.Phase != "started") {
			continue
		}
		if row.Herdr == "alias-unrecorded" {
			continue
		}
		if row.Herdr != "alias-lead" {
			if row.Resume != nil {
				t.Errorf("%s started fresh with a recorded resume target: %+v", row.Herdr, row.Resume)
			}
			continue
		}
		if row.Resume != nil && *row.Resume == want {
			retained = append(retained, row.Phase)
		}
	}
	if strings.Join(retained, ",") != "starting,started" {
		t.Fatalf("resume target %+v recorded on %v; want starting and started", want, retained)
	}
}

func TestResumeWithNoSessionsDoesNotStart(t *testing.T) {
	f := newFixture(t)
	log := f.statefulHerdr(t)
	t.Setenv("HERDR_ENV", "1")
	t.Setenv("HERDR_PANE_ID", "p9")
	mustRun(t, "new", "demo")

	dry := mustRun(t, "up", "demo", "--resume", "--dry", "--json")
	var plan struct {
		Members []struct {
			Name   string
			Resume string
		}
	}
	if err := json.Unmarshal([]byte(dry), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Members) != 2 {
		t.Fatalf("dry JSON members: %+v", plan.Members)
	}
	for i, name := range []string{"demo-lead", "demo-builder"} {
		if member := plan.Members[i]; member.Name != name || member.Resume != "no record in the last run" {
			t.Errorf("dry JSON member: %+v", member)
		}
	}
	var out, stderr bytes.Buffer
	code := Run([]string{"up", "demo", "--resume"}, &out, &stderr)
	if code != 1 || !strings.Contains(out.String(), "demo-lead: no record in the last run") ||
		!strings.Contains(stderr.String(), "Some members cannot resume") {
		t.Fatalf("exit %d, out %q, stderr %q", code, &out, &stderr)
	}
	for _, action := range []string{"tab create", "agent start"} {
		if strings.Contains(readFile(t, log), action) {
			t.Errorf("refused resume ran %q", action)
		}
	}
}

type resumeRecord struct{ name, kind, id string }

func writeResumeRecords(t *testing.T, f *fixture, team string, entries []resumeRecord) {
	t.Helper()
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	for _, entry := range entries {
		record := map[string]any{
			"team": team, "generation": "previous", "project": f.proj, "phase": "started",
			"name": entry.name, "herdr": team + "-" + entry.name, "kind": entry.kind,
		}
		if entry.id != "" {
			record["reference"] = map[string]string{
				"source": "test", "agent": entry.kind, "kind": "session_id", "value": entry.id,
			}
		}
		if err := enc.Encode(record); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(f.state, "hergy", "sessions", team+".jsonl"), data.String())
}
