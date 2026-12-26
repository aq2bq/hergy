package launcher

import (
	"strings"

	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings/prompt"
	"github.com/aq2bq/hergy/internal/words"
)

// PrepareHire returns the worker start or the reason Staffing refused the hire. A member may hire only for
// a purpose its workers: names (I6): a purpose outside that entry stops the hire
// and names the purposes the member may hire for. The profile comes from that
// entry, so a hire does not choose one (I12c). team instance is the team instance name the hiring
// member runs under; starts are the team instance's members. name is the short worker
// name; the agent name is "<team>-<name>", like the team instance's own members. from
// names the hiring member; empty means the one member whose workers: name this
// purpose (d-6f03).
func PrepareHire(teamInstance domainname.InstanceName, starts []staffing.MemberStart, profiles map[string]settings.Profile, name, purpose, task, from string) (*staffing.MemberStart, error) {
	selection := staffing.PlanHire(teamInstance, starts, name, purpose, from)
	if err := hireRefusal(selection, teamInstance, starts, name, purpose, from); err != nil {
		return nil, err
	}
	workerName, agentName, lead := selection.Worker(), selection.Agent(), selection.Hirer()
	profileValue, ok := profiles[selection.Profile()]
	if !ok {
		return nil, i18n.Errorf("error.no_profile_named", selection.Profile())
	}

	built, err := prompt.Worker(prompt.WorkerInput{
		Instance: teamInstance.String(), Lead: lead.Name.String(), LeadRole: lead.Role,
		Purpose: purpose, Name: agentName.String(), Task: task,
	})
	if err != nil {
		return nil, err
	}

	fromMember, _ := domainname.ParseMemberName(lead.Short.String())
	worker := &staffing.MemberStart{
		Name:     agentName,
		Short:    workerName.Short(),
		From:     fromMember,
		Purpose:  purpose,
		Role:     i18n.Tf("role.worker", purpose),
		Kind:     agentkind.FromProfile(profileValue.Kind),
		Args:     profileValue.Args,
		Env:      staffing.PaneEnv(profileValue.Env, agentName.String()),
		Cwd:      lead.Cwd,
		Prompt:   built.Text,
		Segments: built.Segments,
		Profile:  profileValue.Name.String(),
	}
	return worker, nil
}

func hireRefusal(plan staffing.HirePlan, teamInstance domainname.InstanceName, members []staffing.MemberStart, worker, purpose, from string) error {
	switch plan.Refusal() {
	case staffing.HireInvalidWorkerName:
		return i18n.Errorf("error.worker_name_pattern")
	case staffing.HireInvalidAgentName:
		return i18n.Errorf("error.agent_name_pattern", domainname.RunningNames(teamInstance.Ref()).Worker(worker))
	case staffing.HireNameUsedByMember:
		return i18n.Errorf("error.worker_exists", worker)
	case staffing.HireUnknownMember:
		return i18n.Errorf("error.no_member", from)
	case staffing.HireNoMemberForPurpose:
		return words.Errorf("hire.purpose-nobody", i18n.English, purpose, hirings(members))
	case staffing.HireAmbiguousMember:
		options := plan.Alternatives()
		names := make([]string, len(options))
		for i, name := range options {
			names[i] = name.String()
		}
		return words.Errorf("hire.from-many", i18n.English, strings.Join(names, i18n.T("list.separator")))
	case staffing.HirePurposeOutsideMember:
		member := plan.Hirer()
		return words.Errorf("hire.purpose-outside", i18n.English, member.Short.String(), purpose, availablePurposes(member.Workers))
	default:
		return nil
	}
}

// hirings is who may hire for what, as a person reads it ("lead は 実装／spec は
// 調査"): every member whose workers: is not empty, with the purposes it names,
// in the written order. Members and purposes use different separators
// (spec/34 H2), so a member is not read as another purpose. No member hiring at
// all is "none".
func hirings(starts []staffing.MemberStart) string {
	var parts []string
	for i := range starts {
		if len(starts[i].Workers) == 0 {
			continue
		}
		parts = append(parts, i18n.Tf("hire.member_purposes", starts[i].Short.String(), availablePurposes(starts[i].Workers)))
	}
	if len(parts) == 0 {
		return i18n.T("value.none")
	}
	return strings.Join(parts, i18n.T("hire.member_separator"))
}

// availablePurposes is the purposes a member may hire for, as one list: what a
// refused hire names, so a person reads what the member's workers: allows.
func availablePurposes(workers []settings.WorkerSlot) string {
	if len(workers) == 0 {
		return i18n.T("value.none")
	}
	purposes := make([]string, len(workers))
	for i, worker := range workers {
		purposes[i] = worker.Purpose.String()
	}
	return strings.Join(purposes, i18n.T("list.separator"))
}
