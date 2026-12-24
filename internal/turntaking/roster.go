package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// Participation couples Staffing identities with the member's displayed label.
// An observation without a registered invocation carries no invocation ID.
type Participation struct {
	Label  string
	Member staffing.MemberRef
	Agent  staffing.AgentRef
	Hirer  staffing.MemberRef
}

// Launch returns the Staffing identity of the team’s current run.
func (t *Team) Launch() staffing.LaunchRef { return t.launch }

// Members returns a copy of the current participants.
func (t *Team) Members() []*Member { return append([]*Member(nil), t.members...) }

// NamedMember looks up a member’s watcher label.
func (t *Team) NamedMember(label string) *Member {
	for _, m := range t.members {
		if m.Name == label {
			return m
		}
	}
	return nil
}

// SetParticipations reconciles Staffing's observed participants with the current team.
// Invocation replacement preserves handoffs owned by the member.
func (t *Team) SetParticipations(participations []Participation, at time.Time) bool {
	changed := false
	var members []*Member
	for _, row := range participations {
		m := t.Member(row.Member)
		if m == nil {
			m = t.addMember(row.Member, row.Label)
			changed = changed || m != nil
		}
		if m == nil {
			continue
		}
		members = append(members, m)
		if m.agent == nil || m.agent.ref != row.Agent {
			changed = t.placeAgent(m, row.Agent) != nil || changed
		}
	}
	changed = t.retainParticipations(at, members...) || changed
	for _, row := range participations {
		changed = t.hireEdge(row.Hirer, row.Member, row.Member.Hire) || changed
	}
	return changed
}

// RemoveWorker forgets exactly the hire authorized by a completed down plan.
func (t *Team) RemoveWorker(plan staffing.Down, at time.Time) bool {
	ref := plan.Worker()
	if !plan.Valid() || ref.Hire == (staffing.HireRef{}) || ref.Launch != t.launch || t.Member(ref) == nil {
		return false
	}
	var remaining []*Member
	for _, m := range t.members {
		if m.ref != ref {
			remaining = append(remaining, m)
		}
	}
	return t.retainParticipations(at, remaining...)
}
