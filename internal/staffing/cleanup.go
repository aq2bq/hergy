package staffing

import (
	"cmp"
	"slices"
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

// CleanupPaneState distinguishes a confirmed exit from other observations.
type CleanupPaneState uint8

// Cleanup requires a confirmed exit with no live process.
const (
	CleanupPaneUnconfirmed CleanupPaneState = iota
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
}

// CanClose requires an owned, exited pane and a matching final read.
func (c PendingCleanup) CanClose(before, after CleanupObservation) bool {
	return c.Previous.Pane != "" && after.Pane == c.Previous.Pane && after.Owned && before == after &&
		after.State == CleanupPaneExited && after.ForegroundPID == 0 && after.ChildPID == 0
}

// SettlePendingCleanup retires the old invocation only when its pane was closed.
func (l *Launch) SettlePendingCleanup(cleanup PendingCleanup, result PaneCloseResult) (bool, error) {
	if result != Closed || !l.OwnsPendingCleanup(cleanup) {
		return false, nil
	}
	_, err := l.ReplacementClosed(cleanup.Current, result)
	return err == nil, err
}
