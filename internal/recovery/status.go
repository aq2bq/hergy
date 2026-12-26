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
	switch p.State.(type) {
	case CheckingPhase, WaitingPhase, RestartingPhase:
		return true
	case NeedsPersonPhase:
		switch p.On {
		case MissingConversation, NoConversation, AttemptsExhausted, CannotTellIdle, NoObservation:
			return true
		default:
			return false
		}
	case SettledPhase, EndedPhase, UnknownPhase, nil:
	}
	return false
}

// StatusFor supplies the recovery phase unless the current report is ready.
func (r Record) StatusFor(member string, report Report) (Phase, bool) {
	p := r.Members[member]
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
		old, current := previous.Members[label], r.Members[label]
		switch {
		case inPhase[SettledPhase](current) && old.reportable():
			since := r.Since
			if since.IsZero() {
				since = old.Since
			}
			changes = append(changes, Change{Member: label, Back: true, Elapsed: at.Sub(since)})
		case !inPhase[RestartingPhase](current) && current.reportable():
			changes = append(changes, Change{Member: label, Previous: old, Current: current,
				PreviousDisposition: previous.RecipientDisposition(previous.Instance, old.Agent, func() Presence { return before[old.Agent] }),
				CurrentDisposition:  r.RecipientDisposition(r.Instance, current.Agent, func() Presence { return now[current.Agent] }),
			})
		}
	}
	return changes
}

// StatusConversation prefers the conversation recorded by this recovery phase.
func (p Phase) StatusConversation(registered staffing.ConversationRef) staffing.ConversationRef {
	if p.Conversation != "" {
		return p.Conversation
	}
	return registered
}
