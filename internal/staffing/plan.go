package staffing

// Action is a decision about applying configuration to one member.
type Action uint8

const (
	Cannot Action = iota
	Start
	Refresh
	Reprompt
)

// Plan chooses how to act on a member after observation. Environment drift
// requires a separate down/up rather than silently reusing its old pane.
type Plan struct{ action Action }

func (p Plan) Action() Action { return p.action }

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

func Sendable(state string) bool { return state == "idle" || state == "handed" }

func PlanPlacement(pane PaneRef, allowStart bool) Plan {
	if pane != "" {
		return Plan{Refresh}
	}
	if allowStart {
		return Plan{Start}
	}
	return Plan{Cannot}
}
