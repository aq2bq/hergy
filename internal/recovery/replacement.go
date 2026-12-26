package recovery

import (
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/staffing"
)

// PaneObservation is a read of the registered pane. Capture and process
// identity let a second read establish whether the pane changed.
//
//hergy:observation Record.ApproveReplacement ReplacementApproval.ConfirmPane for replacement authorization and final pane recheck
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

// replacementPane retains the observations that establish eligibility. The
// confirmation uses the same evidence and checks tty quiet again for a live pane.
type replacementPane struct {
	observed   PaneObservation
	observedAt time.Time
	shell      shellCheck
	rest       RestInterval
	pid        int
}

func (p replacementPane) valid() bool {
	return p.observed.Pane != "" && !p.observedAt.IsZero() && p.permits(p.observedAt)
}

func (p replacementPane) permits(now time.Time) bool {
	o := p.observed
	switch o.Presence {
	case Exited:
		return true
	case Shell:
		return (o.State == NoClassifier || o.State == Resting) &&
			o.QuietSince(p.shell.pane, p.shell.since, p.observedAt)
	case Live:
		return o.State == Resting && o.PID > 0 && o.PID == p.pid &&
			o.Started.Equal(p.rest.ProcessStarted) && p.rest.reachedGrace(p.observedAt) &&
			TerminalQuiet(o.LastInput, now)
	case Unavailable:
		return false
	default:
		return false
	}
}

// QuietSince checks two identical shell observations and the last tty access.
func (p PaneObservation) QuietSince(previous PaneObservation, since, now time.Time) bool {
	return p.Presence == Shell && p == previous && !since.IsZero() &&
		!now.Before(since.Add(shellQuiet)) && terminalQuietFor(p.LastInput, now, shellQuiet)
}

// MayClaim applies the observed pane condition to the offered replacement.
func (r *Record) MayClaim(req *Request, pane PaneObservation, now time.Time) bool {
	if req == nil {
		return false
	}
	req.pane = replacementPane{}
	if pane.Pane != req.Agent().Pane {
		return false
	}
	evidence := r.replacementEvidence(*req, pane, now)
	if !evidence.valid() {
		return false
	}
	req.pane = evidence
	return true
}

func (r *Record) replacementEvidence(req Request, pane PaneObservation, now time.Time) replacementPane {
	evidence := replacementPane{observed: pane, observedAt: now}
	switch pane.Presence {
	case Exited:
	case Live:
		delete(r.shellChecks, req.Agent())
		if live := req.live; live != nil && Reason(live.state.Reason) == Resting && live.state.Rest != nil {
			evidence.rest, evidence.pid = *live.state.Rest, live.state.PID
		}
	case Shell:
		sample, seen := r.shellChecks[req.Agent()]
		if !seen || pane != sample.pane {
			if r.shellChecks == nil {
				r.shellChecks = make(map[staffing.AgentRef]shellCheck)
			}
			sample = shellCheck{pane: pane, since: now}
			r.shellChecks[req.Agent()] = sample
		}
		evidence.shell = sample
	case Unavailable:
		delete(r.shellChecks, req.Agent())
	}
	return evidence
}

// ReplacementApproval authorizes starting one replacement for the observed
// agent and conversation. Only Recovery can issue it.
type ReplacementApproval struct {
	request staffing.ReplacementRequest
	pane    replacementPane
}

// ApproveReplacement checks the claimed attempt, its pane and the stored
// conversation after Staffing issues a request for the current agent.
func (r *Record) ApproveReplacement(claim Request, current staffing.Agent, request staffing.ReplacementRequest, pane PaneObservation, check staffing.ConversationCheck, registered staffing.ConversationRef) ReplacementApproval {
	p, found := r.Members[claim.Member()]
	if !found {
		return ReplacementApproval{}
	}
	state, restarting := p.State.(RestartingPhase)
	if !request.Valid() || request.Agent() != claim.Agent() || !check.Stored() || !restarting ||
		p.Try != claim.key.try+1 || state.Previous != claim.Agent().ID || p.Agent != claim.Agent() ||
		current.Ref != claim.Agent() || !claim.pane.valid() || pane != claim.pane.observed ||
		pane.Pane != claim.Agent().Pane || state.Conversation != check.Ref() {
		return ReplacementApproval{}
	}
	if current.Conversation.Active() != registered {
		return ReplacementApproval{}
	}
	return ReplacementApproval{request: request, pane: claim.pane}
}

// PrepareReplacement carries the claim to the registration lock, where the
// latest registered agent and its replacement request are available.
func (r *Record) PrepareReplacement(claim Request, pane PaneObservation, check staffing.ConversationCheck, registered staffing.ConversationRef) staffing.RecoveryReplacement {
	return staffing.NewRecoveryReplacement(func(launch *staffing.Launch, current staffing.Agent, request staffing.ReplacementRequest, id staffing.InvocationID, kind agentkind.Kind) (func(staffing.ReplacementObservation, time.Time) error, error) {
		approval := r.ApproveReplacement(claim, current, request, pane, check, registered)
		if _, err := approval.Begin(launch, id, kind); err != nil {
			return nil, err
		}
		return func(fresh staffing.ReplacementObservation, now time.Time) error {
			return approval.ConfirmPane(PaneObservation{
				Pane: fresh.Pane, Presence: Presence(fresh.Presence), State: Reason(fresh.State),
				PID: fresh.PID, LastInput: fresh.LastInput, Screen: fresh.Screen, Started: fresh.Started,
			}, now)
		}, nil
	})
}

// Begin consumes the Staffing request in the launch that issued it.
func (a ReplacementApproval) Begin(launch *staffing.Launch, id staffing.InvocationID, kind agentkind.Kind) (staffing.StartRequest, error) {
	if !a.request.Valid() || !a.pane.valid() {
		return staffing.StartRequest{}, staffing.ErrRunChanged
	}
	return launch.BeginReplacement(a.request, id, kind)
}

// ErrPaneChanged reports failed final verification of an approved pane.
var ErrPaneChanged = errors.New("recovery pane changed")

// ConfirmPane checks the last read immediately before physical placement.
func (a ReplacementApproval) ConfirmPane(after PaneObservation, now time.Time) error {
	if !a.pane.valid() || after != a.pane.observed || !a.pane.permits(now) {
		return ErrPaneChanged
	}
	return nil
}

// ReplacementFailure is Recovery's response to a failed placement.
type ReplacementFailure uint8

// A failed placement either consumes a retry or cancels the live-pane claim.
const (
	ReplacementRetry ReplacementFailure = iota + 1
	ReplacementCanceled
)

// ReplacementFailed cancels a changed live-pane check without spending a
// try. A failed read or a changed shell or exited pane uses the retry budget.
func (r *Record) ReplacementFailed(claim Request, cause error, now time.Time) ReplacementFailure {
	if claim.live != nil && claim.pane.observed.Presence == Live && errors.Is(cause, ErrPaneChanged) {
		r.cancelRestart(claim.Agent(), *claim.live)
		return ReplacementCanceled
	}
	r.Retry(claim.Member(), now)
	return ReplacementRetry
}

// AcceptReplacement records the invocation whose ready report we are waiting for.
func (r *Record) AcceptReplacement(claim Request, result staffing.ReplacementResult) bool {
	p, found := r.Members[claim.Member()]
	if !found {
		return false
	}
	state, restarting := p.State.(RestartingPhase)
	if !result.Valid() || !restarting || p.Try != claim.key.try+1 ||
		state.Previous != claim.Agent().ID || result.Current().Member != claim.Agent().Member ||
		result.Replacement().Previous.ID != claim.Agent().ID ||
		result.Replacement().Previous.Pane != claim.Agent().Pane {
		return false
	}
	state.AwaitingReport = result.Current()
	p.State = state
	r.Members[claim.Member()] = p
	delete(r.shellChecks, claim.Agent())
	return true
}

// ObservationInterrupted ends rest and shell checks when the terminal feed
// disconnects, even when it later reconnects to the same server instance.
func (r *Record) ObservationInterrupted(launch staffing.LaunchRef) bool {
	if !r.BelongsTo(launch) {
		return false
	}
	clear(r.shellChecks)
	changed := false
	for label, phase := range r.Members {
		if state, ok := phase.State.(WaitingPhase); ok && state.Rest != nil {
			state.Rest = nil
			phase.State = state
			r.Members[label] = phase
			changed = true
		}
	}
	return changed
}
