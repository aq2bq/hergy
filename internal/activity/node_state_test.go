package activity

import "testing"

func TestNodeStateWaitsForHuman(t *testing.T) {
	for _, tc := range []struct {
		state NodeState
		waits bool
	}{
		{Absent, false},
		{Idle, false},
		{Active, false},
		{Blocked, true},
		{HandedOver, true},
	} {
		if got := tc.state.WaitsForHuman(); got != tc.waits {
			t.Errorf("%v.WaitsForHuman() = %t, want %t", tc.state, got, tc.waits)
		}
	}
}
