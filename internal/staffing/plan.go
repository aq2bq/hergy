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

// Apply can be blocked by environment drift, live readiness, or a removed member.
const (
	ApplyUnblocked ApplyBlock = iota
	ApplyEnvironmentChanged
	ApplyMemberNotReady
	ApplyMemberRemoved
)

// Plan chooses how to act on a member after observation. Environment drift
// requires a separate down/up rather than silently reusing its old pane.
type Plan struct {
	action  Action
	block   ApplyBlock
	changed bool
}

// Action returns the per-member decision.
func (p Plan) Action() Action { return p.action }

// ApplyBlock returns the reason PlanApply could not proceed.
func (p Plan) ApplyBlock() ApplyBlock { return p.block }

// Changed reports whether the member needs Apply or an explanation in the plan.
func (p Plan) Changed() bool { return p.changed }

// ConversationLost reports whether applying replaces this member's conversation.
func (p Plan) ConversationLost() bool { return p.action == Refresh }

// MemberReadiness is the terminal observation that affects a planned delivery.
type MemberReadiness uint8

// Only a member observed stopped can take a planned prompt.
const (
	MemberUnobserved MemberReadiness = iota
	MemberStopped
	MemberWorking
	MemberWaitingForPermission
)

// AllowsApply reports whether an observed live member can accept an Apply action.
func (r MemberReadiness) AllowsApply() bool { return r == MemberStopped }

// ApplySituation is what Staffing knows about a candidate and its settings.
type ApplySituation struct {
	Defined, Live, HasReceipt                       bool
	PromptChanged, StartChanged, EnvironmentChanged bool
	Readiness                                       MemberReadiness
}

// PlanApply chooses what to do about a roster or settings change.
func PlanApply(s ApplySituation) Plan {
	switch {
	case !s.Defined:
		if s.Live && s.HasReceipt {
			return Plan{block: ApplyMemberRemoved, changed: true}
		}
		return Plan{}
	case !s.Live:
		return Plan{action: Start, changed: true}
	case s.EnvironmentChanged:
		return Plan{block: ApplyEnvironmentChanged, changed: true}
	case !s.Readiness.AllowsApply():
		return Plan{block: ApplyMemberNotReady, changed: s.StartChanged || s.PromptChanged}
	case s.StartChanged:
		return Plan{action: Refresh, changed: true}
	default:
		return Plan{action: Reprompt, changed: s.PromptChanged}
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
