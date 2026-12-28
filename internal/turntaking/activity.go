package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// InstanceActivity classifies the team instance's current activity.
type InstanceActivity uint8

// Activity states distinguish work, rest, and who the team instance is waiting for.
const (
	Stalled        InstanceActivity = iota // A member or worker has stopped without a higher-priority activity. Also the default when no activity is observed.
	TeamWorking                            // A member or worker is working.
	WaitingTurn                            // The watched turn is held outside the launch and awaits a handoff.
	WaitingAnswer                          // A member is waiting for permission.
	WaitingForTeam                         // The watched turn is with a related team instance.
)

// ActivityObservation is one row from the observed roster in its original order.
// An absent member has no working, blocked, or stopped observation.
type ActivityObservation struct {
	Label, Short              string
	Sequence                  int
	Crew                      bool
	Pane                      ActivityPane
	Working, Blocked, Stopped bool
	SeenAt                    time.Time
	Seen, Lower               bool
}

// ActivityTiming gives the observed time and duration associated with the judgement.
type ActivityTiming struct {
	At           time.Time
	Elapsed      time.Duration
	Known, Lower bool
}

// ActivityJudgement binds the state of a team instance to the member and timing it is about.
type ActivityJudgement struct {
	state     InstanceActivity
	member    string
	hasMember bool
	timing    ActivityTiming
	team      staffing.TeamAddress
}

// State returns the state decided for the team instance.
func (j ActivityJudgement) State() InstanceActivity { return j.state }

// Member returns the selected member's display label, when there is one.
func (j ActivityJudgement) Member() (string, bool) { return j.member, j.hasMember }

// Timing returns the observation associated with the selected member or turn.
func (j ActivityJudgement) Timing() ActivityTiming { return j.timing }

// Team is the address of the team instance whose reply is awaited.
func (j ActivityJudgement) Team() staffing.TeamAddress { return j.team }

// HandedOver reports whether this stopped member handed over the watched turn.
func (j ActivityJudgement) HandedOver(member ActivityObservation) bool {
	return j.state == WaitingTurn && member.Stopped && member.matches(j.member)
}

// JudgeActivity selects the state and its member using live observations in
// roster order. Equal change sequences keep the first observation.
func JudgeActivity(turn *DisplayReading, watching bool, members []ActivityObservation, now time.Time) ActivityJudgement {
	var blocked, stopped *ActivityObservation
	working := false
	for i := range members {
		member := &members[i]
		switch {
		case member.Blocked:
			if blocked == nil || member.Sequence > blocked.Sequence {
				blocked = member
			}
		case member.Working:
			working = true
		case member.Stopped:
			if stopped == nil || member.Sequence > stopped.Sequence {
				stopped = member
			}
		}
	}
	team := staffing.TeamAddress{}
	if watching {
		team = turn.teamAddress()
	}
	switch {
	case blocked != nil:
		return memberActivity(WaitingAnswer, *blocked, now)
	case watching && turn.OutsideHolding():
		return handoffActivity(WaitingTurn, turn, members, now)
	case working:
		return ActivityJudgement{state: TeamWorking}
	case team != (staffing.TeamAddress{}):
		wait := handoffActivity(WaitingForTeam, turn, members, now)
		wait.team = team
		return wait
	case stopped != nil:
		return memberActivity(Stalled, *stopped, now)
	default:
		return ActivityJudgement{}
	}
}

func memberActivity(state InstanceActivity, member ActivityObservation, now time.Time) ActivityJudgement {
	return ActivityJudgement{state: state, member: member.Label, hasMember: true, timing: member.timing(now)}
}

func handoffActivity(state InstanceActivity, turn *DisplayReading, members []ActivityObservation, now time.Time) ActivityJudgement {
	judgement := ActivityJudgement{state: state, member: turn.From, hasMember: turn.From != ""}
	if !turn.Since.IsZero() {
		judgement.timing = ActivityTiming{At: turn.Since, Elapsed: max(now.Sub(turn.Since), 0), Known: true}
		return judgement
	}
	// The last matching observation supplies the time for an undated handoff.
	for _, member := range members {
		if member.matches(turn.From) {
			judgement.timing = member.timing(now)
		}
	}
	return judgement
}

func (o ActivityObservation) matches(label string) bool {
	return o.Label == label || o.Short == label
}

func (o ActivityObservation) timing(now time.Time) ActivityTiming {
	if !o.Seen {
		return ActivityTiming{}
	}
	timing := ActivityTiming{Elapsed: max(now.Sub(o.SeenAt), 0), Known: true, Lower: o.Lower}
	if o.Blocked || o.Stopped {
		timing.At = o.SeenAt
	}
	return timing
}
