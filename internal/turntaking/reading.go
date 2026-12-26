package turntaking

import (
	"cmp"
	"slices"
	"time"
)

// HolderKind supplies the interpretation shared by status and activity.
type HolderKind uint8

// Holder kinds distinguish an outside holder and a member with or without a question.
const (
	// MemberHolding indicates a member has the turn with no pending question.
	MemberHolding HolderKind = iota
	AskedMemberHolding
	OutsideHolding
)

// Meaning is the turn data the status and activity renderers need.
type Meaning struct {
	Kind         HolderKind
	Holder, From string
	Why          OutsideReason
	FromOutside  bool
	Waits        []string
}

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
	holder, from := display.labels()
	asked := display.Holder.member != nil && display.Holder.member.question != nil &&
		legacySeq(display.Holder.member.question.turn) != 0
	return DisplayReading{Holder: holder, From: from, Why: display.Why, Since: display.Since,
		Asked: asked, Waits: t.Awaiting(), OutsideHeld: holder == "human"}
}

// OutsideHolding reports whether the reading records a turn held outside the team instance.
func (r *DisplayReading) OutsideHolding() bool {
	return r != nil && r.OutsideHeld
}

// Meaning interprets the visible turn line. A reading can identify the holder
// for activity even when it lacks a time for displaying the turn line.
func (r *DisplayReading) Meaning() (Meaning, bool) {
	if r == nil || r.Since.IsZero() {
		return Meaning{}, false
	}
	view := Meaning{Holder: r.Holder, From: r.From, FromOutside: r.From == "human", Waits: r.Waits}
	switch {
	case r.OutsideHolding():
		view.Kind, view.Why = OutsideHolding, r.Why
	case r.Asked:
		view.Kind = AskedMemberHolding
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
				waiting = append(waiting, sender.Name)
			}
			return PendingReading{QuestionMember: m.Name, Waiting: waiting}
		}
		if len(m.Box()) != 0 {
			boxed = append(boxed, m.Name)
		}
	}
	return PendingReading{Boxed: boxed}
}
