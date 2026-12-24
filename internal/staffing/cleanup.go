package staffing

import (
	"cmp"
	"slices"
	"time"
)

// PendingCleanup identifies the two placements in a saved replacement.
type PendingCleanup struct {
	Current       AgentRef
	CurrentWindow string
	Previous      Invocation
}

// PendingCleanups finds the old panes still owned by completed replacements.
func (l *Launch) PendingCleanups() []PendingCleanup {
	var pending []PendingCleanup
	for label := range l.registration.Replacements {
		if cleanup, ok := l.pendingCleanup(label); ok {
			pending = append(pending, cleanup)
		}
	}
	slices.SortFunc(pending, func(a, b PendingCleanup) int {
		return cmp.Compare(a.Current.Member.Name, b.Current.Member.Name)
	})
	return pending
}

func (l *Launch) pendingCleanup(label string) (PendingCleanup, bool) {
	saved := l.registration.Replacements[label]
	if saved.Stage != CleanupPending {
		return PendingCleanup{}, false
	}
	current := l.registration.Invocations[label]
	previous := saved.Previous
	if saved.Request == "" || current.ID != saved.Request || current.Label != label || current.Pane == "" || current.Window == "" ||
		previous.ID == "" || previous.ID == current.ID || previous.Label != label || previous.Pane == "" || previous.Window == "" {
		return PendingCleanup{}, false
	}
	for _, invocation := range l.registration.Invocations {
		if invocation.Pane == previous.Pane {
			return PendingCleanup{}, false
		}
	}
	ref := AgentRef{Member: l.Member(label), ID: current.ID, Pane: current.Pane}
	return PendingCleanup{Current: ref, CurrentWindow: current.Window, Previous: previous}, true
}

// OwnsPendingCleanup rechecks the saved exchange, including the current hire,
// before closing anything.
func (l *Launch) OwnsPendingCleanup(cleanup PendingCleanup) bool {
	current, ok := l.pendingCleanup(cleanup.Current.Member.Name)
	return ok && current == cleanup
}

// CleanupPaneState describes whether an old pane has stopped.
type CleanupPaneState uint8

// A stopped pane can report idle, done, or an exit with no live process.
const (
	CleanupPaneUnconfirmed CleanupPaneState = iota
	CleanupPaneIdle
	CleanupPaneDone
	CleanupPaneExited
)

// CleanupObservation contains the facts that must still hold immediately before close.
type CleanupObservation struct {
	Pane                    PaneRef
	Owned                   bool
	State                   CleanupPaneState
	ForegroundPID, ChildPID int
	ExitCode                int
	Cwd                     string
	Started, LastInput      time.Time
	ReportedAt              time.Time
}

const cleanupInputQuiet = 2 * time.Minute

// CanClose requires an owned and stopped pane and a matching final read. A
// retired pane can still receive human input, so a recent input defers closure.
func (c PendingCleanup) CanClose(before, after CleanupObservation, now time.Time) (bool, time.Time) {
	if c.Previous.Pane == "" || after.Pane != c.Previous.Pane || !after.Owned || before != after {
		return false, time.Time{}
	}
	switch after.State {
	case CleanupPaneExited:
		return after.ForegroundPID == 0 && after.ChildPID == 0, time.Time{}
	case CleanupPaneIdle, CleanupPaneDone:
		if after.ForegroundPID <= 0 || after.Started.IsZero() || after.LastInput.IsZero() {
			return false, time.Time{}
		}
		quietAt := after.LastInput.Add(cleanupInputQuiet)
		if now.Before(quietAt) {
			return false, quietAt
		}
		return true, time.Time{}
	default:
		return false, time.Time{}
	}
}
