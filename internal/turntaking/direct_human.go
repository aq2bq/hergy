package turntaking

import (
	"slices"
	"time"
)

// DirectHumanActive reports whether direct input into a member's pane still
// has the turn. A tell from outside the team instance ends that dialogue.
func (t *Instance) DirectHumanActive() bool {
	var lastOutsideTell time.Time
	for _, entry := range slices.Backward(t.turnsLog) {
		switch fact := entry.Fact.(type) {
		case outsideTurnStartedFact:
			return (lastOutsideTell.IsZero() || lastOutsideTell.Before(entry.At)) && !t.outsideHandoffSince(entry.At)
		case turnResolvedFact:
			if _, returned := fact.Resolution.(returnedToOutsideResolution); returned {
				return false
			}
			// A confirmed team answer records a tell too. A late completion can
			// describe a tell preceding the direct input.
			if tell := fact.Turn.tell; tell.handsOutside() && tell.at.After(lastOutsideTell) {
				lastOutsideTell = tell.at
			}
		case deliveryAttemptedFact, handoffReturnedFact, questionFailedFact, memberDepartedFact, holderExitedFact, legacyDisplayReadFact:
			// These facts do not establish who owns the direct dialogue.
		}
	}
	return false
}

// Use the saved message and tell times for handoffs the watcher has recorded
// before delivery or before the sender's turn finishes.
func (t *Instance) outsideHandoffSince(start time.Time) bool {
	for _, h := range t.handoffs {
		if received, ok := h.legacyMessageTime(); h.from.member == nil && ok && !received.Before(start) {
			return true
		}
	}
	for _, m := range t.members {
		if tell := m.lastTell; tell.handsOutside() && !tell.at.Before(start) {
			return true
		}
	}
	return false
}

func (note *tell) handsOutside() bool {
	return note != nil && note.to.member == nil
}
