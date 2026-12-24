package staffing

import (
	"errors"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestRecoveryConversationUsesChosenThenReportedThenSelected(t *testing.T) {
	selected := Conversation{Selected: ConversationSelection{Ref: "selected"}}
	reported := selected
	reported.Reported = "reported"
	for _, tc := range []struct {
		name                     string
		conversation             Conversation
		observed                 ResumeObservation
		wantActive, wantRecovery ConversationRef
	}{
		{name: "no evidence"},
		{name: "selected until the invocation reports", conversation: selected, wantActive: "selected", wantRecovery: "selected"},
		{name: "reported after selection", conversation: reported, wantActive: "reported", wantRecovery: "reported"},
		{name: "Rex chosen takes precedence", conversation: reported, observed: ResumeObservation{Chosen: "chosen"}, wantActive: "reported", wantRecovery: "chosen"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.conversation.Active(); got != tc.wantActive {
				t.Errorf("active conversation = %q, want %q", got, tc.wantActive)
			}
			if got, err := tc.conversation.ForRecovery(tc.observed); err != nil || got != tc.wantRecovery {
				t.Errorf("recovery conversation = %q, %v, want %q", got, err, tc.wantRecovery)
			}
		})
	}
	failed := errors.New("Rex read failed")
	if got, err := reported.ForRecovery(ResumeObservation{Chosen: "chosen", ReadError: failed}); got != "" || !errors.Is(err, failed) {
		t.Fatalf("failed Rex read returned %q, %v", got, err)
	}
}

func TestReplacementSettlesAfterPlacementAndRetainsTheHire(t *testing.T) {
	kind := agentkind.FromProfile("codex")
	worker := Hire{Name: "demo-worker", Time: time.Unix(10, 0)}
	l := Restore(Registration{Ref: "run", Hires: []Hire{worker}, Invocations: map[string]Invocation{
		worker.Name: {Label: worker.Name, ID: "old", Pane: "old-pane", Kind: kind},
	}})
	old, _ := l.Agent(worker.Name)
	request, requestErr := l.RequestReplacement(old.Ref, "")
	if requestErr != nil {
		t.Fatal("no request for the registered worker")
	}
	next, err := l.BeginReplacement(request, "next", kind)
	if err != nil {
		t.Fatal(err)
	}
	if exchange := l.Registration().Replacements[worker.Name]; exchange.Stage != ReplacingPane || exchange.Previous.ID != old.Ref.ID {
		t.Fatalf("replacement after reservation = %+v", exchange)
	}
	if _, err := l.ReplacementClosed(old.Ref, Closed); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("old agent settled an unplaced replacement: %v", err)
	}
	signal := TurnDoneSignal{Launch: "run", Label: worker.Name, ID: next.ID, Pane: "next-pane"}
	if accepted, result := l.AcceptTurnDone(signal); accepted.Valid() || result != AwaitingPlacement {
		t.Fatalf("early hook = %+v, %v", accepted, result)
	}
	next.Resume = ConversationSelection{Ref: "selected"}
	if err := l.Place(next, "window", "next-pane", ""); err != nil {
		t.Fatal(err)
	}
	current, ok := l.Agent(worker.Name)
	if !ok || current.Ref.Member.Hire != worker.Ref() || current.Ref == old.Ref {
		t.Fatalf("worker registration = %+v, want a new agent under hire %+v", current, worker.Ref())
	}
	outcome, err := l.ReplacementClosed(current.Ref, Closed)
	if err != nil || outcome.Current() != current.Ref || outcome.Replacement().Stage != Replaced || len(l.Registration().Replacements) != 0 {
		t.Fatalf("replacement = %+v, %v", outcome, err)
	}
	if got := current.Conversation.Active(); got != "selected" {
		t.Fatalf("selected conversation = %q, want selected", got)
	}
	if accepted, result := l.AcceptTurnDone(signal); accepted.Agent() != current.Ref || result != SignalAccepted {
		t.Fatalf("placed invocation hook = %+v, %v", accepted, result)
	}
	if _, err := l.RequestReplacement(current.Ref, ""); err != nil {
		t.Fatal("completed replacement still blocks the next replacement")
	}
}

func TestPlanApplyUsesEnvironmentReadinessAndStartInOrder(t *testing.T) {
	for _, tc := range []struct {
		name                             string
		readiness                        MemberReadiness
		startChanged, environmentChanged bool
		action                           Action
		block                            ApplyBlock
	}{
		{"environment blocks even a new start", MemberStopped, true, true, Cannot, ApplyEnvironmentChanged},
		{"working member keeps its invocation", MemberWorking, true, false, Cannot, ApplyMemberNotReady},
		{"permission question remains pending", MemberWaitingForPermission, false, false, Cannot, ApplyMemberNotReady},
		{"unobserved member is not ready", MemberUnobserved, false, false, Cannot, ApplyMemberNotReady},
		{"stopped member with a changed start", MemberStopped, true, false, Refresh, ApplyUnblocked},
		{"stopped member with the same start", MemberStopped, false, false, Reprompt, ApplyUnblocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := planApply(applySituation{defined: true, live: true, readiness: tc.readiness, startChanged: tc.startChanged, environmentChanged: tc.environmentChanged})
			if plan.Action() != tc.action || plan.ApplyBlock() != tc.block {
				t.Fatalf("plan = %v / %v, want %v / %v", plan.Action(), plan.ApplyBlock(), tc.action, tc.block)
			}
		})
	}
}
