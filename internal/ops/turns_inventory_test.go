package ops

import (
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/ops/internal/protocol"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

func TestUnreadInventoryRetainsTurnInputs(t *testing.T) {
	f := newTurnsFixture(t)
	f.w.signals, f.w.tells = t.TempDir(), t.TempDir()
	if err := turns.WriteSignal(f.w.signals, turns.Signal{Member: "lead", At: f.now}); err != nil {
		t.Fatal(err)
	}
	if err := turns.WriteTell(f.w.tells, turns.Tell{From: "lead", To: "dev", At: f.now}); err != nil {
		t.Fatal(err)
	}
	f.w.read = func() ([]team.Tab, []protocol.Agent, bool, error) {
		return nil, nil, false, errors.New("directory unavailable")
	}
	f.w.tick()
	signals, err := turns.TakeSignals(f.w.signals)
	if err != nil || len(signals) != 1 {
		t.Fatalf("lost the signal: %v, %v", signals, err)
	}
	tells, err := turns.TakeTells(f.w.tells)
	if err != nil || len(tells) != 1 {
		t.Fatalf("lost the tell: %v, %v", tells, err)
	}
}
