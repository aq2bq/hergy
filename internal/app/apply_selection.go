package app

import (
	"errors"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

// ApplyLeft is a changed member that the partial-selection policy leaves alone.
type ApplyLeft struct {
	Member  PlannedMember
	WhyLeft string
}

// ApplySelection is the validated input for an apply and its unapplied remainder.
type ApplySelection struct {
	Selected  []PlannedMember
	Remaining []ApplyLeft
	Broken    []ApplyInstance
	Refusals  []string
}

// selectApply projects the Staffing selection and its reasons for the command.
func selectApply(plan DeliveryPlan, in staffing.ApplySelectionInput) (ApplySelection, error) {
	candidates := make(map[string]staffing.ApplyCandidate, len(plan.Members))
	for name, member := range plan.Members {
		candidates[name] = staffing.ApplyCandidate{Instance: member.Instance.Name.String(),
			Name: member.Start.Name.String(), Short: member.Start.Short.String(),
			Plan: member.Plan}
	}
	listed := make([]staffing.ApplyListing, 0, len(plan.Apply.Instances))
	for _, teamInstance := range plan.Apply.Instances {
		listing := staffing.ApplyListing{Instance: teamInstance.Instance, Members: make([]string, 0, len(teamInstance.Members))}
		for _, member := range teamInstance.Members {
			listing.Members = append(listing.Members, member.Name)
		}
		listed = append(listed, listing)
	}

	selected := staffing.SelectApply(candidates, listed, in)
	var out ApplySelection
	if selected.Invalid.Cause != 0 {
		return out, errors.New(applyRefusalText(selected.Invalid, plan))
	}
	for _, name := range selected.Selected {
		out.Selected = append(out.Selected, plan.Members[name])
	}
	for _, name := range selected.Remaining {
		member := plan.Members[name]
		why := member.WhyNot
		if why == "" {
			why = i18n.Tf("apply.refused_state", member.Start.Short.String())
		}
		out.Remaining = append(out.Remaining, ApplyLeft{Member: member, WhyLeft: why})
	}
	for _, i := range selected.Listings {
		row := plan.Apply.Instances[i]
		if row.Error != "" {
			out.Broken = append(out.Broken, row)
		}
	}
	for _, refusal := range selected.Refusals {
		out.Refusals = append(out.Refusals, applyRefusalText(refusal, plan))
	}
	return out, nil
}

func applyRefusalText(refusal staffing.ApplyRefusal, plan DeliveryPlan) string {
	switch refusal.Cause {
	case staffing.ApplyNothingSelected:
		return i18n.T("apply.none_selected")
	case staffing.ApplyUnknownMember:
		return i18n.Tf("apply.refused_unknown", refusal.Name)
	case staffing.ApplyUnchangedMember:
		return i18n.Tf("apply.no_change", refusal.Name)
	case staffing.ApplyAmbiguousMember:
		return i18n.Tf("error.need_running_team", strings.Join(refusal.Instances, i18n.T("list.separator")))
	case staffing.ApplyUnavailableMember:
		return plan.Members[refusal.Name].WhyNot
	default:
		return ""
	}
}

func (s ApplySelection) batches() []staffing.ApplyBatch {
	candidates := make([]staffing.ApplyCandidate, len(s.Selected))
	for i, member := range s.Selected {
		candidates[i] = staffing.ApplyCandidate{Instance: member.Instance.Name.String(), Plan: member.Plan}
	}
	return staffing.ApplyBatches(candidates)
}

// Instances is the complete set reserved and cancelled by this selection.
func (s ApplySelection) Instances() []string {
	var out []string
	for _, batch := range s.batches() {
		out = append(out, batch.Instance)
	}
	return out
}

// Groups reads the selected members grouped in their reporting order.
func (s ApplySelection) Groups() [][]PlannedMember {
	var out [][]PlannedMember
	for _, batch := range s.batches() {
		out = append(out, s.membersAt(batch.Members))
	}
	return out
}

func (s ApplySelection) membersAt(indexes []int) []PlannedMember {
	out := make([]PlannedMember, len(indexes))
	for i, index := range indexes {
		out[i] = s.Selected[index]
	}
	return out
}
