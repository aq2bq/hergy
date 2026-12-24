package rexadapter

import (
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestMemberReadinessKeepsStoppedFallback(t *testing.T) {
	for _, tc := range []struct {
		status string
		want   staffing.MemberReadiness
	}{
		{"working", staffing.MemberWorking},
		{"blocked", staffing.MemberWaitingForPermission},
		{"idle", staffing.MemberStopped},
		{"done", staffing.MemberStopped},
		{"error", staffing.MemberStopped},
		{"future", staffing.MemberStopped},
		{"", staffing.MemberStopped},
	} {
		if got := MemberReadiness(tc.status); got != tc.want {
			t.Errorf("readiness for %q = %v, want %v", tc.status, got, tc.want)
		}
	}
}

func TestApplyCanListAPromptThatLiveCheckRefuses(t *testing.T) {
	for _, reported := range []string{"error", "future-status", ""} {
		t.Run(reported, func(t *testing.T) {
			agent := Agent{Name: name.Observe("demo-member"), Status: reported}
			choice := staffing.PlanApply(staffing.ApplySituation{
				Defined: true, Live: true, PromptChanged: true, Readiness: MemberReadiness(agent.Status),
			})
			if choice.Action() != staffing.Reprompt || !choice.Changed() || !choice.Action().CanApply() {
				t.Fatalf("the Apply list for %q changed: %+v", reported, choice)
			}
			if err := agent.CheckLive(agent.Name.String()); err == nil {
				t.Fatalf("live check accepted %q", reported)
			}
		})
	}
}
