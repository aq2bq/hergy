package staffing

// Action is a decision about applying configuration to one member.
type Action uint8

const (
	// Actions are the available outcomes of preflight for one member.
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

// PlanApply chooses how to deliver changes to an observed member.
func PlanApply(state string, startChanged, environmentChanged bool) Plan {
	switch {
	case environmentChanged || !Sendable(state):
		return Plan{Cannot}
	case startChanged:
		return Plan{Refresh}
	default:
		return Plan{Reprompt}
	}
}

// Sendable reports whether the member can take another prompt.
func Sendable(state string) bool { return state == "idle" || state == "handed" }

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
