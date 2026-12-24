package staffing

// StartupResult records where up ended. The zero value is also what remains
// when an older process rewrites the registration.
type StartupResult string

const (
	StartupComplete  StartupResult = "complete"
	StartupPartial   StartupResult = "partial"
	StartupCancelled StartupResult = "cancelled"
)

// ReceiptResult is the outcome of one bootstrap prompt on a placed invocation.
type ReceiptResult string

const (
	ReceiptConfirmed   ReceiptResult = "confirmed"
	ReceiptUnconfirmed ReceiptResult = "unconfirmed"
	ReceiptRefused     ReceiptResult = "refused"
)

type PromptOutcome struct {
	Agent  AgentRef
	Result ReceiptResult
}

func (l *Launch) RecordStartup(result StartupResult) {
	l.registration.Startup = result
}

func (l *Launch) RecordBootstrap(label string, id InvocationID, pane PaneRef, result ReceiptResult) error {
	agent, ok := l.Agent(label)
	if !ok || agent.Ref.ID != id || agent.Ref.Pane != pane {
		return ErrRunChanged
	}
	l.registration.Bootstrap = append(l.registration.Bootstrap, PromptOutcome{Agent: agent.Ref, Result: result})
	return nil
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
