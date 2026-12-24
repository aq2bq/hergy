package rexadapter

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestReadPaneKeepsRexStatusMeaning(t *testing.T) {
	for _, tc := range []struct {
		status string
		want   turntaking.Readiness
	}{
		{"working", turntaking.Working},
		{"blocked", turntaking.WaitingForPermission},
		{"idle", turntaking.Idle},
		{"done", turntaking.Done},
		{"error", turntaking.Unknown},
		{"", turntaking.Unknown},
		{"new-status", turntaking.Unknown},
		{"WORKING", turntaking.Unknown},
	} {
		got := ReadPane(staffing.AgentRef{}, rexclient.ParseStatus(tc.status), 1, time.Time{}, false)
		if got.Readiness != tc.want {
			t.Errorf("Rex status %q gave readiness %v, want %v", tc.status, got.Readiness, tc.want)
		}
	}
}
