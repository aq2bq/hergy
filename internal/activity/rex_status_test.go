package activity

import "testing"

func TestRexStatusKeepsActivityNodeState(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want NodeState
	}{
		{"working", Active},
		{"blocked", Blocked},
		{"idle", Idle},
		{"done", Idle},
		{"error", Idle},
		{"", Idle},
		{"future-status", Idle},
	} {
		if got := stateOf(tc.raw); got != tc.want {
			t.Errorf("node state from %q = %v, want %v", tc.raw, got, tc.want)
		}
	}
}
