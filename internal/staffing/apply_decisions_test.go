package staffing

import (
	"slices"
	"testing"
)

func TestSelectApplyResolvesNamesAndKeepsTheChosenOrder(t *testing.T) {
	candidates := map[string]ApplyCandidate{
		"a-lead": {Instance: "a", Name: "a-lead", Short: "lead", Plan: Plan{changed: true, action: Reprompt}},
		"b-lead": {Instance: "b", Name: "b-lead", Short: "lead", Plan: Plan{changed: true, action: Reprompt}},
		"a-paid": {Instance: "a", Name: "a-paid", Short: "paid", Plan: Plan{changed: true}},
		"a-idle": {Instance: "a", Name: "a-idle", Short: "idle"},
	}
	listed := []ApplyListing{{Instance: "a", Members: []string{"a-paid", "a-lead"}}, {Instance: "b", Members: []string{"b-lead"}}}
	got := SelectApply(candidates, listed, ApplySelectionInput{Instance: "a", Names: []string{"lead", "paid"}})
	if !slices.Equal(got.Selected, []string{"a-lead"}) || !slices.Equal(got.Remaining, []string{"a-paid"}) || !slices.Equal(got.Listings, []int{0}) {
		t.Fatalf("partial selection = %+v", got)
	}
	got = SelectApply(candidates, listed, ApplySelectionInput{Names: []string{"lead"}})
	if got.Invalid.Cause != ApplyAmbiguousMember || !slices.Equal(got.Invalid.Instances, []string{"a", "b"}) {
		t.Fatalf("ambiguous selection = %+v", got)
	}
	got = SelectApply(candidates, listed, ApplySelectionInput{
		Policy: RequireWholeSelection, Names: []string{"b-lead", "a-paid", "unknown", "a-idle", "a-paid", "a-lead"},
	})
	want := []ApplyRefusalCause{ApplyUnavailableMember, ApplyUnknownMember, ApplyUnchangedMember}
	if !slices.Equal(got.Selected, []string{"b-lead", "a-lead"}) || len(got.Refusals) != len(want) {
		t.Fatalf("whole selection = %+v", got)
	}
	for i, cause := range want {
		if got.Refusals[i].Cause != cause {
			t.Errorf("refusal %d = %+v, want %v", i, got.Refusals[i], cause)
		}
	}
}

func TestApplyPlanExpiresWhenGenerationOrTopologyChanges(t *testing.T) {
	planned := Restore(Registration{Ref: "run", Topology: &Topology{Base: "base", Edited: "edit"}})
	for _, tc := range []struct {
		name    string
		current *Launch
		want    bool
	}{
		{"same facts", Restore(planned.Registration()), true},
		{"new launch", Restore(Registration{Ref: "other", Topology: &Topology{Base: "base", Edited: "edit"}}), false},
		{"changed topology", Restore(Registration{Ref: "run", Topology: &Topology{Base: "base", Edited: "other"}}), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.current.HoldsApplyPlan(planned); got != tc.want {
				t.Errorf("holds apply plan = %t, want %t", got, tc.want)
			}
		})
	}
	if planned.HoldsApplyPlan(nil) {
		t.Fatal("missing plan accepted")
	}
}

func TestPlacementStartsOnlyWhenAllowedAndNoPaneExists(t *testing.T) {
	for _, tc := range []struct {
		pane  PaneRef
		allow bool
		want  Action
	}{{"", false, Cannot}, {"", true, Start}, {"pane", false, Refresh}} {
		got := PlacementAction(tc.pane, tc.allow)
		if got != tc.want || got.CanApply() != (tc.want != Cannot) {
			t.Errorf("placement with pane %q, allow %t = %v, want %v", tc.pane, tc.allow, got, tc.want)
		}
	}
}

func TestChangedWorkerProfilesUseOnlyTheMatchingSavedSlot(t *testing.T) {
	launch := Restore(Registration{WorkerProfilesAtLaunch: []WorkerProfileAtLaunch{
		{From: "lead", Purpose: "review", Profile: "old", Start: "cmd", Env: "env"},
		{From: "lead", Purpose: "check", Profile: "same", Start: "cmd", Env: "env"},
	}})
	current := []WorkerProfileReading{
		{From: "other", Purpose: "review", Profile: "new"},
		{From: "lead", Purpose: "review", Profile: "new", Start: "cmd", Env: "env"},
		{From: "lead", Purpose: "check", Profile: "same", Start: "cmd", Env: "env"},
	}
	if got := launch.ChangedWorkerProfiles(current); !slices.Equal(got, []string{"review"}) {
		t.Errorf("changed worker profiles = %q, want review", got)
	}
}
