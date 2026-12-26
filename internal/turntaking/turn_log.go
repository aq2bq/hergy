package turntaking

import (
	"slices"
	"time"
)

// turnLogEntry is one ordered turn-taking fact. Entries with identical
// timestamps are still ordered by their position in the log.
type turnLogEntry struct {
	At   time.Time
	Fact turnLogFact
}

//sumtype:decl
type turnLogFact interface{ turnLogFact() }

type (
	outsideTurnStartedFact struct{ Turn *turn }
	turnResolvedFact       struct {
		Turn       *turn
		Resolution turnResolution
	}
	deliveryAttemptedFact struct{ Handoff *handoff }
	handoffReturnedFact   struct {
		Handoff *handoff
		Reason  OutsideReason
	}
	questionFailedFact    struct{ Turn *turn }
	memberDepartedFact    struct{ Member *Member }
	holderExitedFact      struct{ Member *Member }
	legacyDisplayReadFact struct{ Display DisplayTurn }
)

func (outsideTurnStartedFact) turnLogFact() {}
func (turnResolvedFact) turnLogFact()       {}
func (deliveryAttemptedFact) turnLogFact()  {}
func (handoffReturnedFact) turnLogFact()    {}
func (questionFailedFact) turnLogFact()     {}
func (memberDepartedFact) turnLogFact()     {}
func (holderExitedFact) turnLogFact()       {}
func (legacyDisplayReadFact) turnLogFact()  {}

//sumtype:decl
type turnResolution interface{ turnResolution() }

type (
	restedResolution            struct{}
	passedResolution            struct{}
	returnedToOutsideResolution struct{ Reason OutsideReason }
	askedResolution             struct{ Handoff *handoff }
	askedWithoutHandoff         struct{}
	answerBoxedResolution       struct{}
	answerDeliveredResolution   struct{}
	endUnseenResolution         struct{}
	questionBoxedResolution     struct{}
	questionUpdatedResolution   struct{}
	unknownResolution           struct{ Code uint8 }
)

func (restedResolution) turnResolution()            {}
func (passedResolution) turnResolution()            {}
func (returnedToOutsideResolution) turnResolution() {}
func (askedResolution) turnResolution()             {}
func (askedWithoutHandoff) turnResolution()         {}
func (answerBoxedResolution) turnResolution()       {}
func (answerDeliveredResolution) turnResolution()   {}
func (endUnseenResolution) turnResolution()         {}
func (questionBoxedResolution) turnResolution()     {}
func (questionUpdatedResolution) turnResolution()   {}
func (unknownResolution) turnResolution()           {}

func (t *Instance) logTurnResult(result turnResult, at time.Time) turnResult {
	var resolution turnResolution
	switch outcome := result.Outcome.(type) {
	case restedOutcome:
		resolution = restedResolution{}
	case passedOutcome:
		resolution = passedResolution{}
	case returnedToOutsideOutcome:
		resolution = returnedToOutsideResolution{Reason: outcome.Why}
	case askedOutcome:
		outcome.Question.askedAt = at
		var opener *handoff
		for _, handoff := range outcome.Question.handoffs {
			if handoff.From().member != nil {
				opener = handoff
			}
		}
		if opener == nil {
			resolution = askedWithoutHandoff{}
		} else {
			resolution = askedResolution{Handoff: opener}
		}
	case answerBoxedOutcome:
		resolution = answerBoxedResolution{}
	case answerDeliveredOutcome:
		resolution = answerDeliveredResolution{}
	case endUnseenOutcome:
		resolution = endUnseenResolution{}
	case questionBoxedOutcome:
		resolution = questionBoxedResolution{}
	case questionUpdatedOutcome:
		resolution = questionUpdatedResolution{}
	}
	t.turnsLog = append(t.turnsLog, turnLogEntry{At: at, Fact: turnResolvedFact{Turn: result.Turn, Resolution: resolution}})
	return result
}

// DisplayTurn reads the last log entry that sets the display.
func (t *Instance) DisplayTurn() DisplayTurn {
	return projectDisplayTurn(t.turnsLog)
}

func projectDisplayTurn(entries []turnLogEntry) DisplayTurn {
	outside := FromOutside(OutsideUnidentified)
	for i, entry := range slices.Backward(entries) {
		switch fact := entry.Fact.(type) {
		case legacyDisplayReadFact:
			return fact.Display
		case outsideTurnStartedFact:
			return DisplayTurn{Holder: fact.Turn.agent.member.Party(), From: outside, Since: entry.At}
		case turnResolvedFact:
			member := fact.Turn.agent.member.Party()
			switch resolution := fact.Resolution.(type) {
			case restedResolution:
				return DisplayTurn{Holder: outside, From: member, Since: entry.At}
			case returnedToOutsideResolution:
				return DisplayTurn{Holder: outside, From: member, Since: entry.At, Why: resolution.Reason}
			case askedResolution:
				return DisplayTurn{Holder: member, From: resolution.Handoff.From(), Handoff: resolution.Handoff.view(), Since: entry.At}
			case askedWithoutHandoff:
				return DisplayTurn{Holder: member, From: outside, Since: entry.At}
			case passedResolution, answerBoxedResolution, answerDeliveredResolution, endUnseenResolution, questionBoxedResolution, questionUpdatedResolution, unknownResolution:
				// These records leave the preceding display in effect.
			}
		case deliveryAttemptedFact:
			return DisplayTurn{Holder: fact.Handoff.To(), From: fact.Handoff.From(), Handoff: fact.Handoff.view(), Since: entry.At}
		case handoffReturnedFact:
			return DisplayTurn{Holder: outside, From: fact.Handoff.From(), Handoff: fact.Handoff.view(), Since: entry.At, Why: fact.Reason}
		case questionFailedFact:
			return DisplayTurn{Holder: outside, From: fact.Turn.agent.member.Party(), Since: entry.At, Why: Unanswered}
		case holderExitedFact:
			return DisplayTurn{Holder: outside, From: fact.Member.Party(), Since: entry.At, Why: RecipientExited}
		case memberDepartedFact:
			previous := projectDisplayTurn(entries[:i])
			if previous.Holder == fact.Member.Party() {
				return DisplayTurn{Holder: outside, From: fact.Member.Party(), Since: entry.At, Why: Unanswered}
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
