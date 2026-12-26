package recovery

import (
	"fmt"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRecoveryTellAndExitUseTheSameDecisionForAnExitedAgent(t *testing.T) {
	ref := testAgent("original")
	launch := staffing.Restore(staffing.Registration{Ref: ref.Member.Launch,
		Invocations: map[string]staffing.Invocation{ref.Member.Name: {ID: ref.ID, Label: ref.Member.Name, Pane: ref.Pane}}})
	exit, ok := launch.ObserveAgentExit(ref)
	if !ok {
		t.Fatal("Staffing did not recognize the fixture invocation")
	}
	for _, tc := range []struct {
		phase PhaseState
		waits bool
	}{
		{CheckingPhase{}, true},
		{WaitingPhase{}, true},
		{RestartingPhase{}, true},
		{EndedPhase{}, false},
		{NeedsPersonPhase{Cause: UnknownCause{}}, false},
	} {
		t.Run(fmt.Sprintf("%T", tc.phase), func(t *testing.T) {
			record := Record{Generation: ref.Member.Launch, Instance: "current",
				Members: map[string]Phase{ref.Member.Name: {State: tc.phase, Agent: ref}}}
			tell := record.RecipientDisposition(record.Instance, ref, func() Presence { return Exited })
			disposition, issued := record.ExitDisposition(exit)
			if !issued || disposition.Agent() != ref {
				t.Fatalf("exit disposition = %+v, issued = %t", disposition, issued)
			}
			if tell != disposition || tell.ReplacementPending() != tc.waits || tell.ReplacementRuledOut() == tc.waits {
				t.Fatalf("tell decision = %+v, exit decision = %+v, want both to wait = %t",
					tell, disposition, tc.waits)
			}
		})
	}
}

func TestRecoveryNeedsHelpDistinguishesLiveExitedAndUnknownRecipients(t *testing.T) {
	ref := testAgent("original")
	record := Record{Generation: ref.Member.Launch, Instance: "current",
		Members: map[string]Phase{ref.Member.Name: {State: NeedsPersonPhase{Cause: UnknownCause{}}, Agent: ref}}}
	live := record.RecipientDisposition(record.Instance, ref, func() Presence { return Live })
	if !live.Valid() || live.Agent() != ref || !live.WaitingForPerson() {
		t.Fatalf("live needs-person decision = %+v", live)
	}
	shell := record.RecipientDisposition(record.Instance, ref, func() Presence { return Shell })
	if !shell.ReplacementRuledOut() || shell.Agent() != ref {
		t.Fatalf("shell needs-person decision = %+v", shell)
	}
	unreadable := record.RecipientDisposition(record.Instance, ref, func() Presence { return Unavailable })
	if unreadable.Valid() || unreadable.ReplacementPending() || unreadable.ReplacementRuledOut() {
		t.Fatalf("unreadable needs-person decision = %+v", unreadable)
	}

	otherInvocation := ref
	otherInvocation.ID = "replacement"
	otherGeneration := ref
	otherGeneration.Member.Launch = "other"
	for _, stale := range []staffing.AgentRef{otherInvocation, otherGeneration} {
		if got := record.RecipientDisposition(record.Instance, stale, func() Presence {
			t.Fatal("read a pane for an invocation that does not match the recovery record")
			return Exited
		}); got.Valid() {
			t.Fatalf("mismatched recipient decision = %+v", got)
		}
	}

	starting := record.Members[ref.Member.Name]
	starting.State = RestartingPhase{AwaitingReport: otherInvocation}
	record.Members[ref.Member.Name] = starting
	if got := record.RecipientDisposition(record.Instance, otherInvocation, nil); !got.ReplacementPending() || got.Agent() != otherInvocation {
		t.Fatalf("replacement awaiting a report = %+v", got)
	}
}

// Legacy phases may carry a member name without an invocation reference.
func TestRecipientDispositionRejectsAnotherLaunchEvenWithoutSavedAgent(t *testing.T) {
	current := testAgent("original")
	record := Record{Generation: current.Member.Launch, Instance: "current",
		Members: map[string]Phase{current.Member.Name: {State: WaitingPhase{}}}}
	if got := record.RecipientDisposition(record.Instance, current, nil); !got.ReplacementPending() || got.Agent() != current {
		t.Fatalf("same launch decision = %+v", got)
	}
	foreign := current
	foreign.Member.Launch = "other"
	if got := record.RecipientDisposition(record.Instance, foreign, nil); got != (RecipientDisposition{}) {
		t.Fatalf("another launch acquired the decision for %q: %+v", current.Member.Name, got)
	}
}

func TestRestoreHeldTellRetainsTheOriginalHold(t *testing.T) {
	for _, ref := range []staffing.AgentRef{testAgent("original"), {}} {
		got := RestoreHeldTell(ref)
		if got.Agent() != ref || !got.ReplacementPending() || got.WaitingForPerson() ||
			got.ReplacementRuledOut() || got.Valid() != (ref.ID != "") {
			t.Errorf("restored hold for %+v = %+v", ref, got)
		}
	}
}

func TestRecipientDispositionAfterServerChanges(t *testing.T) {
	ref := testAgent("original")
	for _, tc := range []struct {
		phase PhaseState
		hold  bool
	}{{NeedsPersonPhase{Cause: UnknownCause{}}, true}, {EndedPhase{}, false}} {
		t.Run(fmt.Sprintf("%T", tc.phase), func(t *testing.T) {
			record := Record{Generation: ref.Member.Launch, Instance: "original",
				Members: map[string]Phase{ref.Member.Name: {State: tc.phase, Agent: ref}}}
			got := record.RecipientDisposition("replacement", ref, func() Presence {
				t.Fatal("a previous server's phase does not need a pane read")
				return Unavailable
			})
			if !got.Valid() || got.Agent() != ref || got.ReplacementPending() != tc.hold ||
				got.ReplacementRuledOut() == tc.hold || got.WaitingForPerson() {
				t.Fatalf("recipient after server change = %+v, want hold = %t", got, tc.hold)
			}
		})
	}
}

func TestRecipientNeedingHelpDoesNotDecideWithoutPaneEvidence(t *testing.T) {
	ref := testAgent("original")
	record := Record{Generation: ref.Member.Launch, Instance: "current",
		Members: map[string]Phase{ref.Member.Name: {State: NeedsPersonPhase{Cause: UnknownCause{}}, Agent: ref}}}
	if got := record.RecipientDisposition(record.Instance, ref, nil); got != (RecipientDisposition{}) {
		t.Fatalf("recipient without a pane observation = %+v", got)
	}
}
