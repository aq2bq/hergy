package turntaking

import (
	"slices"
	"time"
)

// TurnLogKind distinguishes the facts the watcher records.
type TurnLogKind uint8

// Log kinds describe changes recorded by the watcher.
const (
	// OutsideTurnStarted and the remaining kinds describe observable changes.
	OutsideTurnStarted TurnLogKind = iota
	TurnResolved
	DeliveryAttempted
	HandoffReturned
	QuestionFailed
	MemberDeparted
	LegacyDisplayRead
	HolderExited
)

// TurnLogEntry is one ordered turn-taking fact. Entries with identical
// timestamps are still ordered by their position in the log.
type turnLogEntry struct {
	Kind       TurnLogKind
	At         time.Time
	Turn       *turn
	Resolution TurnResultKind
	Handoff    *handoff
	Reason     OutsideReason
	Member     *Member
	Legacy     *DisplayTurn
}

func (t *Instance) logTurnResult(result turnResult, at time.Time) turnResult {
	entry := turnLogEntry{Kind: TurnResolved, At: at, Turn: result.Turn}
	switch outcome := result.Outcome.(type) {
	case restedOutcome:
		entry.Resolution = TurnRested
	case passedOutcome:
		entry.Resolution = TurnPassed
	case returnedToOutsideOutcome:
		entry.Resolution, entry.Reason = TurnReturnedToOutside, outcome.Why
	case askedOutcome:
		entry.Resolution = TurnAsked
		outcome.Question.askedAt = at
		for _, handoff := range outcome.Question.handoffs {
			if handoff.From().member != nil {
				entry.Handoff = handoff
			}
		}
	case answerBoxedOutcome:
		entry.Resolution = AnswerBoxed
	case answerDeliveredOutcome:
		entry.Resolution = AnswerDelivered
	case endUnseenOutcome:
		entry.Resolution = TurnEndUnseen
	case questionBoxedOutcome:
		entry.Resolution = QuestionBoxed
	case questionUpdatedOutcome:
		entry.Resolution = QuestionUpdated
	}
	t.turnsLog = append(t.turnsLog, entry)
	return result
}

// DisplayTurn reads the last log entry that sets the display.
func (t *Instance) DisplayTurn() DisplayTurn {
	return projectDisplayTurn(t.turnsLog)
}

func projectDisplayTurn(entries []turnLogEntry) DisplayTurn {
	outside := FromOutside(OutsideUnidentified)
	for i, entry := range slices.Backward(entries) {

		switch entry.Kind {
		case LegacyDisplayRead:
			return *entry.Legacy
		case OutsideTurnStarted:
			return DisplayTurn{Holder: entry.Turn.agent.member.Party(), From: outside, Since: entry.At}
		case TurnResolved:
			member := entry.Turn.agent.member.Party()
			switch entry.Resolution {
			case TurnRested, TurnReturnedToOutside:
				return DisplayTurn{Holder: outside, From: member, Since: entry.At, Why: entry.Reason}
			case TurnAsked:
				if entry.Handoff == nil {
					return DisplayTurn{Holder: member, From: outside, Since: entry.At}
				}
				return DisplayTurn{Holder: member, From: entry.Handoff.From(), Handoff: entry.Handoff.view(), Since: entry.At}
			case TurnPassed, AnswerBoxed, AnswerDelivered, TurnEndUnseen, QuestionBoxed, QuestionUpdated:
				// These records do not change the display.

			}
		case DeliveryAttempted:
			return DisplayTurn{Holder: entry.Handoff.To(), From: entry.Handoff.From(), Handoff: entry.Handoff.view(), Since: entry.At}
		case HandoffReturned:
			return DisplayTurn{Holder: outside, From: entry.Handoff.From(), Handoff: entry.Handoff.view(), Since: entry.At, Why: entry.Reason}
		case QuestionFailed:
			return DisplayTurn{Holder: outside, From: entry.Turn.agent.member.Party(), Since: entry.At, Why: Unanswered}
		case HolderExited:
			return DisplayTurn{Holder: outside, From: entry.Member.Party(), Since: entry.At, Why: RecipientExited}
		case MemberDeparted:
			previous := projectDisplayTurn(entries[:i])
			if previous.Holder == entry.Member.Party() {
				return DisplayTurn{Holder: outside, From: entry.Member.Party(), Since: entry.At, Why: Unanswered}
			}
			return previous
		}
	}
	return DisplayTurn{}
}

// labels keeps the names witnessed in an imported display.
func (d DisplayTurn) labels() (holder, from string) {
	if d.legacyDisplay {
		return d.legacyHolder, d.legacyFrom
	}
	if d.Since.IsZero() {
		return "human", ""
	}
	return d.Holder.Label(), d.From.Label()
}

// LogLength reports how many records the watcher has written.
func (t *Instance) LogLength() int { return len(t.turnsLog) }
