package staffing

import "github.com/aq2bq/hergy/internal/domain/name"

// HireRefusal names why a worker cannot be planned from the current settings.
type HireRefusal uint8

// Hire refusals distinguish the input a caller can correct.
const (
	HireInvalidWorkerName HireRefusal = iota + 1
	HireInvalidAgentName
	HireNameUsedByMember
	HireUnknownMember
	HireNoMemberForPurpose
	HireAmbiguousMember
	HirePurposeOutsideMember
)

// HirePlan binds a proposed worker name to the member and configured profile
// that can hire for the requested purpose.
type HirePlan struct {
	worker       name.WorkerName
	agent        name.AgentName
	hirer        *MemberStart
	profile      string
	refusal      HireRefusal
	alternatives []name.ShortName
}

// Worker is the checked worker name.
func (p HirePlan) Worker() name.WorkerName { return p.worker }

// Agent is the worker's name in the launch.
func (p HirePlan) Agent() name.AgentName { return p.agent }

// Hirer is the member selected to hire.
func (p HirePlan) Hirer() *MemberStart { return p.hirer }

// Profile is the profile paired with the worker purpose.
func (p HirePlan) Profile() string { return p.profile }

// Refusal explains why the plan cannot be used. Zero means a selection exists.
func (p HirePlan) Refusal() HireRefusal { return p.refusal }

// Alternatives lists the possible hirers when the choice was ambiguous.
func (p HirePlan) Alternatives() []name.ShortName { return p.alternatives }

// PlanHire checks the proposed identity and matches the purpose to the current
// team template. An explicit hirer must exist and define that purpose.
func PlanHire(teamInstance name.InstanceName, members []MemberStart, worker, purpose, from string) HirePlan {
	workerName, err := name.ParseWorkerName(worker)
	if err != nil {
		return HirePlan{refusal: HireInvalidWorkerName}
	}
	agentName, err := teamInstance.Worker(workerName)
	if err != nil {
		return HirePlan{refusal: HireInvalidAgentName}
	}
	for _, member := range members {
		if member.Short.String() == worker || member.Name.String() == worker {
			return HirePlan{refusal: HireNameUsedByMember}
		}
	}
	plan := selectHirer(members, purpose, from)
	plan.worker, plan.agent = workerName, agentName
	return plan
}

func selectHirer(members []MemberStart, purpose, from string) HirePlan {
	if from != "" {
		for i := range members {
			member := &members[i]
			if member.Name.String() == from || member.Short.String() == from {
				if chosen, ok := hireProfile(member, purpose); ok {
					return HirePlan{hirer: member, profile: chosen}
				}
				return HirePlan{hirer: member, refusal: HirePurposeOutsideMember}
			}
		}
		return HirePlan{refusal: HireUnknownMember}
	}
	var plan HirePlan
	var alternatives []name.ShortName
	for i := range members {
		member := &members[i]
		if chosen, ok := hireProfile(member, purpose); ok {
			alternatives = append(alternatives, member.Short)
			plan = HirePlan{hirer: member, profile: chosen}
		}
	}
	switch len(alternatives) {
	case 0:
		return HirePlan{refusal: HireNoMemberForPurpose}
	case 1:
		return plan
	default:
		return HirePlan{refusal: HireAmbiguousMember, alternatives: alternatives}
	}
}

func hireProfile(member *MemberStart, purpose string) (string, bool) {
	for _, worker := range member.Workers {
		if worker.Purpose.String() == purpose {
			return worker.Profile, true
		}
	}
	return "", false
}
