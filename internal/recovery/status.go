package recovery

import (
	"maps"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// MissedEveryReport distinguishes exhausted restarts from unsuccessful
// preparation or an older record whose attempt breakdown is unknown.
func (p Phase) MissedEveryReport() bool {
	return p.KnowsReportsMissed && p.ReportsMissed == MaxTries
}

// reportable identifies phases that have a recovery message.
func (p Phase) reportable() bool {
	switch state := p.State.(type) {
	case CheckingPhase, WaitingPhase, RestartingPhase:
		return true
	case NeedsPersonPhase:
		switch state.Cause.(type) {
		case ObservationUnavailable, ConversationUnavailable, AttemptsExhaustedCause:
			return true
		case UnknownCause:
		}
	case SettledPhase, EndedPhase, UnknownPhase:
	}
	return false
}

// StatusFor supplies the recovery phase unless the current report is ready.
func (r Record) StatusFor(member string, report Report) (Phase, bool) {
	p, found := r.Members[member]
	if !found {
		return Phase{State: SettledPhase{}}, false
	}
	return p, report != ReadyReport && p.reportable()
}

// Change is a phase that may need to be announced, or a return to service.
type Change struct {
	Member                                  string
	Previous                                Phase
	Current                                 Phase
	PreviousDisposition, CurrentDisposition RecipientDisposition
	Back                                    bool
	Elapsed                                 time.Duration
}

// Changes returns the announcements implied by the phases. The renderer
// can suppress adjacent phases that have the same text.
func (r Record) Changes(previous Record, at time.Time, before, now map[staffing.AgentRef]Presence) []Change {
	var changes []Change
	for _, label := range slices.Sorted(maps.Keys(r.Members)) {
		old, found := previous.Members[label]
		if !found {
			old = Phase{State: SettledPhase{}}
		}
		current := r.Members[label]
		_, settled := current.State.(SettledPhase)
		_, restarting := current.State.(RestartingPhase)
		switch {
		case settled && old.reportable():
			elapsed := at.Sub(r.Since)
			if r.Since.IsZero() {
				elapsed = elapsedWithoutEpoch(old.State, at)
			}
			changes = append(changes, Change{Member: label, Back: true, Elapsed: elapsed})
		case !restarting && current.reportable():
			changes = append(changes, Change{Member: label, Previous: old, Current: current,
				PreviousDisposition: previous.RecipientDisposition(previous.Instance, old.Agent, func() Presence { return before[old.Agent] }),
				CurrentDisposition:  r.RecipientDisposition(r.Instance, current.Agent, func() Presence { return now[current.Agent] }),
			})
		}
	}
	return changes
}

// Older files may lack the epoch that normally sets the start of the recovery.
func elapsedWithoutEpoch(previous PhaseState, at time.Time) time.Duration {
	var start time.Time
	switch state := previous.(type) {
	case CheckingPhase:
		start = state.Since
	case WaitingPhase:
		start = state.Since
	case RestartingPhase:
		start = state.Since
	case NeedsPersonPhase:
		switch cause := state.Cause.(type) {
		case ObservationUnavailable:
			start = cause.Since
		case ConversationUnavailable:
			start = cause.ObservedSince
			if cause.Claim != nil {
				start = cause.Claim.At
			}
		case AttemptsExhaustedCause, UnknownCause:
		}
	case SettledPhase, EndedPhase, UnknownPhase:
	}
	return at.Sub(start)
}

// StatusConversation prefers the conversation recorded by this recovery phase.
func (p Phase) StatusConversation(registered staffing.ConversationRef) staffing.ConversationRef {
	var conversation staffing.ConversationRef
	switch state := p.State.(type) {
	case RestartingPhase:
		conversation = state.Conversation
	case NeedsPersonPhase:
		if cause, ok := state.Cause.(ConversationUnavailable); ok {
			conversation = cause.Conversation
		}
	case SettledPhase, EndedPhase, CheckingPhase, WaitingPhase, UnknownPhase:
	}
	if conversation != "" {
		return conversation
	}
	return registered
}
