package app

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
)

func TestRecoveryLogsOnlyReportedChanges(t *testing.T) {
	var out bytes.Buffer
	at := time.Unix(1000, 0)
	ref := staffing.AgentRef{Member: staffing.MemberRef{Launch: "launch", Name: "demo-lead"}, ID: "agent"}
	initial := recovery.Record{Members: map[string]recovery.Phase{"demo-lead": {Kind: recovery.Settled}}}
	r := turnRecovery{out: &out, watch: &recoveryfile.Watch{Record: recovery.Record{Since: at, Generation: ref.Member.Launch, Instance: "current",
		Members: map[string]recovery.Phase{"demo-lead": {Kind: recovery.Checking, Since: at, Agent: ref}}}}}
	r.logChanges(initial, nil, at)
	seen := r.watch.Record
	r.logChanges(seen, nil, at.Add(time.Second))
	r.watch.Record.Members = map[string]recovery.Phase{"demo-lead": {Kind: recovery.Settled}}
	r.logChanges(seen, nil, at.Add(40*time.Second))
	got := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(got) != 2 || got[0] != "recovery: demo-lead: recovering after the Rex restart (messages are held)" ||
		got[1] != "recovery: demo-lead is back (40s)" {
		t.Fatalf("lines = %q", got)
	}
}

func TestStatusUsesReadyObservationEvenWithARecordedRecoveryPhase(t *testing.T) {
	const member = "demo-lead"
	fixture := newTurnsFixture(t)
	fixture.register(t)
	run := teamState(t, "demo")
	agent, ok := run.Staffing().Agent(member)
	if !ok {
		t.Fatal("missing registered recipient")
	}
	record := recovery.Record{Generation: run.Generation(), Instance: "current",
		Members: map[string]recovery.Phase{member: {Kind: recovery.Checking, Agent: agent.Ref}}}
	for _, state := range []string{"idle", "done", "working"} {
		t.Run(state, func(t *testing.T) {
			input := status.Row{Name: member, Live: true, State: state}
			row := withStatusRecovery(input, record, run, nil)
			if row.Recovery != nil || row.Text() != input.Text() {
				t.Fatalf("stale recovery status for %s: %+v", state, row)
			}
		})
	}
	row := withStatusRecovery(status.Row{Name: member, Live: true}, record, run, nil)
	if row.Recovery == nil || row.Recovery.Phase != "checking" || row.Text() != "recovering after the Rex restart (messages are held)" {
		t.Fatalf("missing recovery status for a pane without status: %+v", row)
	}
}
