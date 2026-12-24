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

func (t *Team) logTurnResult(result turnResult, at time.Time) turnResult {
	entry := turnLogEntry{Kind: TurnResolved, At: at, Turn: result.Turn, Resolution: result.Kind, Reason: result.Why}
	if result.Kind == TurnAsked {
		result.Question.askedAt = at
		for _, handoff := range result.Question.handoffs {
			if handoff.From().member != nil {
				entry.Handoff = handoff
			}
		}
	}
	t.turnsLog = append(t.turnsLog, entry)
	return result
}

// DisplayTurn reads the last log entry that sets the display.
func (t *Team) DisplayTurn() DisplayTurn {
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

// TeamActivity is the shared activity classification for the team.
type TeamActivity uint8

// Activity states describe the team’s current priority.
const (
	// Stalled and the remaining values describe what the team is doing.
	Stalled TeamActivity = iota
	TeamWorking
	WaitingTurn
	WaitingAnswer
)

// Activity applies the turn-related display precedence to current agents.
func (t *Team) Activity(watching bool) TeamActivity {
	working, blocked := false, false
	for _, member := range t.members {
		if member.agent != nil {
			working = working || member.agent.readiness == Working
			blocked = blocked || member.agent.readiness == WaitingForPermission
		}
	}
	display := t.DisplayReading()
	return display.Activity(watching, blocked, working)
}

// LogLength reports how many records the watcher has written.
func (t *Team) LogLength() int { return len(t.turnsLog) }
