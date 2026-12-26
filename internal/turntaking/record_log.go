package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// TurnLogKind identifies the fact stored in a checkpoint log entry.
type TurnLogKind uint8

// Log kinds keep their checkpoint values.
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

// TurnResultKind is the resolution code stored in a checkpoint log entry.
type TurnResultKind uint8

// Resolution codes keep their checkpoint values.
const (
	// TurnRested and the remaining outcomes describe completion and handoff actions.
	TurnRested TurnResultKind = iota
	TurnPassed
	TurnReturnedToOutside
	TurnAsked
	AnswerBoxed
	AnswerDelivered
	TurnEndUnseen
	QuestionBoxed
	QuestionUpdated
)

// TurnLogRecord preserves an ordered fact for projecting the turn display.
type TurnLogRecord struct {
	Kind       TurnLogKind
	At         time.Time
	Turn       *TurnRecord
	Handoff    *HandoffRecord
	Member     *MemberRecord
	Resolution TurnResultKind
	Reason     OutsideReason
	Legacy     *LegacyDisplayRecord
}

// LegacyResolution lets a watcher that skips passed resolutions show the same
// outside holder after a handoff to another team instance.
func (r TurnLogRecord) LegacyResolution() TurnResultKind {
	if r.Kind == TurnResolved && r.Resolution == TurnPassed && r.Turn != nil &&
		r.Turn.Tell != nil && r.Turn.Tell.To.Address != (staffing.TeamAddress{}) {
		return TurnRested
	}
	return r.Resolution
}

// LegacyDisplayRecord is the display observed in an imported file.
type LegacyDisplayRecord struct {
	Holder, From           string
	HolderParty, FromParty PartyRecord
	Since                  time.Time
	Why                    OutsideReason
}

func (w *recordWriter) writeLog(entry turnLogEntry) TurnLogRecord {
	line := TurnLogRecord{At: entry.At}
	switch fact := entry.Fact.(type) {
	case outsideTurnStartedFact:
		line.Kind, line.Turn = OutsideTurnStarted, w.turn(fact.Turn)
	case turnResolvedFact:
		line.Kind, line.Turn = TurnResolved, w.turn(fact.Turn)
		w.writeLogResolution(&line, fact.Resolution)
	case deliveryAttemptedFact:
		line.Kind, line.Handoff = DeliveryAttempted, w.handoff(fact.Handoff)
	case handoffReturnedFact:
		line.Kind, line.Handoff, line.Reason = HandoffReturned, w.handoff(fact.Handoff), fact.Reason
	case questionFailedFact:
		line.Kind, line.Turn = QuestionFailed, w.turn(fact.Turn)
	case memberDepartedFact:
		line.Kind, line.Member = MemberDeparted, w.member(fact.Member)
	case holderExitedFact:
		line.Kind, line.Member = HolderExited, w.member(fact.Member)
	case legacyDisplayReadFact:
		display := fact.Display
		line.Kind = LegacyDisplayRead
		line.Legacy = &LegacyDisplayRecord{Holder: display.legacyHolder, From: display.legacyFrom,
			HolderParty: w.party(display.Holder), FromParty: w.party(display.From), Since: display.Since, Why: display.Why}
	}
	return line
}

func (w *recordWriter) writeLogResolution(line *TurnLogRecord, resolution turnResolution) {
	switch resolution := resolution.(type) {
	case restedResolution:
		line.Resolution = TurnRested
	case passedResolution:
		line.Resolution = TurnPassed
	case returnedToOutsideResolution:
		line.Resolution, line.Reason = TurnReturnedToOutside, resolution.Reason
	case askedResolution:
		line.Resolution, line.Handoff = TurnAsked, w.handoff(resolution.Handoff)
	case restoredAskedWithoutHandoff:
		line.Resolution = TurnAsked
	case answerBoxedResolution:
		line.Resolution = AnswerBoxed
	case answerDeliveredResolution:
		line.Resolution = AnswerDelivered
	case endUnseenResolution:
		line.Resolution = TurnEndUnseen
	case questionBoxedResolution:
		line.Resolution = QuestionBoxed
	case questionUpdatedResolution:
		line.Resolution = QuestionUpdated
	case unknownResolution:
		line.Resolution = TurnResultKind(resolution.Code)
	}
}

func (r *recordReader) readLogFact(line TurnLogRecord) turnLogFact {
	switch line.Kind {
	case OutsideTurnStarted:
		if turn := r.turn(line.Turn); turn != nil {
			return outsideTurnStartedFact{Turn: turn}
		}
	case TurnResolved:
		if turn := r.turn(line.Turn); turn != nil {
			return turnResolvedFact{Turn: turn, Resolution: r.readLogResolution(line)}
		}
	case DeliveryAttempted:
		if handoff := r.handoff(line.Handoff); handoff != nil {
			return deliveryAttemptedFact{Handoff: handoff}
		}
	case HandoffReturned:
		if handoff := r.handoff(line.Handoff); handoff != nil {
			return handoffReturnedFact{Handoff: handoff, Reason: line.Reason}
		}
	case QuestionFailed:
		if turn := r.turn(line.Turn); turn != nil {
			return questionFailedFact{Turn: turn}
		}
	case MemberDeparted:
		if member := r.member(line.Member); member != nil {
			return memberDepartedFact{Member: member}
		}
	case HolderExited:
		if member := r.member(line.Member); member != nil {
			return holderExitedFact{Member: member}
		}
	case LegacyDisplayRead:
		if display := line.Legacy; display != nil {
			return legacyDisplayReadFact{Display: DisplayTurn{Holder: r.party(display.HolderParty), From: r.party(display.FromParty),
				Since: display.Since, Why: display.Why, legacyDisplay: true, legacyHolder: display.Holder, legacyFrom: display.From}}
		}
	}
	return nil
}

func (r *recordReader) readLogResolution(line TurnLogRecord) turnResolution {
	switch line.Resolution {
	case TurnRested:
		return restedResolution{}
	case TurnPassed:
		return passedResolution{}
	case TurnReturnedToOutside:
		return returnedToOutsideResolution{Reason: line.Reason}
	case TurnAsked:
		if handoff := r.handoff(line.Handoff); handoff != nil {
			return askedResolution{Handoff: handoff}
		}
		return restoredAskedWithoutHandoff{}
	case AnswerBoxed:
		return answerBoxedResolution{}
	case AnswerDelivered:
		return answerDeliveredResolution{}
	case TurnEndUnseen:
		return endUnseenResolution{}
	case QuestionBoxed:
		return questionBoxedResolution{}
	case QuestionUpdated:
		return questionUpdatedResolution{}
	default:
		return unknownResolution{Code: uint8(line.Resolution)}
	}
}
