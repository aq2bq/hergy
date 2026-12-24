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
