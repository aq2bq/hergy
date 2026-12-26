package display

import (
	"testing"

	"github.com/aq2bq/hergy/internal/recovery"
)

func TestRecoveryPhaseValueKeepsExistingSpelling(t *testing.T) {
	for _, tc := range []struct {
		state recovery.PhaseState
		wire  string
	}{
		{recovery.SettledPhase{}, "settled"},
		{recovery.EndedPhase{}, "ended"},
		{recovery.CheckingPhase{}, "checking"},
		{recovery.WaitingPhase{}, "waiting"},
		{recovery.RestartingPhase{}, "restarting"},
		{recovery.NeedsPersonPhase{}, "needs-person"},
		{recovery.UnknownPhase{Name: "legacy-phase"}, "legacy-phase"},
	} {
		if got := RecoveryPhaseValue(tc.state); got != tc.wire {
			t.Errorf("phase %T = %q, want %q", tc.state, got, tc.wire)
		}
	}
}
