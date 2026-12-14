package ops

import (
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
)

// ApplyPolicy preserves how each entry point handles an unavailable selection.
type ApplyPolicy uint8

// Apply selection policies.
const (
	ContinueAvailable ApplyPolicy = iota
	RequireWholeSelection
)

// ApplySelectionInput names the members, team filter and selection policy.
type ApplySelectionInput struct {
	Names  []string
	Team   string
	Policy ApplyPolicy
}

// ApplyLeft is a changed member that the partial-selection policy leaves alone.
type ApplyLeft struct {
	Member  PlannedMember
	WhyLeft string
}

// ApplySelection is the validated input for an apply and its unapplied remainder.
type ApplySelection struct {
	Selected  []PlannedMember
	Remaining []ApplyLeft
	Broken    []ApplyTeam
	Refusals  []string
}

// selectApply resolves names and removes duplicate recipients before execution.
func selectApply(plan DeliveryPlan, in ApplySelectionInput) (ApplySelection, error) {
	if in.Policy == RequireWholeSelection {
		return selectWhole(plan, in), nil
	}
	var out ApplySelection
	named := map[string]bool{}
	for _, name := range in.Names {
		member, err := plannedByName(plan, name, in.Team)
		if err != nil {
			return out, err
		}
		if !member.Changed {
			return out, i18n.Errorf("apply.no_change", name)
		}
		named[member.Start.Name.String()] = true
	}
	for _, row := range plan.Apply.Teams {
		if in.Team != "" && row.Team != in.Team {
			continue
		}
		if row.Error != "" {
			out.Broken = append(out.Broken, row)
		}
		for _, shown := range row.Members {
			if len(named) > 0 && !named[shown.Name] {
				continue
			}
			member, ok := plan.Members[shown.Name]
			if !ok {
				continue
			}
			if member.CanApply() {
				out.Selected = append(out.Selected, member)
				continue
			}
			why := member.WhyNot
			if why == "" {
				why = i18n.Tf("apply.refused_state", member.Start.Short.String())
			}
			out.Remaining = append(out.Remaining, ApplyLeft{Member: member, WhyLeft: why})
		}
	}
	return out, nil
}
func selectWhole(plan DeliveryPlan, in ApplySelectionInput) ApplySelection {
	var out ApplySelection
	if len(in.Names) == 0 {
		out.Refusals = []string{i18n.T("apply.none_selected")}
		return out
	}
	seen := map[string]bool{}
	for _, name := range in.Names {
		if seen[name] {
			continue
		}
		seen[name] = true
		member, ok := plan.Members[name]
		switch {
		case !ok:
			out.Refusals = append(out.Refusals, i18n.Tf("apply.refused_unknown", name))
		case !member.Changed:
			out.Refusals = append(out.Refusals, i18n.Tf("apply.no_change", name))
		case !member.CanApply():
			out.Refusals = append(out.Refusals, member.WhyNot)
		default:
			out.Selected = append(out.Selected, member)
		}
	}
	return out
}
func plannedByName(plan DeliveryPlan, name, team string) (PlannedMember, error) {
	matches := func(m PlannedMember) bool { return team == "" || m.Team.Name.String() == team }
	if member, ok := plan.Members[name]; ok && matches(member) {
		return member, nil
	}
	var found PlannedMember
	var teams []string
	for _, member := range plan.Members {
		if matches(member) && member.Start.Short.String() == name {
			found = member
			teams = append(teams, member.Team.Name.String())
		}
	}
	switch len(teams) {
	case 0:
		return found, i18n.Errorf("apply.refused_unknown", name)
	case 1:
		return found, nil
	default:
		slices.Sort(teams)
		return PlannedMember{}, i18n.Errorf("error.need_running_team", strings.Join(teams, i18n.T("list.separator")))
	}
}

// groupByTeam preserves the selected order within each team's single execution.
func groupByTeam(members []PlannedMember) [][]PlannedMember {
	var out [][]PlannedMember
	at := map[string]int{}
	for _, member := range members {
		index, ok := at[member.Team.Name.String()]
		if !ok {
			at[member.Team.Name.String()] = len(out)
			out = append(out, []PlannedMember{member})
			continue
		}
		out[index] = append(out[index], member)
	}
	return out
}

// Teams is the complete set reserved and cancelled by this selection.
func (s ApplySelection) Teams() []string {
	var out []string
	for _, group := range groupByTeam(s.Selected) {
		out = append(out, group[0].Team.Name.String())
	}
	return out
}

// Groups reads the selected members grouped in their execution order.
func (s ApplySelection) Groups() [][]PlannedMember { return groupByTeam(s.Selected) }
