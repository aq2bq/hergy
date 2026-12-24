package ops

import (
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/ops/internal/team"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestUnreadInventoryRetainsTurnInputs(t *testing.T) {
	f := newTurnsFixture(t)
	f.w.signals, f.w.tells = t.TempDir(), t.TempDir()
	if err := turnfile.WriteSignal(f.w.signals, turnfile.Signal{Member: "lead", At: f.now}); err != nil {
		t.Fatal(err)
	}
	if err := turnfile.WriteTell(f.w.tells, turnfile.Tell{From: "lead", To: "dev", At: f.now}); err != nil {
		t.Fatal(err)
	}
	f.w.read = func() ([]team.Tab, []staffingrex.Agent, bool, error) {
		return nil, nil, false, errors.New("directory unavailable")
	}
	f.w.tick()
	signals, err := turnfile.TakeSignals(f.w.signals)
	if err != nil || len(signals) != 1 {
		t.Fatalf("lost the signal: %v, %v", signals, err)
	}
	tells, err := turnfile.TakeTells(f.w.tells)
	if err != nil || len(tells) != 1 {
		t.Fatalf("lost the tell: %v, %v", tells, err)
	}
}

func TestModelImportFailureRetainsTurnInputs(t *testing.T) {
	f := newTurnsFixture(t)
	registered := f.register(t)
	if err := turnfile.WriteLegacy(f.w.watch.Path, &turnfile.LegacyState{Team: "another-team", Holder: "human"}); err != nil {
		t.Fatal(err)
	}
	if err := f.w.load(); err != nil {
		t.Fatal(err)
	}
	tell := turnfile.Tell{From: "builder", To: "lead", At: f.now, Body: "pending input"}
	if err := turnfile.WriteTell(f.w.tells, tell); err != nil {
		t.Fatal(err)
	}
	signal := turnfile.Signal{Member: "lead", At: f.now, Source: "codex", Text: "pending reply",
		Generation: f.w.generation.String(), Block: registered.BlockID, Attempt: registered.ID}
	if err := turnfile.WriteSignal(f.w.signals, signal); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	if f.w.watch.Team() != nil {
		t.Fatal("the file for a different team was imported")
	}
	signals, err := turnfile.TakeSignals(f.w.signals)
	if err != nil || len(signals) != 1 || signals[0].Text != signal.Text {
		t.Fatalf("lost the signal: %v, %v", signals, err)
	}
	tells, err := turnfile.TakeTells(f.w.tells)
	if err != nil || len(tells) != 1 || tells[0].Body != tell.Body {
		t.Fatalf("lost the tell: %v, %v", tells, err)
	}
}
