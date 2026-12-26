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
	Reason string
}

// Conversations attributes each observed native reference to its recorded
// attempt. observe supplies the most recent confirmed reading of a live pane.
func (r ArchivedRun) Conversations(teamInstance name.InstanceName, observe func(Record) time.Time) []RecordedConversation {
	var out []RecordedConversation
	for _, attempt := range Attempts(r.Records, r.Generation) {
		start := attempt.Start
		conversation := RecordedConversation{Name: start.Name, Use: staffing.ConversationUse{
			Owner: staffing.ConversationOwnerInference{Instance: teamInstance.String(), Generation: r.Generation, Agent: start.Agent, Worker: start.Worker},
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

func (a Attempt) conversations() ([]SessionID, string) {
	var refs []SessionID
	reason := ReasonCode(Missing)
	for _, observation := range a.Observations {
		if id, ok := observation.SessionID(); ok {
			if !slices.Contains(refs, id) {
				refs = append(refs, id)
			}
		} else if observation.Reason != NoReason {
			reason = observation.reasonCode()
		} else if observation.Reference != nil {
			reason = ReasonCode(InvalidReference)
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

// ConversationObservations supply the latest confirmed invocation and launch
// observations to the history reader.
type ConversationObservations struct {
	Invocation func(name.InstanceName, Record) time.Time
	Launch     func(name.InstanceName, string) time.Time
}

// ConversationCompetition is the history that may contain competing records.
type ConversationCompetition struct {
	Uses   []staffing.ConversationUse
	Damage []staffing.ConversationDamage
}

// CompetingConversations reads other recorded uses of the selected native
// references and damaged history that could obscure ownership.
func (l Log) CompetingConversations(selected History, generation string, uses []staffing.ConversationUse,
	observed ConversationObservations) (ConversationCompetition, error) {
	wanted := make(map[staffing.ConversationKey]bool)
	for _, use := range uses {
		if use.Complete {
			wanted[use.Key] = true
		}
	}
	if len(wanted) == 0 {
		return ConversationCompetition{}, nil
	}
	names, err := l.Instances()
	if err != nil {
		return ConversationCompetition{}, err
	}
	out := ConversationCompetition{Uses: slices.Clone(uses)}
	for _, teamInstance := range names {
		history := selected
		if teamInstance != selected.Instance {
			history, err = l.History(teamInstance)
			if err != nil {
				return ConversationCompetition{}, err
			}
		}
		out.addDamage(history.Unassigned, staffing.ConversationDamage{})
		for _, run := range history.Runs {
			if teamInstance != selected.Instance || run.Generation != generation {
				out.addRun(teamInstance, run, observed, wanted)
			}
		}
	}
	return out, nil
}

func (c *ConversationCompetition) addRun(teamInstance name.InstanceName, run ArchivedRun, observed ConversationObservations,
	wanted map[staffing.ConversationKey]bool) {
	invocation := func(record Record) time.Time { return observed.Invocation(teamInstance, record) }
	var damage staffing.ConversationDamage
	if slices.Contains(run.Damaged, SessionID{}) {
		damage = run.DamageBounds(invocation, func() time.Time { return observed.Launch(teamInstance, run.Generation) })
	}
	c.addDamage(run.Damaged, damage)
	for _, item := range run.Conversations(teamInstance, invocation) {
		if wanted[item.Use.Key] {
			c.Uses = append(c.Uses, item.Use)
		}
	}
}

func (c *ConversationCompetition) addDamage(refs []SessionID, damage staffing.ConversationDamage) {
	for _, ref := range refs {
		damage.Key = staffing.ConversationKey(ref)
		c.Damage = append(c.Damage, damage)
	}
}
