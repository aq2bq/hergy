package rexadapter

import (
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestMemberReadinessKeepsStoppedFallback(t *testing.T) {
	for _, tc := range []struct {
		status string
		want   staffing.MemberReadiness
	}{
		{"working", staffing.MemberWorking},
		{"blocked", staffing.MemberWaitingForPermission},
		{"idle", staffing.MemberStopped},
		{"done", staffing.MemberStopped},
		{"error", staffing.MemberStopped},
		{"future", staffing.MemberStopped},
		{"", staffing.MemberStopped},
	} {
		if got := MemberReadiness(tc.status); got != tc.want {
			t.Errorf("readiness for %q = %v, want %v", tc.status, got, tc.want)
		}
	}
}
