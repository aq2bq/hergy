package staffing

import "slices"

// ApplyPolicy determines whether the operation can run only its available members.
type ApplyPolicy uint8

// Apply selection policies.
const (
	ContinueAvailable ApplyPolicy = iota
	RequireWholeSelection
)

// ApplySelectionInput names the requested members, team instance and selection policy.
type ApplySelectionInput struct {
	Names    []string
	Instance string
	Policy   ApplyPolicy
}

// ApplyCandidate is an observed member and the availability of its planned change.
type ApplyCandidate struct {
	Instance, Name, Short string
	Plan                  Plan
}

// ApplyListing gives the display order used by the partial-selection policy.
type ApplyListing struct {
	Instance string
	Members  []string
}

// ApplyRefusalCause identifies why a request cannot select a member.
type ApplyRefusalCause uint8

// A zero cause means the requested member was resolved.
const (
	ApplyNothingSelected ApplyRefusalCause = iota + 1
	ApplyUnknownMember
	ApplyUnchangedMember
	ApplyAmbiguousMember
	ApplyUnavailableMember
)

// ApplyRefusal identifies a request or member that cannot be selected.
type ApplyRefusal struct {
	Cause     ApplyRefusalCause
	Name      string
	Instances []string
}

// ApplySelectionPlan gives the members ready for apply, those left and the
// reasons for rejecting a selection. Invalid ends a partial selection.
type ApplySelectionPlan struct {
	Selected, Remaining []string
	Listings            []int
	Refusals            []ApplyRefusal
	Invalid             ApplyRefusal
}

// SelectApply resolves membership and keeps the order selected by each policy.
func SelectApply(candidates map[string]ApplyCandidate, listed []ApplyListing, in ApplySelectionInput) ApplySelectionPlan {
	if in.Policy == RequireWholeSelection {
		return selectWholeApply(candidates, in.Names)
	}
	named := make(map[string]bool)
	for _, name := range in.Names {
		candidate, invalid := resolveApplyName(candidates, name, in.Instance)
		if invalid.Cause != 0 {
			return ApplySelectionPlan{Invalid: invalid}
		}
		if !candidate.Plan.Changed() {
			return ApplySelectionPlan{Invalid: ApplyRefusal{Cause: ApplyUnchangedMember, Name: name}}
		}
		named[candidate.Name] = true
	}
	var out ApplySelectionPlan
	for i, listing := range listed {
		if in.Instance != "" && listing.Instance != in.Instance {
			continue
		}
		out.Listings = append(out.Listings, i)
		for _, name := range listing.Members {
			if len(named) != 0 && !named[name] {
				continue
			}
			candidate, ok := candidates[name]
			if !ok {
				continue
			}
			if candidate.Plan.Action().CanApply() {
				out.Selected = append(out.Selected, name)
			} else {
				out.Remaining = append(out.Remaining, name)
			}
		}
	}
	return out
}

func selectWholeApply(candidates map[string]ApplyCandidate, names []string) ApplySelectionPlan {
	var out ApplySelectionPlan
	if len(names) == 0 {
		out.Refusals = []ApplyRefusal{{Cause: ApplyNothingSelected}}
		return out
	}
	seen := make(map[string]bool)
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		candidate, ok := candidates[name]
		switch {
		case !ok:
			out.Refusals = append(out.Refusals, ApplyRefusal{Cause: ApplyUnknownMember, Name: name})
		case !candidate.Plan.Changed():
			out.Refusals = append(out.Refusals, ApplyRefusal{Cause: ApplyUnchangedMember, Name: name})
		case !candidate.Plan.Action().CanApply():
			out.Refusals = append(out.Refusals, ApplyRefusal{Cause: ApplyUnavailableMember, Name: name})
		default:
			out.Selected = append(out.Selected, name)
		}
	}
	return out
}

func resolveApplyName(candidates map[string]ApplyCandidate, name, teamInstance string) (ApplyCandidate, ApplyRefusal) {
	matches := func(m ApplyCandidate) bool { return teamInstance == "" || m.Instance == teamInstance }
	if candidate, ok := candidates[name]; ok && matches(candidate) {
		return candidate, ApplyRefusal{}
	}
	var found ApplyCandidate
	var teamInstances []string
	for _, candidate := range candidates {
		if matches(candidate) && candidate.Short == name {
			found = candidate
			teamInstances = append(teamInstances, candidate.Instance)
		}
	}
	switch len(teamInstances) {
	case 0:
		return ApplyCandidate{}, ApplyRefusal{Cause: ApplyUnknownMember, Name: name}
	case 1:
		return found, ApplyRefusal{}
	default:
		slices.Sort(teamInstances)
		return ApplyCandidate{}, ApplyRefusal{Cause: ApplyAmbiguousMember, Name: name, Instances: teamInstances}
	}
}

// ApplyBatch groups the selected member indexes for one team instance. Placements are
// executed before resends, while Members retains the original reporting order.
type ApplyBatch struct {
	Instance                               string
	Members, Placements, Rewrites, Resends []int
}

// ApplyBatches processes team instances in first-selected order, preserving selection
// order within each phase.
func ApplyBatches(selected []ApplyCandidate) []ApplyBatch {
	var batches []ApplyBatch
	at := make(map[string]int)
	for i, member := range selected {
		index, exists := at[member.Instance]
		if !exists {
			index = len(batches)
			at[member.Instance] = index
			batches = append(batches, ApplyBatch{Instance: member.Instance})
		}
		batch := &batches[index]
		batch.Members = append(batch.Members, i)
		switch member.Plan.Action() {
		case Reprompt:
			batch.Resends = append(batch.Resends, i)
		case RewriteInstructions:
			batch.Rewrites = append(batch.Rewrites, i)
		default:
			batch.Placements = append(batch.Placements, i)
		}
	}
	return batches
}

// ApplyPhaseKind identifies the effect used for all members in one phase.
type ApplyPhaseKind uint8

// Apply phase kinds group work that shares an execution path.
const (
	ApplyPlace ApplyPhaseKind = iota
	ApplyRewrite
	ApplyResend
)

// ApplyPhase identifies the effect and the members it acts on.
type ApplyPhase struct {
	Kind    ApplyPhaseKind
	Members []int
}

// Phases orders placements before resends, skipping empty phases.
func (b ApplyBatch) Phases() []ApplyPhase {
	var phases []ApplyPhase
	if len(b.Placements) != 0 {
		phases = append(phases, ApplyPhase{Members: b.Placements})
	}
	if len(b.Rewrites) != 0 {
		phases = append(phases, ApplyPhase{Kind: ApplyRewrite, Members: b.Rewrites})
	}
	if len(b.Resends) != 0 {
		phases = append(phases, ApplyPhase{Kind: ApplyResend, Members: b.Resends})
	}
	return phases
}
