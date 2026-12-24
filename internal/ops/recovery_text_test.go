package ops

import (
	"bytes"
	"strings"
	"testing"
	"time"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/ops/internal/status"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
)

func TestRecoveryPhaseText(t *testing.T) {
	inJapanese(t)
	for _, tc := range []struct {
		phase recovery.Phase
		want  string
	}{
		{recovery.Phase{Kind: recovery.Checking}, "recovering after the Rex restart (messages are held)"},
		{recovery.Phase{Kind: recovery.Restarting, Try: 2}, "restarting (2/5) (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.MissingSession, Session: "old", Alternatives: []string{"available"}},
			"not recovered: conversation old is not in storage; found: available (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.MissingSession, Session: "old"},
			"not recovered: conversation old is not in storage (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.NoSession}, "not recovered: no conversation is recorded (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.AttemptsExhausted, Try: 5, KnowsReportsMissed: true, ReportsMissed: 5}, "not recovered: no status after 5 restarts (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.Unknown}, "not recovered: hergy cannot tell whether it is idle (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.NoObservation}, "not recovered: hergy cannot read the pane (messages are held)"},
		{recovery.Phase{Kind: recovery.Waiting, On: recovery.Draft}, "waiting to restart: unsent text in the prompt (messages are held)"},
		{recovery.Phase{Kind: recovery.Waiting, On: recovery.Background}, "waiting to restart: a background task is running (messages are held)"},
		{recovery.Phase{Kind: recovery.Waiting, On: recovery.Turn}, "waiting to restart: a turn is running (messages are held)"},
		{recovery.Phase{Kind: recovery.Waiting, On: recovery.RecentInput}, "waiting to restart: the pane was used less than 2 minutes ago (messages are held)"},
		{recovery.Phase{Kind: recovery.Settled}, ""},
		{recovery.Phase{Kind: recovery.Ended}, ""},
	} {
		if got := recoveryPhaseText(tc.phase); got != tc.want {
			t.Errorf("%+v = %q, want %q", tc.phase, got, tc.want)
		}
	}
}

func TestRecoveryExhaustedPreparationIsNotFiveRestarts(t *testing.T) {
	const want = "not recovered: recovery failed after 5 attempts (messages are held)"
	for _, known := range []bool{false, true} {
		phase := recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.AttemptsExhausted,
			Try: 5, KnowsReportsMissed: known}
		if got := recoveryPhaseText(phase); got != want {
			t.Fatalf("recovery message = %q, want %q", got, want)
		}
	}
}

func TestRecoveryLogsOnlyReportedChanges(t *testing.T) {
	var out bytes.Buffer
	at := time.Unix(1000, 0)
	initial := recovery.Record{Members: map[string]recovery.Phase{"demo-lead": {Kind: recovery.Settled}}}
	r := turnRecovery{out: &out, watch: &recoveryfile.Watch{Record: recovery.Record{Since: at, Members: map[string]recovery.Phase{"demo-lead": {Kind: recovery.Checking, Since: at}}}}}
	r.logChanges(initial, at)
	seen := r.watch.Record
	r.logChanges(seen, at.Add(time.Second))
	r.watch.Record.Members = map[string]recovery.Phase{"demo-lead": {Kind: recovery.Settled}}
	r.logChanges(seen, at.Add(40*time.Second))
	got := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(got) != 2 || got[0] != "recovery: demo-lead: recovering after the Rex restart (messages are held)" ||
		got[1] != "recovery: demo-lead is back (40s)" {
		t.Fatalf("lines = %q", got)
	}
}

func TestStatusUsesReadyObservationEvenWithARecordedRecoveryPhase(t *testing.T) {
	const member = "demo-lead"
	record := recovery.Record{Members: map[string]recovery.Phase{member: {Kind: recovery.Checking}}}
	for _, state := range []string{"idle", "done", "working"} {
		t.Run(state, func(t *testing.T) {
			input := status.Row{Name: member, Live: true, State: state}
			row := withStatusRecovery(input, record, staffingfile.Reading{})
			if row.Recovery != nil || row.Text() != input.Text() {
				t.Fatalf("stale recovery status for %s: %+v", state, row)
			}
		})
	}
	row := withStatusRecovery(status.Row{Name: member, Live: true}, record, staffingfile.Reading{})
	if row.Recovery == nil || row.Recovery.Phase != "checking" || row.Text() != "recovering after the Rex restart (messages are held)" {
		t.Fatalf("missing recovery status for a pane without status: %+v", row)
	}
}
