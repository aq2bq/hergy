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

// CanApply reports whether the action can be executed.
func (a Action) CanApply() bool { return a == Start || a == Refresh || a == Reprompt }

// ApplyBlock explains why a member with a drift cannot apply now.
type ApplyBlock uint8

// The unavailable reasons distinguish a new environment from live readiness.
const (
	ApplyUnblocked ApplyBlock = iota
	ApplyEnvironmentChanged
	ApplyMemberNotReady
)

// Plan chooses how to act on a member after observation. Environment drift
// requires a separate down/up rather than silently reusing its old pane.
type Plan struct {
	action Action
	block  ApplyBlock
}

// Action returns the per-member decision.
func (p Plan) Action() Action { return p.action }

// ApplyBlock returns the reason PlanApply could not proceed.
func (p Plan) ApplyBlock() ApplyBlock { return p.block }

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
	case environmentChanged:
		return Plan{block: ApplyEnvironmentChanged}
	case readiness != MemberStopped:
		return Plan{block: ApplyMemberNotReady}
	case startChanged:
		return Plan{action: Refresh}
	default:
		return Plan{action: Reprompt}
	}
}

// PlanPlacement selects replacement for an existing pane and allows creation only for apply.
func PlanPlacement(pane PaneRef, allowStart bool) Plan {
	if pane != "" {
		return Plan{action: Refresh}
	}
	if allowStart {
		return Plan{action: Start}
	}
	return Plan{action: Cannot}
}
