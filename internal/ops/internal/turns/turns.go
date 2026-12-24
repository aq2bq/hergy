// Package turns adapts the watcher notes, files, and terminal actions.
package turns

import (
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"

	"time"
)

// Human is the outside of the loop: the person today, a parent team one day
// (d-b024). It is who holds the turn when no member does, who opens a turn that
// no member opened, and where a turn goes when hergy cannot tell where else.
const Human = "human"

// Nobody is a member's answer that its result is for no one: the loop rests,
// and the outside is told.
const Nobody = "nobody"

// Herdr's agent_status values the step reads.
const (
	working = "working"
	blocked = "blocked"
)

// State is one running team's turn: the holder, who handed it to them, who has
// opened whose turn and not been answered, what waits in the box, what hergy
// has asked, and the stops hergy already acted on. hergy turns keeps it in one
// file (Path) so hergy status and the screens read the same answer.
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

// Stop is one stop as herdr saw it: its seq and when the watcher saw it.
type Stop = turntaking.LegacyStop

// Message is one thing a party wrote for another: who wrote it, when it
// stopped, and the text it wrote in its pane during that turn.
type Message = turntaking.LegacyMessage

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

// Agent is one live agent of the team, as hergy turns read it from herdr.
type Agent struct {
	// Name is the short name: a member's, or a hired worker's.
	Name string
	// Hirer is the member that hired a worker, by short name; empty for a member.
	// A worker's turn no one opened is the hirer's opening (d-3baa).
	Hirer string
	// Status is herdr's agent_status: working, idle, done, blocked, unknown.
	Status string
	// Seq is herdr's state_change_seq.
	Seq int
	// DoneCloses lets a newer done report finish this agent's turn after a grace.
	DoneCloses bool
	StatusAt   time.Time
}

type Kind string

const (
	// Deliver hands Messages to To, now: `herdr agent prompt To`.
	Deliver Kind = "deliver"
	// Box keeps the message for To, who is working; nothing is sent.
	Box Kind = "box"
	// ToHuman makes the human the holder: the pane is left as it is, the state
	// says why, and the screens show it.
	ToHuman Kind = "to-human"
	// Started notes that the person started To's turn (typed in the pane):
	// nothing is sent.
	Started Kind = "started"
	// Told notes that From handed the turn to To with hergy tell: nothing is
	// sent, the tell did that.
	Told Kind = "told"
	// Rested notes that From's turn, which the outside opened, ended: its reply
	// is the outside's and nothing is sent (d-b024).
	Rested Kind = "rested"
	// Ask sends To the question: who is the result for? Candidates and Waiting
	// say who it may name and who waits (d-80a5).
	Ask Kind = "ask"
	// Passed notes that From handed its turn on itself (a tell in the turn), so
	// hergy has nothing to do; the state moved on.
	Passed Kind = "passed"
	// Dropped notes that From's signal came for a stop already acted on from
	// the pane, so it is not acted on again (d-5f1a).
	Dropped Kind = "dropped"
)

// How a turn was seen to end.
const (
	// RouteSignal: the harness said so.
	RouteSignal = "signal"
	// RouteLate: herdr saw a wired member stop and no signal came within
	// SignalGrace, so the pane was read.
	RouteLate = "late"
)

// Action is one thing the step decided.
type Action struct {
	ModelDelivery turntaking.BoxDelivery
	ModelQuestion turntaking.Question
	Kind          Kind
	To, From      string
	Messages      []Message
	// Why is a Why constant for ToHuman.
	Why string
	// Candidates and Waiting are the Ask's: who the answer may name, and who
	// waits for it.
	Candidates, Waiting []string
	// Route is how From's turn was seen to end (a Route constant), and Source
	// the harness that spoke for RouteSignal. The box emptying into a member and
	// a tell have neither.
	Route, Source string
}

// Why the human came to hold the turn.
const (
	// WhySilent: the member stopped without writing a line while members waited
	// for it, so there is nothing to hand on and nothing to ask about.
	WhySilent = "silent"
	// WhyNobody: the member answered that its result is for nobody.
	WhyNobody = "nobody"
	// WhyUnclear: the member's answer named no one candidate.
	WhyUnclear = "unclear"
	// WhyUnanswered: the member could not be asked (absent, blocked, or it
	// never started).
	WhyUnanswered = "unanswered"
	// WhyUndelivered: hergy handed the turn on as the member answered and the
	// recipient never started (herdr saw no working state, after one more try),
	// so the person is told (d-b4b5).
	WhyUndelivered = "undelivered"
)

// Undelivered records that a delivery to the holder did not land: the human
// holds the turn, and the state says why.
func IsHuman(name string) bool { return turntaking.NamesOutside(name) }
