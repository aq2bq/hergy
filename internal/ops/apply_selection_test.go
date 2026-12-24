package ops

import (
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestApplySelectionPoliciesDeduplicateAndRetainPartialRemainder(t *testing.T) {
	plan := DeliveryPlan{Apply: ApplyList{Teams: []ApplyTeam{{Team: "demo", Members: []ApplyMember{{Name: "demo-a", Short: "a"}, {Name: "demo-b", Short: "b"}}}}}, Members: map[string]PlannedMember{
		"demo-a": {Changed: true, How: staffing.Start}, "demo-b": {Changed: true, How: staffing.Cannot, WhyNot: "working"},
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
