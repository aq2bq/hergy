package staffing

// Action is a decision about applying configuration to one member.
type Action uint8

// Actions are the available outcomes of preflight for one member.
const (
	Cannot Action = iota
	Start
	Refresh
	Reprompt
)

// Plan chooses how to act on a member after observation. Environment drift
// requires a separate down/up rather than silently reusing its old pane.
type Plan struct{ action Action }

// Action returns the per-member decision.
func (p Plan) Action() Action { return p.action }

// MemberReadiness is the terminal observation that affects a planned delivery.
type MemberReadiness uint8

// Only a member observed stopped can take a planned prompt.
const (
	MemberUnobserved MemberReadiness = iota
	MemberStopped
	MemberWorking
	MemberWaitingForPermission
)

// PlanApply chooses how to deliver changes to an observed member.
func PlanApply(readiness MemberReadiness, startChanged, environmentChanged bool) Plan {
	switch {
	case environmentChanged || readiness != MemberStopped:
		return Plan{Cannot}
	case startChanged:
		return Plan{Refresh}
	default:
		return Plan{Reprompt}
	}
}

// PlanPlacement selects replacement for an existing pane and allows creation only for apply.
func PlanPlacement(pane PaneRef, allowStart bool) Plan {
	if pane != "" {
		return Plan{Refresh}
	}
	if allowStart {
		return Plan{Start}
	}
	return Plan{Cannot}
}
