// Package turns adapts the watcher notes, files, and terminal actions.
package turns

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// Human is the outside of the loop: the person today, a parent team one day
// (d-b024). It is who holds the turn when no member does, who opens a turn that
// no member opened, and where a turn goes when hergy cannot tell where else.
const Human = "human"

// Nobody is a member's answer that its result is for no one: the loop rests,
// and the outside is told.
const Nobody = "nobody"

// State is the legacy file view used by hergy status and the turn screen.
// Turn-taking owns the live model and projects this view for those readers.
type State = turntaking.LegacyState

// Opening is one party opening a member's turn: who, and when.
type Opening = turntaking.LegacyOpening

// Question is what hergy sent a member whose turn ended unhanded.
type Question = turntaking.LegacyQuestion

// Rest is one turn that ended as the outside's while later openings waited.
type Rest = turntaking.LegacyRest

// OpenGrace is how long a member that rested stays stopped before a tell that
// came during that turn is taken as answered in it: a harness that starts a
// new turn for a queued message does so within a second or two; one that
// folded it into the running turn starts nothing.
const OpenGrace = turntaking.OpenGrace

// Stop is one stop as Rex reported it: its seq and when the watcher saw it.
type Stop = turntaking.LegacyStop

// Handoff is one member's hergy tell as the state keeps it: when, and to whom
// (a short name, or Human).
type Handoff = turntaking.LegacyTell

// Tell is one hergy tell as hergy turns reads it: who handed what turn to
// whom. From is a member's short name, or "" for the person. To is a short
// name, or Human when the member marked its text as the person's.
type Tell struct {
	From         string             `json:"from"`
	To           string             `json:"to"`
	At           time.Time          `json:"at"`
	Body         string             `json:"body,omitempty"`
	OriginPane   string             `json:"origin_pane,omitempty"`
	OriginMember staffing.MemberRef `json:"origin_member,omitzero"`
}

// Why the human came to hold the turn.
const (
	// WhySilent: the member stopped without writing a line while members waited
	// for it, so there is nothing to hand on and nothing to ask about.
	WhySilent = string(turntaking.Silent)
	// WhyNobody: the member answered that its result is for nobody.
	WhyNobody = string(turntaking.Nobody)
	// WhyUnclear: the member's answer named no one candidate.
	WhyUnclear = string(turntaking.Unclear)
	// WhyUnanswered: the member could not be asked (absent, blocked, or it
	// never started).
	WhyUnanswered = string(turntaking.Unanswered)
	// WhyUndelivered: hergy handed the turn on as the member answered and the
	// recipient never started after a retry,
	// so the person is told (d-b4b5).
	WhyUndelivered = string(turntaking.DeliveryUndelivered)
)

// IsHuman reports whether a command names the outside.
func IsHuman(name string) bool { return turntaking.NamesOutside(name) }
