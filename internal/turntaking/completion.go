package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// SignalGrace is how long an agy done report waits for its hook.
const SignalGrace = 5 * time.Second

// EndRoute identifies the evidence that ended a turn.
type EndRoute uint8

// The end routes distinguish hook facts, inferred endings, and exit.
const (
	// TurnDone is a hook accepted by Staffing.
	TurnDone EndRoute = iota
	LateStopInference
	// UnseenEndInference follows a stop without a known completion.
	UnseenEndInference
	AgentEnded
	LegacyEndInference
)

// TurnEnd records the time and evidence available for one completion.
type TurnEnd struct {
	Route            EndRoute
	At               time.Time
	Source           string
	Stop             *ObservedStop
	ObservedSequence *int
}

// StopKind distinguishes a native report from an imported pane reading.
type StopKind uint8

// Stop kinds distinguish old pane evidence from native done reports.
const (
	// PaneStop is historical pane-stop evidence from v0.17.
	PaneStop StopKind = iota
	ReportedDone
)

// ObservedStop is a stop reading and the time the watcher received it.
type ObservedStop struct {
	Kind       StopKind
	Seq        int
	ReportedAt time.Time
	SeenAt     time.Time
	turn       *turn
}

// ObserveStop takes a stop transition qualified by the boundary. A hook-only
// feed qualifies a new done report, but does not qualify ordinary idle.
func (t *Team) observeStop(a *Agent, stop ObservedStop) {
	if !t.ownsAgent(a) || !a.readiness.acceptsBox() {
		return
	}
	a.recordLegacyStop(stop)
	if a.stopCompleted(&stop) || a.current == nil && a.last != nil {
		// A new report without a new turn cannot reopen a completed turn.
		return
	}
	if sameStop(a.stop, &stop) && sameStop(&stop, a.stop) {
		return
	}
	stop.turn = t.turnToEnd(a, stop.SeenAt)
	a.stop = &stop
}

func sameStop(old, next *ObservedStop) bool {
	if old == nil || next == nil || old.Kind != next.Kind {
		return false
	}
	if next.Kind == ReportedDone {
		return !next.ReportedAt.After(old.ReportedAt)
	}
	return old.Seq == next.Seq
}

func (t *Team) checkStopReading(a *Agent, current ObservedStop, at time.Time, reply func() string) *turnResult {
	if !t.ownsAgent(a) || a.stop == nil {
		return nil
	}
	if !a.readiness.acceptsBox() || !sameStop(a.stop, &current) || !sameStop(&current, a.stop) {
		a.stop = nil
		return nil
	}
	if at.Sub(a.stop.SeenAt) < SignalGrace {
		return nil
	}
	return t.finishStop(a, at, LateStopInference, reply())
}

func (t *Team) finishStop(a *Agent, at time.Time, route EndRoute, reply string) *turnResult {
	stop := a.stop
	a.stop = nil
	result := t.finish(stop.turn, TurnEnd{Route: route, At: at, Stop: stop}, reply)
	return &result
}

func (t *Team) turnToEnd(a *Agent, at time.Time) *turn {
	if a.current != nil {
		return a.current
	}
	return t.begin(a, SeenMidTurnInference, at)
}

// TurnDoneReceived consumes only an acceptance issued by Staffing.
func (t *Team) turnDoneReceived(notice staffing.AcceptedTurnDone, stop *ObservedStop, matchObservedStop bool) (*turnResult, bool) {
	return t.turnDoneReading(notice, stop, matchObservedStop, notice.Signal().At)
}

func (t *Team) turnDoneReading(notice staffing.AcceptedTurnDone, stop *ObservedStop, matchObservedStop bool, readAt time.Time) (*turnResult, bool) {
	if !notice.Valid() || notice.Agent().Member.Launch != t.launch {
		return nil, true
	}
	if _, known := t.hookReplies[keyForHook(notice)]; known {
		return nil, true
	}
	var result *turnResult
	a := t.agent(notice.Agent())
	if a != nil {
		result, _ = t.finishTurnDoneRead(a, notice.Signal().At, notice.Signal().Source, notice.Signal().Text, stop, matchObservedStop, readAt)
	}
	// Even if Staffing's accepted fact cannot be assigned to a turn, its
	// reply is available outside. No unverified association is needed.
	destination := ReplyOutside
	if result == nil {
		result = &turnResult{Kind: TurnReturnedToOutside}
	}
	if result.Turn != nil && result.Turn.answering != nil {
		destination = ReplyUsedByQuestion
	}
	switch result.Kind {
	case TurnAsked, QuestionBoxed, QuestionUpdated, AnswerDelivered, AnswerBoxed:
		destination = ReplyUsedByQuestion
	case TurnRested, TurnReturnedToOutside, TurnEndUnseen:
		// The reply stays with the outside or answers an existing question.
	case TurnPassed:
		if destination != ReplyUsedByQuestion && result.Turn.tell != nil && result.Turn.tell.message != nil &&
			result.Turn.tell.message.text == notice.Signal().Text {
			destination = ReplyPassed
		}
	}
	if destination == ReplyOutside && notice.Signal().Text != "" && !containsReply(result.Text, notice.Signal().Text) {
		result.Text = append(result.Text, notice.Signal().Text)
	}
	if t.hookReplies == nil {
		t.hookReplies = make(map[hookKey]HookReplyDestination)
	}
	t.hookReplies[keyForHook(notice)] = destination
	return result, false
}

func (t *Team) finishTurnDoneRead(a *Agent, at time.Time, source, reply string, stop *ObservedStop, matchObservedStop bool, readAt time.Time) (result *turnResult, dropped bool) {
	if !t.ownsAgent(a) {
		return nil, true
	}
	if !a.exitSettled {
		if previous := a.inferredEndFor(at); previous != nil {
			return t.correctInferredEnd(previous, at, readAt, source, reply), false
		}
	}
	// A delayed notice cannot describe a turn that had not started when it was written.
	if a.hookPrecedesCurrent(at) {
		return nil, true
	}
	if a.exitSettled {
		return t.finishExitedTurnDone(a, at, source, reply, stop)
	}

	if a.current == nil && a.last != nil && a.last.end.Route == UnseenEndInference && !at.After(a.last.end.At) {
		return nil, true
	}
	if a.current == nil && a.last != nil && matchObservedStop {
		previous := a.completedReport
		if a.stopCompleted(stop) || (previous != nil && !at.After(previous.ReportedAt)) {
			return nil, true
		}
	}
	turn := t.turnToEnd(a, at)
	if a.stop != nil {
		stop = a.stop
	}
	a.stop = nil
	if stop != nil {
		matched := *stop
		matched.turn = turn
		stop = &matched
	}
	if turn.start == NextTurnInference {
		// A second hook is itself evidence that the provisional turn happened.
		turn.start = Recorded
		a.lastStart = turn.startedAt
	}
	closed := t.finishRead(turn, TurnEnd{Route: TurnDone, At: at, Source: source, Stop: stop}, reply, readAt)
	if matchObservedStop {
		a.legacySignalAt = time.Time{}
		if stop == nil {
			a.legacySignalAt = readAt
		}
	}
	if !a.exited && !a.readiness.acceptsBox() {
		t.begin(a, NextTurnInference, at)
		a.legacyStartFromHook = readAt
	}
	return &closed, false
}

func (a *Agent) hookPrecedesCurrent(written time.Time) bool {
	current := a.current
	return current != nil && current.start != SeenMidTurnInference &&
		current.start != LegacyStartInference && written.Before(current.startedAt)
}

func (t *Team) finishExitedTurnDone(a *Agent, at time.Time, source, reply string, stop *ObservedStop) (*turnResult, bool) {
	// The accepted reply is still evidence, even after the wait was
	// settled. Preserve it for the outside without starting a question.
	turn := a.last
	if turn != nil && turn.end.Route != AgentEnded {
		return nil, true
	}
	if turn == nil {
		turn = t.begin(a, SeenMidTurnInference, at)
	}
	turn.end, turn.reply = &TurnEnd{Route: TurnDone, At: at, Source: source, Stop: copyStop(stop)}, reply
	a.last, a.current = turn, nil
	return &turnResult{Kind: TurnReturnedToOutside, Turn: turn, Why: RecipientExited, Text: []string{reply}}, false
}

// These are stop evidence for the registered agent, independent of which
// turn remains open after its last completion.
func (a *Agent) noteCompletedStop(stop *ObservedStop) {
	if stop.Kind == ReportedDone {
		a.completedReport = stop
	} else {
		a.completedPane = stop
	}
}

func (a *Agent) stopCompleted(stop *ObservedStop) bool {
	if stop == nil {
		return false
	}
	if stop.Kind == ReportedDone {
		return sameStop(a.completedReport, stop)
	}
	return sameStop(a.completedPane, stop)
}

func legacySeq(turn *turn) int {
	if turn.end != nil {
		if turn.end.ObservedSequence != nil {
			return *turn.end.ObservedSequence
		}
		if turn.end.Stop != nil {
			return turn.end.Stop.Seq
		}
	}
	return 0
}

// The legacy reader coalesces a hook with a subsequent pane report even if a
// different turn has begun. Retain the wire evidence for that reader only.
func (a *Agent) recordLegacyStop(stop ObservedStop) {
	if a.legacySignalAt.IsZero() || sameStop(a.legacyHanded, &stop) || a.stopCompleted(&stop) {
		return
	}
	if stop.SeenAt.Sub(a.legacySignalAt) <= SignalGrace {
		a.legacyHanded = &stop
	}
	a.legacySignalAt = time.Time{}
}
