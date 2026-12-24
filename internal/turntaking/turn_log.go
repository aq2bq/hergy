package turntaking

import (
	"time"
)

type TurnLogKind uint8

const (
	OutsideTurnStarted TurnLogKind = iota
	TurnResolved
	DeliveryAttempted
	HandoffReturned
	QuestionFailed
	MemberDeparted
	LegacyDisplayRead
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

func (t *Team) DisplayTurn() DisplayTurn {
	return projectDisplayTurn(t.turnsLog)
}

func projectDisplayTurn(entries []turnLogEntry) DisplayTurn {
	outside := FromOutside(OutsideUnidentified)
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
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
			}
		case DeliveryAttempted:
			return DisplayTurn{Holder: entry.Handoff.To(), From: entry.Handoff.From(), Handoff: entry.Handoff.view(), Since: entry.At}
		case HandoffReturned:
			return DisplayTurn{Holder: outside, From: entry.Handoff.From(), Handoff: entry.Handoff.view(), Since: entry.At, Why: entry.Reason}
		case QuestionFailed:
			return DisplayTurn{Holder: outside, From: entry.Turn.agent.member.Party(), Since: entry.At, Why: Unanswered}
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

type TeamActivity uint8

const (
	Stalled TeamActivity = iota
	TeamWorking
	WaitingTurn
	WaitingAnswer
)

func (t *Team) Activity(watching bool) TeamActivity {
	working := false
	for _, member := range t.members {
		if member.agent == nil {
			continue
		}
		switch member.agent.readiness {
		case WaitingForPermission:
			return WaitingAnswer
		case Working:
			working = true
		}
	}
	display := t.DisplayTurn()
	if watching && !display.Since.IsZero() && display.Holder.member == nil {
		return WaitingTurn
	}
	if working {
		return TeamWorking
	}
	return Stalled
}

func (t *Team) LogLength() int { return len(t.turnsLog) }
