package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

func TestRexUpForwardsResumeSelections(t *testing.T) {
	in := StartInput{Request: startrequest.Request{Resume: true, ResumeOverrides: []startrequest.ResumeOverride{
		{Member: "lead", ID: "native-session"},
		{Member: "builder"},
	}, TimeoutSpecified: true, Timeout: 5000}}
	want := []string{"hergy", "up", "demo", "--as", "alias", "--resume", "--resume-from", "lead=native-session", "--fresh", "builder", "--timeout", "5000"}
	if got := rexUpCommand("hergy", "demo", "alias", "", in); !slices.Equal(got, want) {
		t.Fatalf("remote argv = %q, want %q", got, want)
	}
}

func TestResumeAlternativesUseNewestUniqueStoredSessions(t *testing.T) {
	const (
		newest   = "11111111-1111-4111-8111-111111111111"
		older    = "22222222-2222-4222-8222-222222222222"
		selected = "33333333-3333-4333-8333-333333333333"
	)
	f := newTurnsFixture(t)
	f.register(t)
	run, err := readTurnRun(f.w.team)
	if err != nil {
		t.Fatal(err)
	}
	member := fixtureMemberName("lead")
	full, err := run.Name().Member(member)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "sessions")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{newest, older} {
		if err := os.WriteFile(filepath.Join(dir, "rollout-synthetic-"+id+".jsonl"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	start := staffing.MemberStart{Name: full, Short: member.Short(), Kind: agentkind.FromProfile("codex"), Env: map[string]string{"CODEX_HOME": root}}
	project := projectPath(t.TempDir())
	log, err := sessionlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	recorder := sessionlog.Recorder{Log: log, Run: func() sessionlog.Run {
		return sessionlog.Run{Instance: run.Name(), Generation: run.Generation(), Project: project}
	}, Now: func() time.Time { return f.now }, Report: func(err error) { t.Fatal(err) }}
	for _, id := range []string{newest, older, newest, newest} {
		start.Resume = &staffing.Resume{SessionKind: "id", SessionValue: id}
		recorder.Begin(start)
	}
	start.Resume = nil
	history, err := log.ResumeSessions(run.Name(), project)
	if err != nil {
		t.Fatal(err)
	}
	resume, _ := harness.Lookup(start.Kind).Resume()
	r := turnRecovery{resolved: &Resolved{Project: project}}
	got := r.alternatives(t.Context(), run, start, resume, selected)
	if want := []string{newest, older}; !slices.Equal(got, want) {
		t.Errorf("recovery alternatives = %q, want %q", got, want)
	}
	in := StartInput{Command: "hergy up demo --resume"}
	choice := staffing.ChooseStartConversation(start.Kind, true, staffing.ConversationKey{}, false,
		&staffing.ConversationSelection{Ref: selected})
	plan := checkResumeChoice(t.Context(), in, start, choice, resume, history.Previous[start.Name.String()])
	wantCommands := []string{
		"hergy up demo --resume --resume-from 'lead=" + newest + "'",
		"hergy up demo --resume --resume-from 'lead=" + older + "'",
	}
	if !slices.Equal(plan.Alternatives, wantCommands) {
		t.Errorf("up alternatives = %q, want %q", plan.Alternatives, wantCommands)
	}
}
