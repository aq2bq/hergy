package status

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
)

func TestRexStatusKeepsStatusWordingAndUnchangedDuration(t *testing.T) {
	cases := []struct {
		raw, want string
	}{
		{"working", "working (unchanged for 3 min)"},
		{"blocked", "blocked (waiting for permission)"},
		{"idle", "idle"},
		{"done", "done"},
		{"error", "error"},
		{"", ""},
		{"future-status", "future-status"},
	}
	observations := make([]turntaking.StatusObservation, len(cases))
	for i, tc := range cases {
		observations[i] = turntaking.StatusObservation{Member: staffing.StatusMember{Name: "member-" + tc.raw, Live: true},
			Report: tc.raw, Readiness: turnrex.ReadinessOf(rexclient.ParseStatus(tc.raw))}
	}
	minutes := 3
	observations[0].UnchangedMinutes = &minutes
	rows := Rows((turntaking.StatusRoster{Members: observations}).Read(time.Time{}))
	for i, row := range rows {
		tc := cases[i]
		if row.State != tc.raw || row.Text() != tc.want {
			t.Errorf("status from %q = raw %q, text %q; want raw %q, text %q", tc.raw, row.State, row.Text(), tc.raw, tc.want)
		}
		if got := row.UnchangedMinutes; (got != nil) != (i == 0) {
			t.Errorf("unexpected unchanged timer for %q: %v", tc.raw, got)
		}
	}
	if got := rowOf(turntaking.StatusLine{Report: "blocked", Worker: true, Mark: turntaking.StatusAbsent}).Text(); got != "not running (worker)" {
		t.Errorf("absent worker = %q, want not running with the worker mark", got)
	}
}
