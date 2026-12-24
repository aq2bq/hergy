package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// CanNudge decides whether a member can receive a nudge now.
func CanNudge(readiness Readiness) bool {
	return readiness == Idle || readiness == Done
}

// StopAction tells the terminal adapter how to proceed with a stop command.
type StopAction uint8

// Actions for starting or continuing a stop command.
const (
	StopNothing StopAction = iota
	StopRefuseSelf
	StopSendEscape
	StopWait
	StopNoLongerWorking
	StopEscapesExhausted
)

// PlanStop refuses the caller's own pane and interrupts only a working member.
func PlanStop(readiness Readiness, caller, target staffing.PaneRef) StopAction {
	switch {
	case caller != "" && caller == target:
		return StopRefuseSelf
	case readiness == Working:
		return StopSendEscape
	default:
		return StopNothing
	}
}

const (
	stopEscapes   = 2
	stopWatchFor  = 3 * time.Second
	stopWatchStep = 300 * time.Millisecond
)

// StopUntilNoLongerWorking decides what to do after observing the member following
// an Escape. For this command, any reading other than Working (including
// Unknown for a missing agent) counts as no longer working. This takes
// precedence over the deadline, so an observation at the deadline can succeed.
//
// If the member is still working, watch for up to three seconds after each
// Escape. A second Escape can end a turn in a harness where the first only
// asks to interrupt. An extra Escape after the turn ends can do something else.
func StopUntilNoLongerWorking(readiness Readiness, sent int, sentAt time.Time, now func() time.Time) (StopAction, time.Duration) {
	switch {
	case readiness != Working:
		return StopNoLongerWorking, 0
	case now().Before(sentAt.Add(stopWatchFor)):
		return StopWait, stopWatchStep
	case sent < stopEscapes:
		return StopSendEscape, 0
	default:
		return StopEscapesExhausted, 0
	}
}
