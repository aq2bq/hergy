package sessionlog

import (
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// RecordedConversation is a period that the launch history attributes to one
// conversation, or the reason the history has no usable native reference.
type RecordedConversation struct {
	Name   string
	Use    staffing.ConversationUse
	Reason Reason
}

// Conversations attributes each observed native reference to its recorded
// attempt. observe supplies the most recent confirmed reading of a live pane.
func (r ArchivedRun) Conversations(team name.TeamName, observe func(Record) time.Time) []RecordedConversation {
	var out []RecordedConversation
	for _, attempt := range Attempts(r.Records, r.Generation) {
		start := attempt.Start
		conversation := RecordedConversation{Name: start.Name, Use: staffing.ConversationUse{
			Owner: staffing.ConversationOwnerInference{Team: team.String(), Generation: r.Generation, Agent: start.Agent, Worker: start.Worker},
		}}
		if conversation.Name == "" {
			conversation.Name = start.Agent
		}
		if start.RequestedAt != nil {
			conversation.Use.Start = *start.RequestedAt
		}
		refs, reason := attempt.conversations()
		if len(refs) == 0 {
			conversation.Reason = reason
			out = append(out, conversation)
			continue
		}
		conversation.Use.End = attempt.observedEnd(observe)
		conversation.Use.Complete = validBounds(conversation.Use.Start, conversation.Use.End)
		for _, ref := range refs {
			conversation.Use.Key = staffing.ConversationKey(ref)
			out = append(out, conversation)
		}
	}
	return out
}

func (a Attempt) conversations() ([]SessionID, Reason) {
	var refs []SessionID
	reason := Missing
	for _, observation := range a.Observations {
		if id, ok := observation.SessionID(); ok {
			if !slices.Contains(refs, id) {
				refs = append(refs, id)
			}
		} else if observation.Reason != "" {
			reason = observation.Reason
		} else if observation.Reference != nil {
			reason = InvalidReference
		}
	}
	return refs, reason
}

func (a Attempt) observedEnd(observe func(Record) time.Time) time.Time {
	if end := a.End(time.Time{}); !end.IsZero() {
		return end
	}
	return a.End(observe(a.Start))
}

// DamageBounds bounds unknown references by the entire launch history. Missing
// attempt boundaries leave the damaged reference unbounded.
func (r ArchivedRun) DamageBounds(observe func(Record) time.Time, liveThrough func() time.Time) staffing.ConversationDamage {
	var start, end time.Time
	for _, record := range r.Records {
		if record.Phase == Began && !record.At.IsZero() && (start.IsZero() || record.At.Before(start)) {
			start = record.At
		}
	}
	for _, attempt := range Attempts(r.Records, r.Generation) {
		if attempt.Start.Reason == StartFailed {
			continue
		}
		from := attempt.Start.RequestedAt
		to := attempt.observedEnd(observe)
		if from == nil || !validBounds(*from, to) {
			return staffing.ConversationDamage{}
		}
		if start.IsZero() || from.Before(start) {
			start = *from
		}
		if to.After(end) {
			end = to
		}
	}
	if at := liveThrough(); at.After(end) {
		end = at
	}
	return staffing.ConversationDamage{Start: start, End: end, Bounded: validBounds(start, end)}
}

func validBounds(start, end time.Time) bool {
	return !start.IsZero() && !end.IsZero() && !end.Before(start)
}
