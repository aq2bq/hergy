package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// Launch returns the Staffing identity of the team instance’s current run.
func (t *Instance) Launch() staffing.LaunchRef { return t.launch }

// Members returns a copy of the current participants.
func (t *Instance) Members() []*Member { return append([]*Member(nil), t.members...) }

// NamedMember looks up a member’s watcher label.
func (t *Instance) NamedMember(label string) *Member {
	for _, m := range t.members {
		if m.Name == label {
			return m
		}
	}
	return nil
}

// SetParticipations reconciles Staffing's registrations with the current team instance.
// Invocation replacement preserves handoffs owned by the member.
func (t *Instance) SetParticipations(participations []staffing.Participation, at time.Time) bool {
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
		if row.Agent != (staffing.AgentRef{}) && (m.agent == nil || m.agent.ref != row.Agent) {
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
func (t *Instance) RemoveWorker(plan staffing.Down, at time.Time) bool {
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
