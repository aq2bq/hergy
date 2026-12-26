package turntaking

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// TurnHolder identifies the holder for the visible turn line.
//
//sumtype:decl
type TurnHolder interface{ turnHolder() }

// MemberHolding identifies the member with the turn and no pending question.
type MemberHolding struct{ Name string }

// AskedMemberHolding identifies the member with the turn and a pending question.
type AskedMemberHolding struct{ Name string }

// OutsideHolding explains why the turn is held outside the team instance.
type OutsideHolding struct{ Why OutsideReason }

// TeamHolding identifies the recipient of a completed handoff to another instance.
type TeamHolding struct{ Address staffing.TeamAddress }

func (MemberHolding) turnHolder()      {}
func (AskedMemberHolding) turnHolder() {}
func (OutsideHolding) turnHolder()     {}
func (TeamHolding) turnHolder()        {}

// Meaning is the turn data the status and activity renderers need.
type Meaning struct {
	Holder TurnHolder
	From   string
	Waits  []string
}

// FromHuman reports whether the sender's display label denotes the human.
func (m Meaning) FromHuman() bool { return m.From == "human" }

// DisplayReading gives displays one reading of the turn and its waiting handoffs.
type DisplayReading struct {
	Holder, From string
	Why          OutsideReason
	Since        time.Time
	Asked        bool
	Waits        []string

	OutsideHeld bool
}

// DisplayReading reads the holder and its handoff from the team instance's ordered log.
func (t *Instance) DisplayReading() DisplayReading {
	display := t.DisplayTurn()
	holder, from := display.labels(Party.Label)
	asked := display.Holder.member != nil && display.Holder.member.question != nil &&
		legacySeq(display.Holder.member.question.turn) != 0
	return DisplayReading{Holder: holder, From: from, Why: display.Why, Since: display.Since,
		Asked: asked, Waits: t.Awaiting(), OutsideHeld: holder == "human"}
}

// OutsideHolding reports whether the reading records a turn held outside the team instance.
func (r *DisplayReading) OutsideHolding() bool {
	return r != nil && r.OutsideHeld
}

func (r *DisplayReading) teamAddress() staffing.TeamAddress {
	var address staffing.TeamAddress
	if r != nil && strings.HasPrefix(r.Holder, "@") {
		_ = address.UnmarshalText([]byte(r.Holder))
	}
	return address
}

// Meaning interprets the visible turn line. A reading can identify the holder
// for activity even when it lacks a time for displaying the turn line.
func (r *DisplayReading) Meaning() (Meaning, bool) {
	if r == nil || r.Since.IsZero() {
		return Meaning{}, false
	}
	view := Meaning{From: r.From, Waits: r.Waits}
	team := r.teamAddress()
	switch {
	case r.OutsideHolding():
		view.Holder = OutsideHolding{Why: r.Why}
	case team != (staffing.TeamAddress{}):
		view.Holder = TeamHolding{Address: team}
	case r.Asked:
		view.Holder = AskedMemberHolding{Name: r.Holder}
	default:
		view.Holder = MemberHolding{Name: r.Holder}
	}
	return view, true
}

// PendingReading is the watcher view of a question or the members with messages
// in their boxes. A visible question takes precedence over the boxes.
type PendingReading struct {
	QuestionMember string
	Waiting        []string
	Boxed          []string
}

// Pending reads the first question by member label, or the members with boxes.
func (t *Instance) Pending() PendingReading {
	members := t.Members()
	slices.SortFunc(members, func(a, b *Member) int { return cmp.Compare(a.Name, b.Name) })
	var boxed []string
	for _, m := range members {
		if q := m.Question(); q != nil {
			var waiting []string
			for _, sender := range q.Waiting() {
				waiting = append(waiting, sender.Label())
			}
			return PendingReading{QuestionMember: m.Name, Waiting: waiting}
		}
		if len(m.Box()) != 0 {
			boxed = append(boxed, m.Name)
		}
	}
	return PendingReading{Boxed: boxed}
}
