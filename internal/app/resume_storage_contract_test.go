package app

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

func TestFindResumeAlternativesChecksNativeStorage(t *testing.T) {
	const (
		selected = "11111111-2222-4333-8444-555555555555"
		newest   = "22222222-2222-4333-8444-555555555555"
		older    = "33333333-2222-4333-8444-555555555555"
		missing  = "44444444-2222-4333-8444-555555555555"
		foreign  = "55555555-2222-4333-8444-555555555555"
	)
	root := t.TempDir()
	for _, id := range []string{selected, newest, older, foreign} {
		writeFile(t, filepath.Join(root, "projects", "workspace", id+".jsonl"), "")
	}
	start := staffing.MemberStart{Kind: agentkind.FromProfile("claude"), Env: map[string]string{"CLAUDE_CONFIG_DIR": root}}
	resume, ok := harness.Lookup(start.Kind).Resume()
	if !ok {
		t.Fatal("Claude has no native resume")
	}
	prior := []sessionlog.SessionID{
		{Agent: "claude", Value: newest}, {Agent: "codex", Value: foreign},
		{Agent: "claude", Value: missing}, {Agent: "claude", Value: older},
		{Agent: "claude", Value: newest}, {Agent: "claude", Value: selected},
	}
	for _, tt := range []struct {
		name, id     string
		check, found bool
		want         []string
	}{
		{"present selection", selected, true, true, []string{newest, older}},
		{"skip selection", selected, false, false, []string{newest, older}},
		{"missing selection", missing, true, false, []string{newest, older, selected}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, check, err := readResumeStorage(t.Context(), start, resume, prior, staffing.ConversationRef(tt.id), tt.check)
			found := check.Stored()
			if err != nil || found != tt.found || !slices.Equal(got, tt.want) {
				t.Fatalf("find = %q, selected=%t, %v, want %q, selected=%t", got, found, err, tt.want, tt.found)
			}
		})
	}
	start.Env["CLAUDE_CONFIG_DIR"] = t.TempDir()
	writeFile(t, filepath.Join(start.Env["CLAUDE_CONFIG_DIR"], "projects"), "not a directory")
	if got, check, err := readResumeStorage(t.Context(), start, resume, prior, selected, true); err == nil || check.Stored() || len(got) != 0 {
		t.Errorf("inaccessible storage = %q, selected=%t, %v", got, check.Stored(), err)
	}
}

func TestRecoveryChecksNativeStorageBeforeRestart(t *testing.T) {
	for _, tt := range []struct {
		name      string
		wantPhase recovery.PhaseState
		launches  int
	}{
		{"present", recovery.RestartingPhase{}, 1},
		{"missing", recovery.NeedsPersonPhase{}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, driver, snapshot, now := recoveryFixture(t)
			root := t.TempDir()
			r.resolved.Starts[0].Env = map[string]string{"CLAUDE_CONFIG_DIR": root}
			r.lookupResume = func(kind agentkind.Kind) (harness.Resume, bool) { return harness.Lookup(kind).Resume() }
			if tt.launches != 0 {
				writeFile(t, filepath.Join(root, "projects", "workspace", "saved-session.jsonl"), "")
			}
			if _, err := r.step(t.Context(), snapshot, now, nil); err != nil {
				t.Fatal(err)
			}
			var saved recovery.Record
			if err := recoveryfile.Load(r.watch.Path, &saved); err != nil {
				t.Fatal(err)
			}
			p := saved.Members["demo-lead"]
			if reflect.TypeOf(p.State) != reflect.TypeOf(tt.wantPhase) || p.StatusConversation("") != "saved-session" || driver.starts != tt.launches {
				t.Fatalf("persisted phase = %+v, launches = %d, want %s and %d launches", p, driver.starts, tt.wantPhase, tt.launches)
			}
			if tt.launches == 0 && p.Reason() != recovery.MissingConversation {
				t.Fatalf("missing session reason = %q, want %q", p.Reason(), recovery.MissingConversation)
			}
		})
	}
}

func TestResumeAndRecoveryHistoryUseTheMemberWorkingDirectory(t *testing.T) {
	const session = "11111111-2222-4333-8444-555555555555"
	cwd := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	start := staffing.MemberStart{
		Kind: agentkind.FromProfile("claude"), Cwd: cwd,
		Env: map[string]string{"CLAUDE_CONFIG_DIR": "member-config"},
	}
	started := time.Date(2026, 12, 23, 10, 20, 30, 0, time.UTC)
	path := filepath.Join(cwd, "member-config", "projects", "workspace", session+".jsonl")
	writeFile(t, path, `{"type":"user","sessionId":"`+session+`","timestamp":"`+started.Format(time.RFC3339)+`","message":{"content":"current turn"}}`+"\n")

	driver := harness.Lookup(start.Kind)
	resume, ok := driver.Resume()
	if !ok {
		t.Fatal("Claude has no native resume")
	}
	_, check, err := readResumeStorage(t.Context(), start, resume, nil, session, true)
	if err != nil || !check.Stored() {
		t.Fatalf("resume storage = %+v, %v", check, err)
	}
	for _, tc := range []struct {
		start time.Time
		want  bool
	}{{started, true}, {started.Add(time.Second), false}} {
		history := driver.LiveRecovery().History(harness.SessionEnvironment{Cwd: start.Cwd, Env: start.Env}, session, tc.start)
		if got, err := history.HadTurn(t.Context()); got != tc.want || err != nil {
			t.Fatalf("history at %s: had turn = %t, %v, want %t", tc.start, got, err, tc.want)
		}
	}
}
