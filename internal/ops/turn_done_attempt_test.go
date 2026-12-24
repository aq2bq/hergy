package ops

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

const codexTitleNotify = `{"type":"agent-turn-complete","thread-id":"99999999-2222-3333-4444-555555555555","input-messages":["Generate a concise, single-line task title for the task"],"last-assistant-message":"test title"}`

func TestRexTurnDoneBelongsToTheInvocationBeforePlacement(t *testing.T) {
	t.Setenv(harness.EnvRexResumeToken, "")
	f := newTurnsFixture(t)
	store, err := runningstate.Open()
	if err != nil {
		t.Fatal(err)
	}
	project := projectPath(t.TempDir())
	team := fixtureDemoTeam()
	definition, _ := name.ParseDefinitionName("demo")
	gen, err := store.Reserve(team, runningstate.Launch{Definition: definition, Project: project, TeamYAML: project,
		Workspace: runningstate.Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd"}}, runningstate.Generation{})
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
	dir, err := screenlog.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	f.w.signals = turns.SignalDir(dir, "demo")
	f.w.generation = gen
	if _, _, signals, _ := f.w.turnInputs(); len(signals) != 0 {
		t.Fatalf("unplaced attempt delivered: %+v", signals)
	}
	if err := store.PlaceRexAttempt(team, gen, a, window, block); err != nil {
		t.Fatal(err)
	}
	if _, _, signals, _ := f.w.turnInputs(); len(signals) != 1 {
		t.Fatalf("placed attempt lost signal: %+v", signals)
	}
	a.BlockID = block.String()
	if _, err := store.ReplaceRexAttempt(team, gen, a, agentkind.FromProfile("codex")); err != nil {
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
	if signals, err := turns.TakeSignals(f.w.signals); err != nil || len(signals) != 0 {
		t.Fatalf("old invocation wrote a signal: %+v %v", signals, err)
	}
}
