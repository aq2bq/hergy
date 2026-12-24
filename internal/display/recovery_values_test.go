package display

import (
	"testing"

	"github.com/aq2bq/hergy/internal/recovery"
)

func TestRecoveryPhaseValueKeepsExistingSpelling(t *testing.T) {
	for _, tc := range []struct {
		kind recovery.Kind
		wire string
	}{
		{"", ""},
		{recovery.Settled, "settled"},
		{recovery.Ended, "ended"},
		{recovery.Checking, "checking"},
		{recovery.Waiting, "waiting"},
		{recovery.Restarting, "restarting"},
		{recovery.NeedsPerson, "needs-person"},
		{"legacy-phase", "legacy-phase"},
	} {
		if got := RecoveryPhaseValue(tc.kind); got != tc.wire {
			t.Errorf("phase %q = %q, want %q", tc.kind, got, tc.wire)
		}
	}
}
