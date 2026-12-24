package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/statefile"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

const codexTitleNotify = `{"type":"agent-turn-complete","thread-id":"99999999-2222-3333-4444-555555555555","input-messages":["Generate a concise, single-line task title for the task"],"last-assistant-message":"test title"}`

func TestRexTurnDoneBelongsToTheInvocationBeforePlacement(t *testing.T) {
	t.Setenv(harness.EnvRexResumeToken, "")
	f := newTurnsFixture(t)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	project := projectPath(t.TempDir())
	team := fixtureDemoTeam()
	definition, _ := name.ParseDefinitionName("demo")
	gen, err := store.Reserve(team, staffingfile.LaunchInputs{Definition: definition, Project: project, TeamYAML: project,
		Workspace: staffingfile.Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd"}}, "", staffing.LaunchDown{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.NewRexAttempt(team, gen, "demo-lead", agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERGY_REX_GENERATION", gen.String())
	t.Setenv("HERGY_REX_ATTEMPT", a.ID)
	block, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	window, _ := rexid.ParseWindow("window:01a27827-3a5c-74e5-a45d-90b85942a5e0")
	t.Setenv("REX_BLOCK", block.String())
	id := "11111111-2222-3333-4444-555555555555"
	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv(harness.EnvNotifyThen, "")
	writeCodexTurnRollout(t, codexHome, id)
	input := TurnDoneInput{Team: "demo", Member: "lead", Payload: `{"type":"agent-turn-complete","thread-id":"` + id + `","last-assistant-message":"done"}`, Now: func() time.Time { return f.now }}
	if err := TurnDone(input); err != nil {
		t.Fatal(err)
	}
	title := input
	title.Payload = codexTitleNotify
	if err := TurnDone(title); err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Read(team)
	got, _ := state.RexAttempt("demo-lead")
	if err != nil || got.SessionID != id || got.BlockID != "" {
		t.Fatalf("early reference lost or bound before placement: %+v %v", got, err)
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(turnfile.LogPath(dir, "demo"))
	want := f.now.Format("15:04:05") + " Ignored turn-done for lead (agent's internal thread).\n"
	if err != nil || string(log) != want {
		t.Fatalf("title hook log = %q, %v, want %q", log, err, want)
	}
	f.w.signals = turnfile.SignalDir(dir, "demo")
	f.w.generation = gen
	if _, _, signals, _, _ := f.w.turnInputs(nil, f.now); len(signals) != 0 {
		t.Fatalf("unplaced attempt delivered: %+v", signals)
	}
	if err := store.PlaceRexAttempt(team, gen, a, window, block); err != nil {
		t.Fatal(err)
	}
	if _, _, signals, _, _ := f.w.turnInputs(nil, f.now); len(signals) != 1 {
		t.Fatalf("placed attempt lost signal: %+v", signals)
	}
	a.BlockID = block.String()
	if _, err := store.ReplaceRexAttempt(team, gen, a, "", agentkind.FromProfile("codex")); err != nil {
		t.Fatal(err)
	}
	if err := TurnDone(input); err != nil {
		t.Fatal(err)
	}
	state, _, err = store.Read(team)
	got, _ = state.RexAttempt("demo-lead")
	if err != nil || got.SessionID != "" {
		t.Fatalf("old invocation changed the replacement: %+v %v", got, err)
	}
	if signals, err := takeFixtureSignals(f.w.signals); err != nil || len(signals) != 0 {
		t.Fatalf("old invocation wrote a signal: %+v %v", signals, err)
	}
}

func TestCodexTurnDoneUsesOnlyStoredConversations(t *testing.T) {
	const original = "11111111-2222-4333-8444-555555555555"
	const current = "22222222-3333-4444-8555-666666666666"
	for _, tc := range []struct {
		name          string
		configure     func(*testing.T, string)
		wantSession   string
		wantTurnEnded bool
		reply         string
	}{
		{"internal thread", func(*testing.T, string) {}, original, false, "fixture reply"},
		{"ordinary turn", func(t *testing.T, home string) { writeCodexTurnRollout(t, home, current) }, current, true, `{"title":"a valid reply"}`},
		{"compressed rollout only", func(t *testing.T, home string) {
			path := writeCodexTurnRollout(t, home, current)
			// The hook checks file presence without opening the rollout.
			if err := os.Rename(path, path+".zst"); err != nil {
				t.Fatal(err)
			}
		}, current, true, "fixture reply"},
		{"first turn after clear", func(t *testing.T, home string) { writeCodexTurnRollout(t, home, current) }, current, true, "fixture reply"},
		{"unreadable storage", func(t *testing.T, _ string) {
			codexHome := t.TempDir()
			t.Setenv("CODEX_HOME", codexHome)
			if err := os.WriteFile(filepath.Join(codexHome, "sessions"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, original, true, "fixture reply"},
		{"missing storage directory", func(t *testing.T, _ string) {
			t.Setenv("CODEX_HOME", t.TempDir())
		}, original, true, "fixture reply"},
		{"custom Codex home", func(t *testing.T, _ string) {
			codexHome := t.TempDir()
			t.Setenv("CODEX_HOME", codexHome)
			writeCodexTurnRollout(t, codexHome, current)
		}, current, true, "fixture reply"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			home := t.TempDir()
			codexHome := filepath.Join(home, ".codex")
			t.Setenv("HOME", home)
			t.Setenv("CODEX_HOME", "")
			t.Setenv(harness.EnvNotifyThen, "")
			turnDoneAttempt(t, "lead", "codex")
			writeCodexTurnRollout(t, codexHome, original)
			dir := turnfile.SignalDir(filepath.Join(f.state, "hergy"), "demo")
			notify := func(id string) {
				t.Helper()
				payload, err := json.Marshal(map[string]string{
					"type": "agent-turn-complete", "thread-id": id, "last-assistant-message": tc.reply,
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := TurnDone(TurnDoneInput{Team: "demo", Member: "lead", Payload: string(payload), Now: fixedOpsTime}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name != "ordinary turn" {
				notify(original)
				if signals, err := takeFixtureSignals(dir); err != nil || len(signals) != 1 {
					t.Fatalf("original turn: signals = %+v, %v", signals, err)
				}
			}

			tc.configure(t, codexHome)
			notify(current)

			store, err := staffingfile.Open()
			if err != nil {
				t.Fatal(err)
			}
			run, exists, err := store.Read(fixtureDemoTeam())
			if !exists || err != nil {
				t.Fatalf("registration missing: %v", err)
			}
			attempt, exists := run.RexAttempt("demo-lead")
			if !exists || attempt.SessionID != tc.wantSession {
				t.Errorf("session = %q, want %q", attempt.SessionID, tc.wantSession)
			}
			signals, err := takeFixtureSignals(dir)
			if err != nil || (len(signals) == 1) != tc.wantTurnEnded || len(signals) > 1 {
				t.Fatalf("signals = %+v, %v, want turn ended = %t", signals, err, tc.wantTurnEnded)
			}
			if tc.wantTurnEnded && signals[0].Text != tc.reply {
				t.Fatalf("reply = %q", signals[0].Text)
			}
			log, err := os.ReadFile(turnfile.LogPath(filepath.Join(f.state, "hergy"), "demo"))
			if tc.wantTurnEnded {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("accepted turn produced a rejection log: %q, %v", log, err)
				}
			} else {
				want := fixedOpsTime().Format("15:04:05") + " Ignored turn-done for lead (agent's internal thread).\n"
				if err != nil || string(log) != want {
					t.Fatalf("rejected turn log = %q, %v, want %q", log, err, want)
				}
			}
		})
	}
}

func writeCodexTurnRollout(t *testing.T, home, id string) string {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2000", "01", "01")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-2000-01-01T00-00-00-"+id+".jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"session_meta","payload":{"id":"`+id+`"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
