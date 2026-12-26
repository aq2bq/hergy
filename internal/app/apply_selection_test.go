package app

import (
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestApplySelectionPoliciesDeduplicateAndRetainPartialRemainder(t *testing.T) {
	launch := staffing.Restore(staffing.Registration{Received: []staffing.Receipt{{Input: staffing.PromptInput{Agent: staffing.AgentRef{Member: staffing.MemberRef{Name: "demo-b"}}}}}})
	start := launch.CompareApply(staffing.ApplySettings{Name: "demo-a"}, nil, nil)
	plan := DeliveryPlan{Apply: ApplyList{Instances: []ApplyInstance{{Instance: "demo", Members: []ApplyMember{{Name: "demo-a", Short: "a"}, {Name: "demo-b", Short: "b"}}}}}, Members: map[string]PlannedMember{
		"demo-a": {Plan: launch.PlanApply("demo-a", start, false, staffing.MemberUnobserved)}, "demo-b": {Plan: launch.PlanApply("demo-b", staffing.ApplyComparison{}, true, staffing.MemberStopped), WhyNot: "working"},
	}}
	strict, err := selectApply(plan, staffing.ApplySelectionInput{Policy: staffing.RequireWholeSelection, Names: []string{"demo-a", "demo-a", "demo-b", "demo-b"}})
	if err != nil || len(strict.Selected) != 1 || len(strict.Refusals) != 1 {
		t.Fatalf("strict: %+v, %v", strict, err)
	}
	partial, err := selectApply(plan, staffing.ApplySelectionInput{Policy: staffing.ContinueAvailable})
	if err != nil || len(partial.Selected) != 1 || len(partial.Remaining) != 1 || len(partial.Refusals) != 0 {
		t.Fatalf("partial: %+v, %v", partial, err)
	}
}
