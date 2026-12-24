package recovery

import (
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/staffing"
)

// PaneObservation is a read of the registered pane. Capture and process
// identity let a second read establish whether the pane changed.
type PaneObservation struct {
	Pane      staffing.PaneRef
	Presence  Presence
	State     Reason
	PID       int
	LastInput time.Time
	Screen    string
	Started   time.Time
}

const shellQuiet = 10 * time.Second

type shellCheck struct {
	pane  PaneObservation
	since time.Time
}

// QuietSince checks two identical observations and the last tty access.
func (p PaneObservation) QuietSince(previous PaneObservation, since, now time.Time) bool {
	return p.Presence == Shell && p == previous && !now.Before(since.Add(shellQuiet)) &&
		!p.LastInput.IsZero() && !p.LastInput.After(now.Add(-shellQuiet))
}

// MayClaim applies the observed pane condition to the offered replacement.
func (r *Record) MayClaim(req *Request, pane PaneObservation, now time.Time) bool {
	if req == nil || pane.Pane != req.Agent.Pane {
		return false
	}
	if !r.paneEligible(*req, pane, now) {
		return false
	}
	req.pane = pane
	return true
}

func (r *Record) paneEligible(req Request, pane PaneObservation, now time.Time) bool {
	switch pane.Presence {
	case Exited:
		return true
	case Live:
		delete(r.shellChecks, req.Agent)
		return pane.State == Resting && req.phase.On == Resting && pane.PID == req.phase.PID &&
			TerminalQuiet(pane.LastInput, now)
	case Shell:
		last, ok := r.shellChecks[req.Agent]
		if !ok || pane != last.pane {
			if r.shellChecks == nil {
				r.shellChecks = make(map[staffing.AgentRef]shellCheck)
			}
			r.shellChecks[req.Agent] = shellCheck{pane: pane, since: now}
			return false
		}
		return pane.QuietSince(last.pane, last.since, now)
	default:
		delete(r.shellChecks, req.Agent)
		return false
	}
}

// ReplacementApproval authorizes starting one replacement for the observed
// agent and conversation. Only Recovery can issue it.
type ReplacementApproval struct {
	request staffing.ReplacementRequest
	pane    PaneObservation
}

// ApproveReplacement checks the claimed attempt, its pane and the stored
// conversation after Staffing issues a request for the current agent.
func (r *Record) ApproveReplacement(claim Request, current staffing.Agent, request staffing.ReplacementRequest, pane PaneObservation, check staffing.ConversationCheck, registered staffing.ConversationRef) ReplacementApproval {
	p := r.Members[claim.Member()]
	if !request.Valid() || request.Agent() != claim.Agent || !check.Stored() || p.Kind != Restarting ||
		p.Try != claim.phase.Try+1 || p.Previous != claim.Agent.ID || p.Agent != claim.Agent ||
		current.Ref != claim.Agent || pane.Pane == "" || pane != claim.pane || p.Session != check.Ref() {
		return ReplacementApproval{}
	}
	if current.Conversation.Active() != registered {
		return ReplacementApproval{}
	}
	return ReplacementApproval{request: request, pane: pane}
}

// Begin consumes the Staffing request in the launch that issued it.
func (a ReplacementApproval) Begin(launch *staffing.Launch, id staffing.InvocationID, kind agentkind.Kind) (staffing.StartRequest, error) {
	if !a.request.Valid() {
		return staffing.StartRequest{}, staffing.ErrRunChanged
	}
	return launch.BeginReplacement(a.request, id, kind)
}

// ErrPaneChanged reports failed final verification of an approved pane.
var ErrPaneChanged = errors.New("recovery pane changed")

// ConfirmPane checks the last read immediately before physical placement.
func (a ReplacementApproval) ConfirmPane(after PaneObservation, now time.Time) error {
	if a.pane.Pane == "" || after != a.pane {
		return ErrPaneChanged
	}
	switch after.Presence {
	case Shell, Exited:
		return nil
	case Live:
		if after.State == Resting && TerminalQuiet(after.LastInput, now) {
			return nil
		}
	}
	return ErrPaneChanged
}

// AcceptReplacement records the invocation whose ready report we are waiting for.
func (r *Record) AcceptReplacement(claim Request, result staffing.ReplacementResult) bool {
	p := r.Members[claim.Member()]
	if !result.Valid() || p.Kind != Restarting || p.Try != claim.phase.Try+1 ||
		p.Previous != claim.Agent.ID || result.Current().Member != claim.Agent.Member ||
		result.Replacement().Previous.ID != claim.Agent.ID ||
		result.Replacement().Previous.Pane != claim.Agent.Pane {
		return false
	}
	p.AwaitingReport = result.Current()
	r.Members[claim.Member()] = p
	delete(r.shellChecks, claim.Agent)
	return true
}

// ExitDisposition states whether Recovery still expects to replace an exited
// agent. It is issued only for the current, identified agent.
type ExitDisposition struct {
	agent   staffing.AgentRef
	pending bool
}

// Valid reports whether the value contains a Recovery decision.
func (d ExitDisposition) Valid() bool { return d.agent.ID != "" }

// Agent identifies the agent to which the decision applies.
func (d ExitDisposition) Agent() staffing.AgentRef { return d.agent }

// ReplacementPending reports whether this agent might still be replaced.
func (d ExitDisposition) ReplacementPending() bool { return d.pending }

// ExitDisposition resolves a Staffing exit against the observed recovery phase.
func (r Record) ExitDisposition(exit staffing.AgentExited) (ExitDisposition, bool) {
	if !exit.Valid() || exit.Agent().Member.Launch != r.Generation {
		return ExitDisposition{}, false
	}
	p := r.Members[exit.Agent().Member.Name]
	if p.Agent != exit.Agent() {
		return ExitDisposition{}, false
	}
	switch p.Kind {
	case Checking, Waiting, Restarting:
		return ExitDisposition{agent: p.Agent, pending: true}, true
	case NeedsPerson, Ended:
		return ExitDisposition{agent: p.Agent}, true
	default:
		return ExitDisposition{}, false
	}
}
