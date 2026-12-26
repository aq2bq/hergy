package staffing

import "testing"

func TestApplySituationKeepsRosterAndConversationDecisionsTogether(t *testing.T) {
	for _, tc := range []struct {
		name          string
		read          applySituation
		action        Action
		block         ApplyBlock
		changed, lost bool
	}{
		{"absent member", applySituation{defined: true}, Start, ApplyUnblocked, true, false},
		{"removed member with a receipt", applySituation{live: true, hasReceipt: true}, Cannot, ApplyMemberRemoved, true, false},
		{"worker without a member receipt", applySituation{live: true}, Cannot, ApplyUnblocked, false, false},
		{"start drift for a stopped member", applySituation{defined: true, live: true, readiness: MemberStopped, startChanged: true}, Refresh, ApplyUnblocked, true, true},
		{"environment drift takes precedence", applySituation{defined: true, live: true, readiness: MemberStopped, startChanged: true, environmentChanged: true}, Cannot, ApplyEnvironmentChanged, true, false},
		{"working member with start drift", applySituation{defined: true, live: true, readiness: MemberWorking, startChanged: true}, Cannot, ApplyMemberNotReady, true, false},
		{"working member without drift", applySituation{defined: true, live: true, readiness: MemberWorking}, Cannot, ApplyMemberNotReady, false, false},
		{"prompt drift for a stopped member", applySituation{defined: true, live: true, readiness: MemberStopped, promptChanged: true}, Reprompt, ApplyUnblocked, true, false},
		{"prompt drift without a usable status", applySituation{defined: true, live: true, readiness: MemberUnobserved, promptChanged: true}, Cannot, ApplyMemberNotReady, true, false},
		{"stopped member without drift", applySituation{defined: true, live: true, readiness: MemberStopped}, Reprompt, ApplyUnblocked, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := planApply(tc.read)
			if got.Action() != tc.action || got.ApplyBlock() != tc.block ||
				got.Changed() != tc.changed || got.ConversationLost() != tc.lost {
				t.Fatalf("plan = %+v, lost = %t, want action=%v block=%v changed=%t lost=%t",
					got, got.ConversationLost(), tc.action, tc.block, tc.changed, tc.lost)
			}
		})
	}
}

func TestZeroApplyComparisonCannotInventAnApplyAction(t *testing.T) {
	launch := Restore(Registration{Received: []Receipt{{Input: PromptInput{Agent: AgentRef{Member: MemberRef{Name: "demo-removed"}}}}}})
	for _, tc := range []struct {
		name    string
		live    bool
		removed bool
	}{
		{"demo-unknown", false, false},
		{"demo-worker", true, false},
		{"demo-removed", false, false},
		{"demo-removed", true, true},
	} {
		got := launch.PlanApply(tc.name, ApplyComparison{}, tc.live, MemberStopped)
		if got.Action() != Cannot || got.Changed() != tc.removed ||
			(got.ApplyBlock() == ApplyMemberRemoved) != tc.removed || len(got.Changes()) != 0 {
			t.Errorf("%s live=%t: %+v", tc.name, tc.live, got)
		}
	}
}

func TestLaunchPlansFromItsLatestReceiptAndCurrentObservation(t *testing.T) {
	const member = "demo-lead"
	launch := Restore(Registration{Received: []Receipt{
		{Input: PromptInput{Agent: AgentRef{Member: MemberRef{Name: member}}, Body: "earlier", Start: "wrong"}},
		{Input: PromptInput{Agent: AgentRef{Member: MemberRef{Name: member}}, Body: "old", Start: "before", Executable: "hergy", Lang: "ja"}},
	}})
	current := launch.CompareApply(ApplySettings{Name: member, Start: "after", Env: "unused"},
		func(command, language string) (*RebuiltPrompt, error) {
			if command != "hergy" || language != "ja" {
				t.Errorf("rebuild context = %q, %q", command, language)
			}
			return &RebuiltPrompt{Member: MemberStart{Prompt: "new"}}, nil
		}, nil)

	stopped := launch.PlanApply(member, current, true, MemberStopped)
	changes := stopped.Changes()
	if stopped.Action() != Refresh || !stopped.HasLegacyReceipt() ||
		len(changes) != 2 || changes[0] != (PromptTextChanged{}) || changes[1] != (StartCommandChanged{}) {
		t.Fatalf("stopped plan = %+v, changes = %+v", stopped, changes)
	}
	changes[0] = PaneEnvironmentChanged{}
	if stopped.Changes()[0] != (PromptTextChanged{}) {
		t.Fatal("caller modified the stored comparison via a plan")
	}
	if got := launch.PlanApply(member, current, true, MemberWorking); got.Action() != Cannot || got.ApplyBlock() != ApplyMemberNotReady {
		t.Errorf("busy plan = %+v", got)
	}
	if got := launch.PlanApply(member, current, false, MemberUnobserved); got.Action() != Start || got.HasLegacyReceipt() || len(got.Changes()) != 0 {
		t.Errorf("absent plan = %+v", got)
	}
}

func TestLaunchApplyWithoutReceiptHasNoDrift(t *testing.T) {
	const member = "demo-lead"
	launch := Restore(Registration{Received: []Receipt{
		{Input: PromptInput{Agent: AgentRef{Member: MemberRef{Name: "demo-builder"}}, Body: "other prompt", Start: "other start", Env: "other env"}},
	}})
	current := launch.CompareApply(ApplySettings{Name: member, Start: "current start", Env: "current env"},
		func(_, _ string) (*RebuiltPrompt, error) {
			t.Fatal("rebuilt the prompt without a receipt for this member")
			return nil, nil
		}, nil)

	plan := launch.PlanApply(member, current, true, MemberStopped)
	if plan.Changed() || plan.Action() != Reprompt || plan.HasLegacyReceipt() || len(plan.Changes()) != 0 {
		t.Fatalf("plan without a receipt = %+v, want a defined member with no drift", plan)
	}
}
