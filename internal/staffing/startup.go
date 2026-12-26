package staffing

import "time"

// StartupResult records where up ended. The zero value is also what remains
// when an older process rewrites the registration.
type StartupResult string

// Outcomes of an up that leaves a team instance tab.
const (
	StartupComplete  StartupResult = "complete"
	StartupPartial   StartupResult = "partial"
	StartupCancelled StartupResult = "cancelled"
)

// RecordStartup records how the up operation ended.
func (l *Launch) RecordStartup(result StartupResult) {
	l.registration.Startup = result
}

// Reserved reports that up has reserved the team instance name and has yet to publish
// the launch.
func (l *Launch) Reserved() bool { return l != nil && l.registration.Reserved }

// CanUpWithInstanceName permits replacing a published launch after all its panes
// have been observed absent. A starting launch keeps its reservation.
func (l *Launch) CanUpWithInstanceName(result LaunchDown) bool {
	return !l.Reserved() && l.CanFinishDown(result)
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
	Ready, Question bool
	ReadAt          time.Time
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

// Time limits for startup and prompt delivery, in milliseconds unless noted.
const (
	DefaultStartupTimeoutMS = 30000
	MinStartupTimeoutMS     = 3001
	MaxStartupTimeoutMS     = 300000
	PromptConfirmationMS    = 5000
	StartupPollInterval     = 150 * time.Millisecond
)

// StartupTimeout uses the default when the caller did not supply a timeout.
func StartupTimeout(ms int) int {
	if ms == 0 {
		return DefaultStartupTimeoutMS
	}
	return ms
}

// AllowsStartupTimeout reports whether an explicit timeout is supported.
func AllowsStartupTimeout(ms int) bool {
	return ms >= MinStartupTimeoutMS && ms <= MaxStartupTimeoutMS
}

// ObserveInitial decides whether to proceed, wait for a person or keep polling
// before the first startup question. Confirmation is only needed after a question.
func (q *StartupQuestion) ObserveInitial(readiness MemberReadiness) StartupDecision {
	return StartupDecision{Ready: readiness == MemberStopped, Question: readiness == MemberWaitingForPermission}
}
