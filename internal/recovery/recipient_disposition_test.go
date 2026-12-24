package recovery

import (
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRecoveryTellAndExitDisagreeWhenAnExitedAgentNeedsHelp(t *testing.T) {
	ref := testAgent("original")
	launch := staffing.Restore(staffing.Registration{Ref: ref.Member.Launch,
		Invocations: map[string]staffing.Invocation{ref.Member.Name: {ID: ref.ID, Label: ref.Member.Name, Pane: ref.Pane}}})
	exit, ok := launch.ObserveAgentExit(ref)
	if !ok {
		t.Fatal("Staffing did not recognize the fixture invocation")
	}
	for _, tc := range []struct {
		phase     Kind
		tellHolds bool
		exitWaits bool
	}{
		{Checking, true, true},
		{Waiting, true, true},
		{Restarting, true, true},
		{Ended, false, false},
		{NeedsPerson, true, false},
	} {
		t.Run(string(tc.phase), func(t *testing.T) {
			record := Record{Generation: ref.Member.Launch, Instance: "current",
				Members: map[string]Phase{ref.Member.Name: {Kind: tc.phase, Agent: ref}}}
			tellHolds := record.Pending(ref.Member.Launch, record.Instance, ref.Member.Name)
			disposition, issued := record.ExitDisposition(exit)
			if !issued || disposition.Agent() != ref {
				t.Fatalf("exit disposition = %+v, issued = %t", disposition, issued)
			}
			if tellHolds != tc.tellHolds || disposition.ReplacementPending() != tc.exitWaits {
				t.Fatalf("tell holds = %t, exit waits = %t, want %t and %t",
					tellHolds, disposition.ReplacementPending(), tc.tellHolds, tc.exitWaits)
			}
		})
	}
}
