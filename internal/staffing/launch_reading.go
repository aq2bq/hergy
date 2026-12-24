package staffing

import (
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
)

// Name is the checked team name assigned to the launch.
func (l *Launch) Name() name.TeamName {
	team, _ := name.ParseTeamName(l.registration.Team)
	return team
}

// Definition names the team definition used at up.
func (l *Launch) Definition() string { return l.registration.Definition }

// Location records the definition's project and the chosen terminal workspace.
func (l *Launch) Location() LaunchPlace { return l.registration.Place }

// StartedAt is the recorded start time for this launch.
func (l *Launch) StartedAt() time.Time { return l.registration.StartedAt }

// Executable is the hergy command that started the launch.
func (l *Launch) Executable() string { return l.registration.Executable }

// Language is the language selected when the launch started.
func (l *Launch) Language() string { return l.registration.Lang }

// WorkerProfilesAtLaunch returns copies of the profile fingerprints saved at up.
func (l *Launch) WorkerProfilesAtLaunch() []WorkerProfileAtLaunch {
	return slices.Clone(l.registration.WorkerProfilesAtLaunch)
}

// Hires returns the launch's current worker participations.
func (l *Launch) Hires() []Hire { return slices.Clone(l.registration.Hires) }

// ReceivedPrompts returns the latest confirmed receipts.
func (l *Launch) ReceivedPrompts() []Receipt {
	received := slices.Clone(l.registration.Received)
	for i := range received {
		received[i].Docs = slices.Clone(received[i].Docs)
	}
	return received
}

// Invocations returns copies of the launch's current invocations.
func (l *Launch) Invocations() []Invocation {
	invocations := make([]Invocation, 0, len(l.registration.Invocations))
	for _, invocation := range l.registration.Invocations {
		invocations = append(invocations, invocation)
	}
	return invocations
}

// Topology returns the launch's definition edits and their common ancestor.
func (l *Launch) Topology() Topology {
	if l.registration.Topology == nil {
		return Topology{}
	}
	return *l.registration.Topology
}

// MatchesTab checks whether the observed workspace and tab name agree with the
// launch registration, even when the tab has no placed members yet.
func (l *Launch) MatchesTab(workspaceID, label string) bool {
	return l.Location().Workspace.ID == workspaceID && l.Team() == label
}

// HoldsApplyPlan checks the generation and topology used to plan an apply.
func (l *Launch) HoldsApplyPlan(planned *Launch) bool {
	return planned != nil && l.Ref() == planned.Ref() && l.Topology() == planned.Topology()
}
