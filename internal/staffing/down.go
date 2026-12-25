package staffing

import (
	"cmp"
	"slices"
	"time"
)

// OwnedPane is a placed pane owned by the launch. It has either an invocation
// ID or a watcher reference, so a close result matches the original placement.
type OwnedPane struct {
	Pane       PaneRef
	Label      string
	Window     string
	Invocation InvocationID
	Watcher    WatcherRef
}

// Down identifies a launch or one of its hires and the panes it owns at plan
// time. A later hire with the same short name does not inherit this plan.
type Down struct {
	launch     LaunchRef
	worker     MemberRef
	placements []OwnedPane
	hires      map[PaneRef]HireRef
}

// Valid reports whether the plan was issued for a launch.
func (d Down) Valid() bool { return d.launch != "" }

// Worker identifies the hire, or is empty for a team down.
func (d Down) Worker() MemberRef { return d.worker }

// Panes returns a detached list of the panes in the plan.
func (d Down) Panes() []PaneRef {
	var panes []PaneRef
	for _, placement := range d.placements {
		panes = append(panes, placement.Pane)
	}
	return panes
}

// Placements returns the recorded panes that the plan covers.
func (d Down) Placements() []OwnedPane { return slices.Clone(d.placements) }

// HireForPane reports the registered hire that owns the pane.
func (d Down) HireForPane(pane PaneRef) (HireRef, bool) {
	hire, ok := d.hires[pane]
	return hire, ok
}

// PlanDown captures every pane the launch owns.
func (l *Launch) PlanDown() Down {
	d := Down{launch: l.Ref(), hires: make(map[PaneRef]HireRef)}
	for _, a := range l.OwnedInvocations() {
		if a.Pane == "" {
			continue
		}
		d.placements = append(d.placements, invocationPane(a))
		if hire, ok := l.HiredWorker(a.Label); ok {
			d.hires[a.Pane] = hire.Ref()
		}
	}
	if watcher, exists := l.Watcher(); exists && watcher.Pane != "" {
		d.placements = append(d.placements, OwnedPane{Pane: watcher.Pane, Label: watcher.Label, Window: watcher.Window, Watcher: watcher.Ref})
	}
	return d
}

func invocationPane(a Invocation) OwnedPane {
	return OwnedPane{Pane: a.Pane, Label: a.Label, Window: a.Window, Invocation: a.ID}
}

// PlanWorkerDown captures the panes of one still-registered hire.
func (l *Launch) PlanWorkerDown(label string) (Down, bool) {
	for _, worker := range l.registration.Hires {
		if worker.Name != label {
			continue
		}
		d := Down{launch: l.Ref(), worker: l.Member(label)}
		for _, a := range l.OwnedInvocations() {
			if a.Label == label && a.Pane != "" {
				d.placements = append(d.placements, invocationPane(a))
			}
		}
		slices.SortFunc(d.placements, func(a, b OwnedPane) int {
			return cmp.Compare(a.Pane, b.Pane)
		})
		return d, true
	}
	return Down{}, false
}

// OwnsWorkerDown checks the plan against the current hire and pane set.
func (l *Launch) OwnsWorkerDown(plan Down) bool {
	current, exists := l.PlanWorkerDown(plan.worker.Name)
	return exists && current.launch == plan.launch && current.worker == plan.worker &&
		(current.worker.Hire != (HireRef{}) || len(current.placements) != 0) && slices.Equal(current.Panes(), plan.Panes())
}

// FinishWorkerDown removes the hire if it still matches the completed plan.
func (l *Launch) FinishWorkerDown(plan Down) error {
	if !l.OwnsWorkerDown(plan) {
		return ErrRunChanged
	}
	l.RemoveHire(plan.worker.Name)
	return nil
}

// OwnedInvocations includes retained panes for down, without admitting them
// into the live roster, hook dispatch, refresh, or prompt delivery.
func (l *Launch) OwnedInvocations() []Invocation {
	out := make([]Invocation, 0, len(l.registration.Invocations)+len(l.registration.Replacements))
	for _, invocation := range l.registration.Invocations {
		out = append(out, invocation)
	}
	for _, swap := range l.registration.Replacements {
		if swap.Stage == ReplacingPane || swap.Stage == CleanupPending {
			out = append(out, swap.Previous)
		}
	}
	return out
}

// PaneCloseResult records what is known about a pane that needs to be gone.
type PaneCloseResult uint8

// Pane results distinguish confirmed absence, continued visibility and read or close failures.
const (
	Closed PaneCloseResult = iota + 1
	CloseRefused
	CloseTimedOut
	CloseUnreadable
	PaneStillVisible
	ClosePlanned
)

// PaneClose records one pane's observed close outcome.
type PaneClose struct {
	Pane   PaneRef
	Result PaneCloseResult
}

// LaunchDown records the outcome of closing a launch or a hire.
type LaunchDown struct {
	plan  Down
	panes []PaneClose
}

// IncompleteDown keeps a terminal failure with the pane it relates to.
func IncompleteDown(pane PaneClose) LaunchDown { return LaunchDown{panes: []PaneClose{pane}} }

// TimedOut reports whether the close deadline expired with a pane still visible.
func (d LaunchDown) TimedOut() bool {
	return slices.ContainsFunc(d.panes, func(pane PaneClose) bool { return pane.Result == CloseTimedOut })
}

// CheckClosed records the close outcomes or schedules another observation.
func (d Down) CheckClosed(visible []PaneRef, now, deadline time.Time) (LaunchDown, time.Duration) {
	if len(visible) != 0 && now.Before(deadline) {
		return LaunchDown{}, min(200*time.Millisecond, deadline.Sub(now))
	}
	result := LaunchDown{plan: d}
	for _, pane := range visible {
		result.panes = append(result.panes, PaneClose{Pane: pane, Result: CloseTimedOut})
	}
	for _, placement := range d.placements {
		if !slices.Contains(visible, placement.Pane) {
			result.panes = append(result.panes, PaneClose{Pane: placement.Pane, Result: Closed})
		}
	}
	return result, 0
}

// CanFinishDown authorizes removing the registration only after every owned pane
// was checked, including panes added since the previous observation.
func (l *Launch) CanFinishDown(result LaunchDown) bool {
	return result.plan.worker == (MemberRef{}) && l.ownsDownResult(result)
}

// ownsDownResult checks that the scoped panes have disappeared and that the
// registration has not gained an unobserved placement.
func (l *Launch) ownsDownResult(result LaunchDown) bool {
	plan := result.plan
	if !plan.Valid() || plan.launch != l.Ref() || slices.ContainsFunc(result.panes, func(pane PaneClose) bool {
		return pane.Result != Closed
	}) {
		return false
	}
	if plan.worker != (MemberRef{}) {
		return l.OwnsWorkerDown(plan)
	}
	for _, current := range l.PlanDown().placements {
		if !slices.ContainsFunc(plan.placements, func(observed OwnedPane) bool {
			return current.Invocation == observed.Invocation && current.Watcher == observed.Watcher && current.Pane == observed.Pane
		}) {
			return false
		}
	}
	return true
}

// CanFinishWorkerDown requires proof that the current hire's panes are gone.
func (l *Launch) CanFinishWorkerDown(plan Down, result LaunchDown) bool {
	return plan.worker != (MemberRef{}) && plan.worker == result.plan.worker &&
		plan.launch == result.plan.launch && slices.Equal(plan.Panes(), result.plan.Panes()) && l.ownsDownResult(result)
}

// PaneCloseOrder returns the indexes to close in observation order, holding
// back the caller's pane when it is present.
func PaneCloseOrder(panes []PaneRef, caller PaneRef) []int {
	order := make([]int, 0, len(panes))
	held := -1
	for i, pane := range panes {
		if pane == caller {
			held = i
			continue
		}
		order = append(order, i)
	}
	if held >= 0 {
		order = append(order, held)
	}
	return order
}

// DownWaitScope selects the panes to check in one stage of down. A nil Only
// checks all owned panes. A non-nil Only scopes the wait to the worker plan.
type DownWaitScope struct {
	Worker Down
	Only   []PaneRef
	Keep   PaneRef
}

// Observed selects the plan and the visible panes to wait for, in read order.
func (s DownWaitScope) Observed(plan Down, visible []PaneRef) (Down, []int) {
	if s.Only != nil {
		plan = s.Worker
	}
	var indexes []int
	for i, pane := range visible {
		if pane != s.Keep && (s.Only == nil || slices.Contains(s.Only, pane)) {
			indexes = append(indexes, i)
		}
	}
	return plan, indexes
}

// WorkerTabClose decides whether the worker's tab itself needs a close.
func WorkerTabClose(visible, hasOtherPane bool) bool {
	return visible && !hasOtherPane
}

// ObservedWorkerPanes selects the hire's visible panes and detects whether
// the worker's window also holds a pane outside the hire.
func (d Down) ObservedWorkerPanes(visible []DownPlacement, window string) (selected []int, hasOtherPane bool) {
	owned := d.Panes()
	for i, placement := range visible {
		switch {
		case slices.Contains(owned, placement.Pane):
			selected = append(selected, i)
		case window != "" && placement.Tab == window:
			hasOtherPane = true
		}
	}
	return selected, hasOtherPane
}
