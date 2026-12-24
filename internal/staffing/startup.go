package staffing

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

// LaunchTabObservation is the result of looking for a registered launch's tab.
type LaunchTabObservation uint8

// An unreadable inventory cannot establish that a name is free.
const (
	LaunchTabUnreadable LaunchTabObservation = iota
	LaunchTabAbsent
	LaunchTabVisible
)

// CanUpWithTeamName lets up replace the registration after observing the tab absent.
func CanUpWithTeamName(tab LaunchTabObservation) bool { return tab == LaunchTabAbsent }
