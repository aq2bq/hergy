package turntaking

import (
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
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
	answerBoxedResolution       struct{}
	answerDeliveredResolution   struct{}
	endUnseenResolution         struct{}
	questionBoxedResolution     struct{}
	questionUpdatedResolution   struct{}
	unknownResolution           struct{ Code uint8 }
)

// restoredAskedWithoutHandoff represents an older checkpoint's Asked entry with no opening handoff.
type restoredAskedWithoutHandoff struct{}

func (restedResolution) turnResolution()            {}
func (passedResolution) turnResolution()            {}
func (returnedToOutsideResolution) turnResolution() {}
func (askedResolution) turnResolution()             {}
func (restoredAskedWithoutHandoff) turnResolution() {}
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
		resolution = askedResolution{Handoff: outcome.Opener}
	case teamAnswerOutcome:
		return result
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
			case restoredAskedWithoutHandoff:
				return DisplayTurn{Holder: member, From: outside, Since: entry.At}
			case passedResolution:
				if tell := fact.Turn.tell; tell != nil && tell.to.teamParty() {
					return DisplayTurn{Holder: tell.to, From: member, Since: entry.At, teamPass: fact.Turn}
				}
			case answerBoxedResolution, answerDeliveredResolution, endUnseenResolution, questionBoxedResolution, questionUpdatedResolution, unknownResolution:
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

// TeamRecipient identifies the recipient launch of the displayed team handoff.
func (d DisplayTurn) TeamRecipient() (staffing.TeamAddress, staffing.Run, bool) {
	if d.teamPass == nil {
		return staffing.TeamAddress{}, staffing.Run{}, false
	}
	address := d.Holder.address
	return address, staffing.Run{Instance: address.Instance.String(), Launch: d.Holder.outsideMember.Launch}, true
}

// ReturnTurnFromTeam records the loss of the displayed handoff if it is still current.
func (t *Instance) ReturnTurnFromTeam(held DisplayTurn, why OutsideReason, at time.Time) bool {
	if held.teamPass == nil || t.DisplayTurn().teamPass != held.teamPass {
		return false
	}
	for _, member := range t.members {
		if agent := member.agent; agent != nil && agent.current != nil &&
			agent.current.start != NextTurnInference && agent.current.startedAt.After(held.Since) {
			return false
		}
	}
	t.logTurnResult(turnResult{Turn: held.teamPass, Outcome: returnedToOutsideOutcome{Why: why}}, at)
	return true
}

// LegacyLabels gives the v0.17 projection its holder and sender names.
func (d DisplayTurn) LegacyLabels() (holder, from string) {
	return d.labels(func(p Party) string {
		if p.member == nil {
			return "human"
		}
		return p.Label()
	})
}

// labels keeps the names witnessed in an imported display.
func (d DisplayTurn) labels(label func(Party) string) (holder, from string) {
	if d.legacyDisplay {
		return d.legacyHolder, d.legacyFrom
	}
	if d.Since.IsZero() {
		return "human", ""
	}
	return label(d.Holder), label(d.From)
}

// LogLength reports how many records the watcher has written.
func (t *Instance) LogLength() int { return len(t.turnsLog) }
