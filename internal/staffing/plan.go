package staffing

import (
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"
)

// Action is a decision about applying configuration to one member.
type Action uint8

// Actions are the available outcomes of preflight for one member.
const (
	Cannot   Action = iota // No applicable action can be executed.
	Start                  // Start the member because it has no live placement.
	Refresh                // Replace the existing agent to apply startup changes.
	Reprompt               // Send the bootstrap prompt again while keeping the conversation.
)

// CanApply reports whether the action can be executed.
func (a Action) CanApply() bool { return a == Start || a == Refresh || a == Reprompt }

// ApplyBlock explains why a member with a drift cannot apply now.
type ApplyBlock uint8

// Apply can be blocked by environment drift, live readiness, or a removed member.
const (
	ApplyUnblocked          ApplyBlock = iota // No condition prevents applying the plan.
	ApplyEnvironmentChanged                   // Stop and start the team instance to change a live member’s environment.
	ApplyMemberNotReady                       // Wait until the live member can accept the planned delivery.
	ApplyMemberRemoved                        // Stop and start the team instance to remove this member.
)

// Plan chooses how to act on a member after observation. Environment drift
// requires a separate down/up rather than silently reusing its old pane.
type Plan struct {
	action    Action
	block     ApplyBlock
	changed   bool
	changes   []DeliveryChange
	oldRecord bool
}

// Action returns the per-member decision.
func (p Plan) Action() Action { return p.action }

// ApplyBlock returns the reason PlanApply could not proceed.
func (p Plan) ApplyBlock() ApplyBlock { return p.block }

// Changed reports whether the member needs Apply or an explanation in the plan.
func (p Plan) Changed() bool { return p.changed }

// ConversationLost reports whether applying replaces this member's conversation.
func (p Plan) ConversationLost() bool { return p.action == Refresh }

// Changes returns the settings changes visible for the observed member.
func (p Plan) Changes() []DeliveryChange { return slices.Clone(p.changes) }

// HasLegacyReceipt reports whether this live member lacks a recorded fingerprint.
func (p Plan) HasLegacyReceipt() bool { return p.oldRecord }

// ChangedWorkerProfiles lists the worker profile changes in the member's prompt.
func (p Plan) ChangedWorkerProfiles() []string {
	var purposes []string
	for _, change := range p.changes {
		if profile, ok := change.(WorkerProfileReplaced); ok {
			purposes = append(purposes, profile.Worker)
		}
	}
	return purposes
}

// MemberReadiness is the terminal observation that affects a planned delivery.
//
//hergy:observation MemberReadiness.AllowsApply Launch.PlanApply for deciding whether a planned prompt can be delivered
type MemberReadiness uint8

// Only a member observed stopped can take a planned prompt.
const (
	MemberUnobserved           MemberReadiness = iota // No live readiness observation is available.
	MemberStopped                                     // The member has stopped and can accept a planned delivery.
	MemberWorking                                     // The member is working.
	MemberWaitingForPermission                        // The member needs permission before it can proceed.
)

// AllowsApply reports whether an observed live member can accept an Apply action.
func (r MemberReadiness) AllowsApply() bool { return r == MemberStopped }

// applySituation is what Staffing knows about a candidate and its settings.
type applySituation struct {
	defined, live, hasReceipt                       bool
	promptChanged, startChanged, environmentChanged bool
	readiness                                       MemberReadiness
}

// planApply chooses what to do about a roster or settings change.
func planApply(s applySituation) Plan {
	switch {
	case !s.defined:
		if s.live && s.hasReceipt {
			return Plan{block: ApplyMemberRemoved, changed: true}
		}
		return Plan{}
	case !s.live:
		return Plan{action: Start, changed: true}
	case s.environmentChanged:
		return Plan{block: ApplyEnvironmentChanged, changed: true}
	case !s.readiness.AllowsApply():
		return Plan{block: ApplyMemberNotReady, changed: s.startChanged || s.promptChanged}
	case s.startChanged:
		return Plan{action: Refresh, changed: true}
	default:
		return Plan{action: Reprompt, changed: s.promptChanged}
	}
}

// PlacementAction selects replacement for an existing pane and allows creation only for apply.
func PlacementAction(pane PaneRef, allowStart bool) Action {
	if pane != "" {
		return Refresh
	}
	if allowStart {
		return Start
	}
	return Cannot
}

// PlacementCheck records the intended action for a selected member.
type PlacementCheck struct {
	Name   name.Seen
	Short  string
	Action Action
}

// PlacementChecks keeps the request's member order.
type PlacementChecks []PlacementCheck

// Refusal names the members without a pane when the operation requires one.
func (checks PlacementChecks) Refusal(teamInstance name.Seen, allowStart bool) *MissingPlacementPanes {
	var missing []string
	for _, check := range checks {
		switch {
		case check.Action == Cannot:
			missing = append(missing, check.Short)
		case check.Action == Start && !allowStart:
			missing = append(missing, name.ShortIn(check.Name, teamInstance).String())
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return &MissingPlacementPanes{Members: missing}
}

// MissingPlacementPanes lists the members in the order they were requested.
type MissingPlacementPanes struct{ Members []string }

func (e *MissingPlacementPanes) Error() string { return "selected members have no pane" }
