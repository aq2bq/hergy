package staffing

import "slices"

// Down identifies a launch or one of its hires and the panes it owns at plan
// time. A later hire with the same short name does not inherit this plan.
type Down struct {
	launch LaunchRef
	worker MemberRef
	panes  []PaneRef
}

func (d Down) Valid() bool       { return d.launch != "" }
func (d Down) Worker() MemberRef { return d.worker }
func (d Down) Panes() []PaneRef  { return slices.Clone(d.panes) }

func (l *Launch) PlanDown() Down {
	d := Down{launch: l.Ref()}
	for _, a := range l.OwnedInvocations() {
		if a.Pane != "" {
			d.panes = append(d.panes, a.Pane)
		}
	}
	return d
}

func (l *Launch) PlanWorkerDown(label string) (Down, bool) {
	for _, worker := range l.registration.Hires {
		if worker.Name != label {
			continue
		}
		d := Down{launch: l.Ref(), worker: l.Member(label)}
		for _, a := range l.OwnedInvocations() {
			if a.Label == label && a.Pane != "" {
				d.panes = append(d.panes, a.Pane)
			}
		}
		slices.Sort(d.panes)
		return d, true
	}
	return Down{}, false
}

func (l *Launch) OwnsWorkerDown(plan Down) bool {
	current, exists := l.PlanWorkerDown(plan.worker.Name)
	return exists && current.launch == plan.launch && current.worker == plan.worker &&
		(current.worker.Hire != (HireRef{}) || len(current.panes) != 0) && slices.Equal(current.panes, plan.panes)
}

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
		if swap.Stage == CleanupPending {
			out = append(out, swap.Previous)
		}
	}
	return out
}
