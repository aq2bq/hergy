package rexadapter

import (
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestMemberReadinessRequiresAUsableStatus(t *testing.T) {
	for _, tc := range []struct {
		status string
		want   staffing.MemberReadiness
	}{
		{"working", staffing.MemberWorking},
		{"blocked", staffing.MemberWaitingForPermission},
		{"idle", staffing.MemberStopped},
		{"done", staffing.MemberStopped},
		{"error", staffing.MemberUnobserved},
		{"future", staffing.MemberUnobserved},
		{"", staffing.MemberUnobserved},
	} {
		if got := MemberReadiness(rexclient.ParseStatus(tc.status)); got != tc.want {
			t.Errorf("readiness for %q = %v, want %v", tc.status, got, tc.want)
		}
	}
}

func TestApplyListAndLiveCheckRequireTheSameReadiness(t *testing.T) {
	for _, reported := range []string{"error", "future-status", "", "working", "blocked", "idle", "done"} {
		t.Run(reported, func(t *testing.T) {
			agent := Agent{Name: name.Observe("demo-member"), Status: reported}
			launch := staffing.Restore(staffing.Registration{Received: []staffing.Receipt{{Input: staffing.PromptInput{Agent: staffing.AgentRef{Member: staffing.MemberRef{Name: agent.Name.String()}}, Body: "before"}}}})
			comparison := launch.CompareApply(staffing.ApplySettings{Name: agent.Name.String()}, func(_, _ string) (*staffing.RebuiltPrompt, error) {
				return &staffing.RebuiltPrompt{Member: staffing.MemberStart{Prompt: "after"}}, nil
			}, nil)
			choice := launch.PlanApply(agent.Name.String(), comparison, true, MemberReadiness(agent.RexStatus()))
			action, block := staffing.Cannot, staffing.ApplyMemberNotReady
			if reported == "idle" || reported == "done" {
				action, block = staffing.Reprompt, staffing.ApplyUnblocked
			}
			if choice.Action() != action || choice.ApplyBlock() != block || !choice.Changed() {
				t.Fatalf("the Apply list for %q: %+v", reported, choice)
			}
			if err := agent.CheckLive(agent.Name.String()); (err == nil) != action.CanApply() {
				t.Fatalf("live check for %q = %v, want allowed=%t", reported, err, action.CanApply())
			}
		})
	}
}
