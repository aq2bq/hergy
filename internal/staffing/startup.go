package staffing

import "time"

// StartupResult records where up ended. The zero value is also what remains
// when an older process rewrites the registration.
type StartupResult string

// Outcomes of an up that leaves a team tab.
const (
	StartupComplete  StartupResult = "complete"
	StartupPartial   StartupResult = "partial"
	StartupCancelled StartupResult = "cancelled"
)

// RecordStartup records how the up operation ended.
func (l *Launch) RecordStartup(result StartupResult) {
	l.registration.Startup = result
}

// LaunchPaneObservation records whether Rex shows a pane owned by the launch.
type LaunchPaneObservation uint8

// An unreadable inventory cannot establish that a launch has ended.
const (
	LaunchPanesUnreadable LaunchPaneObservation = iota
	LaunchPanesAbsent
	LaunchPanesVisible
)

// Reserved reports that up has reserved the team name and has yet to publish
// the launch.
func (l *Launch) Reserved() bool { return l != nil && l.registration.Reserved }

// CanUpWithTeamName permits replacing a published launch after all its panes
// have been observed absent. A starting launch keeps its reservation.
func (l *Launch) CanUpWithTeamName(panes LaunchPaneObservation) bool {
	return !l.Reserved() && panes == LaunchPanesAbsent
}

// ConflictingStartNames returns requested names already in use, in request order.
func ConflictingStartNames(members []MemberStart, occupied []string) []string {
	names := make(map[string]bool, len(occupied))
	for _, label := range occupied {
		names[label] = true
	}
	var conflicts []string
	for _, member := range members {
		if label := member.Name.String(); names[label] {
			conflicts = append(conflicts, label)
		}
	}
	return conflicts
}

// StartupQuestion waits for two ready readings after a startup question.
// The second reading gives an agent that briefly reports ready while exiting
// time to disappear. A member asking another question starts the wait again.
type StartupQuestion struct {
	confirming bool
}

// StartupDecision is readiness to bootstrap or the time of the next reading.
type StartupDecision struct {
	Ready  bool
	ReadAt time.Time
}

// Observe schedules the next reading using the caller's clock. A question
// never expires, and losing readiness during confirmation triggers a reread.
func (q *StartupQuestion) Observe(now time.Time, readiness MemberReadiness) StartupDecision {
	if q.confirming {
		q.confirming = false
		return StartupDecision{Ready: readiness == MemberStopped, ReadAt: now}
	}
	if readiness == MemberStopped {
		q.confirming = true
		return StartupDecision{ReadAt: now.Add(time.Second)}
	}
	return StartupDecision{ReadAt: now.Add(200 * time.Millisecond)}
}
