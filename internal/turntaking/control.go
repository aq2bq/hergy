package turntaking

import (
	"slices"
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

// FollowUpRefresh recommends refresh after interrupting a turn or exhausting
// the interrupt attempts while the member is still working.
func (a StopAction) FollowUpRefresh() bool {
	return a == StopNoLongerWorking || a == StopEscapesExhausted
}

// NudgeRequest supplies the body and caller observation for a nudge.
type NudgeRequest struct {
	Body   string
	Caller staffing.PaneRef
	Dry    bool
}

// NudgeMessage carries the input to deliver, including the default choice and
// the pane to observe for attribution.
type NudgeMessage struct {
	Body       string
	UseDefault bool
	SenderPane staffing.PaneRef
}

// Message plans input and attribution. A preview has no live sender.
func (r NudgeRequest) Message() NudgeMessage {
	message := NudgeMessage{Body: r.Body, UseDefault: r.Body == ""}
	if !r.Dry {
		message.SenderPane = r.Caller
	}
	return message
}

// Sender attributes a nudge to a configured member when one was observed.
func (m NudgeMessage) Sender(observed string, members []string) string {
	if m.SenderPane != "" && slices.Contains(members, observed) {
		return observed
	}
	return ""
}
