package staffing

import "testing"

func TestApplySituationKeepsRosterAndConversationDecisionsTogether(t *testing.T) {
	for _, tc := range []struct {
		name          string
		read          ApplySituation
		action        Action
		block         ApplyBlock
		changed, lost bool
	}{
		{"absent member", ApplySituation{Defined: true}, Start, ApplyUnblocked, true, false},
		{"removed member with a receipt", ApplySituation{Live: true, HasReceipt: true}, Cannot, ApplyMemberRemoved, true, false},
		{"worker without a member receipt", ApplySituation{Live: true}, Cannot, ApplyUnblocked, false, false},
		{"start drift for a stopped member", ApplySituation{Defined: true, Live: true, Readiness: MemberStopped, StartChanged: true}, Refresh, ApplyUnblocked, true, true},
		{"environment drift takes precedence", ApplySituation{Defined: true, Live: true, Readiness: MemberStopped, StartChanged: true, EnvironmentChanged: true}, Cannot, ApplyEnvironmentChanged, true, false},
		{"working member with start drift", ApplySituation{Defined: true, Live: true, Readiness: MemberWorking, StartChanged: true}, Cannot, ApplyMemberNotReady, true, false},
		{"working member without drift", ApplySituation{Defined: true, Live: true, Readiness: MemberWorking}, Cannot, ApplyMemberNotReady, false, false},
		{"prompt drift for a stopped member", ApplySituation{Defined: true, Live: true, Readiness: MemberStopped, PromptChanged: true}, Reprompt, ApplyUnblocked, true, false},
		{"prompt drift without a usable status", ApplySituation{Defined: true, Live: true, Readiness: MemberUnobserved, PromptChanged: true}, Cannot, ApplyMemberNotReady, true, false},
		{"stopped member without drift", ApplySituation{Defined: true, Live: true, Readiness: MemberStopped}, Reprompt, ApplyUnblocked, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := PlanApply(tc.read)
			if got.Action() != tc.action || got.ApplyBlock() != tc.block ||
				got.Changed() != tc.changed || got.ConversationLost() != tc.lost {
				t.Fatalf("plan = %+v, lost = %t, want action=%v block=%v changed=%t lost=%t",
					got, got.ConversationLost(), tc.action, tc.block, tc.changed, tc.lost)
			}
		})
	}
}
