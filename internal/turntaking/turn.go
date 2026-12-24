package turntaking

import (
	"slices"
	"strings"
	"time"
)

// TurnStart describes the evidence available for a turn’s start.
type TurnStart uint8

// Start evidence ranges from direct records to inference.
const (
	// Recorded marks a turn that follows a known handoff or question.
	Recorded TurnStart = iota
	// OutsideStartInference follows a working reading with no known sender.
	OutsideStartInference
	// SeenMidTurnInference records a first reading already in progress.
	SeenMidTurnInference
	// NextTurnInference is provisional until a fresh start is observed.
	NextTurnInference
	// LegacyStartInference relies on an old key without invocation identity.
	LegacyStartInference
)

type turn struct {
	agent       *Agent
	start       TurnStart
	startedAt   time.Time
	end         *TurnEnd
	reply       string
	tell        *tell
	answering   *question
	handoffs    []*handoff
	seenStopped bool

	legacyRest bool
}

// TurnState distinguishes an open turn from its possible endings.
type TurnState uint8

// Turn states report the lifecycle of one invocation’s work.
const (
	// TurnOpen and the remaining states describe a turn’s lifetime.
	TurnOpen TurnState = iota
	TurnEnded
	TurnEndedUnseen
	TurnSuperseded
)

func (turn *turn) State() TurnState {
	if turn.end != nil {
		if turn.end.Route == UnseenEndInference {
			return TurnEndedUnseen
		}
		return TurnEnded
	}
	agent := turn.agent
	if agent.member.agent == agent && agent.current == turn {
		return TurnOpen
	}
	return TurnSuperseded
}

func (t *Team) begin(a *Agent, start TurnStart, at time.Time) *turn {
	m := a.member
	turn := &turn{agent: a, start: start, startedAt: at, answering: m.question}
	a.current = turn
	a.turns = append(a.turns, turn)
	if start != SeenMidTurnInference && start != NextTurnInference {
		a.lastStart, a.legacyStartFromHook = at, time.Time{}
	}
	if m.question == nil {
		for _, h := range t.handoffs {
			if h.to.member == m && h.state == Awaiting && h.turn == nil &&
				(h.legacyOpenedAt != nil || h.message != nil && (h.message.state == Delivered || h.message.state == Submitted)) {
				h.turn = turn
				turn.handoffs = append(turn.handoffs, h)
			}
		}
	}
	return turn
}

// WorkingStarted takes a transition or a first working reading. It returns the
// legacy outside-start display flag separately from the turn's evidence.
func (t *Team) workingStarted(a *Agent, at time.Time, firstReading bool) (*turn, bool) {
	if !t.ownsAgent(a) || a.exited {
		return nil, false
	}
	a.readiness = Working
	a.stoppedAt = time.Time{}
	if current := a.current; current != nil {
		switch {
		case current.start == NextTurnInference:
			a.discardProvisionalTurn()
		case current.seenStopped || a.stop != nil:
			t.endBeforeNextStart(current, at)
		default:
			return current, false
		}
	}
	turn := t.begin(a, OutsideStartInference, at)
	recorded := turn.answering != nil || len(turn.handoffs) > 0
	switch {
	case firstReading:
		turn.start = SeenMidTurnInference
	case recorded:
		turn.start = Recorded
	}
	shown := !recorded && !firstReading
	if shown {
		t.turnsLog = append(t.turnsLog, turnLogEntry{Kind: OutsideTurnStarted, At: at, Turn: turn})
	}
	return turn, shown
}

// ReadStatus records when continuous stopped status was first seen. An
// idle/done baseline is not itself evidence of a particular turn's end.
func (a *Agent) ReadStatus(readiness Readiness, at time.Time) {
	if a.exited {
		return
	}
	if readiness.acceptsBox() {
		a.discardProvisionalTurn()
	}
	if current := a.current; current != nil {
		if readiness.acceptsBox() {
			current.seenStopped = true
		}
		if readiness == WaitingForPermission {
			current.seenStopped = false
		}
	}
	if readiness.acceptsBox() && !a.readiness.acceptsBox() {
		a.stoppedAt = at
	}
	if !readiness.acceptsBox() {
		a.stoppedAt = time.Time{}
		a.stop = nil
	}
	a.readiness = readiness
}

// A fresh working observation bounds the earlier turn even when its hook
// was missed. Reassign the waiting handoffs without giving up their origin.
func (t *Team) endBeforeNextStart(ended *turn, at time.Time) {
	a := ended.agent
	ended.end = &TurnEnd{Route: UnseenEndInference, At: at}
	if a.stop != nil {
		ended.end.Stop = a.stop
	}
	for _, h := range ended.handoffs {
		if h.turn == ended && h.state == Awaiting {
			if h.carriedFrom == nil {
				h.carriedFrom = ended
			}
			h.turn = nil
		}
	}
	a.current, a.last, a.stop = nil, ended, nil
	t.logTurnResult(turnResult{Kind: TurnEndUnseen, Turn: ended}, at)
}

func (a *Agent) discardProvisionalTurn() {
	if next := a.current; next != nil && next.start == NextTurnInference {
		for _, h := range next.handoffs {
			if h.turn == next {
				h.turn = nil
			}
		}
		a.current = nil
	}
}

// OutsideReason records why the handoff went back outside.
type OutsideReason string

// Outside reasons describe why the human has the turn.
const (
	// Silent and the remaining reasons explain a return outside.
	Silent              OutsideReason = "silent"
	Nobody              OutsideReason = "nobody"
	Unclear             OutsideReason = "unclear"
	Unanswered          OutsideReason = "unanswered"
	DeliveryUndelivered OutsideReason = "undelivered"
	RecipientExited     OutsideReason = "recipient-exited"
	EndUnconfirmed      OutsideReason = "end-unconfirmed"
)

// TurnResultKind identifies the next action after a turn is resolved.
type TurnResultKind uint8

// Completion outcomes describe what the watcher can do next.
const (
	// TurnRested and the remaining outcomes describe completion and handoff actions.
	TurnRested TurnResultKind = iota
	TurnPassed
	TurnReturnedToOutside
	TurnAsked
	AnswerBoxed
	AnswerDelivered
	TurnEndUnseen
	QuestionBoxed
	QuestionUpdated
)

type turnResult struct {
	Kind      TurnResultKind
	Corrected bool
	Turn      *turn
	Question  *question
	Waiting   []*Member
	Why       OutsideReason
	Text      []string // text for the outside, when the watcher displays it
	Delivery  *boxDelivery
	Message   *message
}

func (t *Team) finish(turn *turn, end TurnEnd, reply string) turnResult {
	return t.finishRead(turn, end, reply, end.At)
}

func (t *Team) finishRead(turn *turn, end TurnEnd, reply string, readAt time.Time) turnResult {
	a := turn.agent
	if turn.tell == nil && a.member.lastTell != nil &&
		(turn.start == SeenMidTurnInference || turn.start == LegacyStartInference) {
		if turn.startedAt.IsZero() || !a.member.lastTell.at.Before(turn.startedAt) {
			turn.tell = a.member.lastTell
		}
	}
	a.member.lastTell = nil
	if end.Stop != nil {
		a.noteCompletedStop(end.Stop)
	}
	turn.end, turn.reply = &end, reply
	a.current, a.last = nil, turn
	if q := turn.answering; q != nil && a.member.question == q {
		return t.logTurnResult(t.answer(turn, q, readAt), readAt)
	}
	protected := a.member.question
	result := t.handOn(turn, turn.handoffs, true)
	if a.exited && result.Question != nil {
		a.member.question = protected
		a.member.waitingQuestions = append(a.member.waitingQuestions, result.Question)
		result.Kind = QuestionBoxed
	}
	if end.Route == LateStopInference && result.Why == Silent {
		for _, h := range turn.handoffs {
			if h.state == ReturnedToOutside {
				h.unseenEnd = turn
			}
		}
	}
	return t.logTurnResult(result, readAt)
}

func (t *Team) handOn(turn *turn, handoffs []*handoff, hireDefault bool) turnResult {
	m := turn.agent.member
	handoffs = slices.DeleteFunc(slices.Clone(handoffs), func(h *handoff) bool { return h.state != Awaiting })
	if hireDefault && len(handoffs) == 0 && m.hire != nil {
		// With no delivered input assigned to this turn, hire provides its handoff.
		h := t.newHandoff(m.hire.From, m.Party())
		h.edge, h.turn = m.hire, turn
		turn.handoffs = append(turn.handoffs, h)
		handoffs = []*handoff{h}
	}
	waiting := waitingMembers(handoffs)
	result := turnResult{Turn: turn, Waiting: waiting}
	switch {
	case len(waiting) == 0:
		setHandoffs(handoffs, Rested)
		result.Kind = TurnRested
	case turn.tell != nil && turn.tell.to.member != nil:
		setHandoffs(handoffs, Passed)
		result.Kind = TurnPassed
	case turn.tell != nil:
		return returnOutside(result, handoffs, "")
	case strings.TrimSpace(turn.reply) == "":
		return returnOutside(result, handoffs, Silent)
	default:
		setHandoffs(handoffs, Asked)
		q := &question{turn: turn, handoffs: handoffs, candidates: t.Candidates(m, waiting), state: QuestionAsked}
		m.question = q
		result.Kind, result.Question = TurnAsked, q
	}
	return result
}

func waitingMembers(handoffs []*handoff) []*Member {
	var waiting []*Member
	for _, h := range handoffs {
		if m := h.from.member; m != nil && !slices.Contains(waiting, m) {
			waiting = append(waiting, m)
		}
	}
	return waiting
}

func setHandoffs(handoffs []*handoff, state HandoffState) {
	for _, h := range handoffs {
		if h.state == Awaiting || h.state == Asked {
			h.state = state
		}
	}
}

func returnOutside(result turnResult, handoffs []*handoff, why OutsideReason) turnResult {
	setHandoffs(handoffs, ReturnedToOutside)
	result.Kind, result.Why = TurnReturnedToOutside, why
	return result
}

// OpenGrace is the time allowed for another working reading or a hook.
const OpenGrace = 10 * time.Second

// SettleHandoffs resolves handoffs once stopped status has held through the
// grace period and neither a box nor a question can still take precedence.
func (t *Team) settleHandoffs(a *Agent, at time.Time) *turnResult {
	if !t.ownsAgent(a) || !a.readiness.acceptsBox() || a.stoppedAt.IsZero() || a.member.question != nil || len(a.member.box) != 0 ||
		at.Sub(a.stoppedAt) < OpenGrace {
		return nil
	}

	m := a.member
	// A stop with no matching completion can close an open turn without
	// manufacturing a reply or identifying the exact moment it ended.
	if current := a.current; current != nil {
		current.end = &TurnEnd{Route: UnseenEndInference, At: at}
		a.current, a.last, a.stop = nil, current, nil
		t.logTurnResult(turnResult{Kind: TurnEndUnseen, Turn: current}, at)
	}

	var awaiting []*handoff
	for _, h := range t.handoffs {
		if h.to.member != m || h.state != Awaiting {
			continue
		}
		openedAt, known := h.legacyMessageTime()
		if known && at.Sub(openedAt) >= OpenGrace && (h.message == nil || at.Sub(h.message.lastAttempt) >= OpenGrace) {
			awaiting = append(awaiting, h)
		}
	}
	return t.resolveAwaiting(awaiting, a.last, at)
}

// resolveAwaiting uses the same rule for a final delivery result and an
// expired wait: account for input in a known turn when there is evidence,
// otherwise return it outside with the reason supported by the evidence.
func (t *Team) resolveAwaiting(handoffs []*handoff, last *turn, at time.Time) *turnResult {
	var folded []*handoff
	for _, h := range handoffs {
		if foldedTellInference(h, last) {
			h.turn = last
			last.handoffs = append(last.handoffs, h)
			folded = append(folded, h)
			continue
		}
		h.state = ReturnedToOutside
		reason := EndUnconfirmed
		if h.message != nil && (h.message.state == Undelivered || h.message.state == Submitted) {
			h.message.state = Undelivered
			reason = DeliveryUndelivered
		}
		if reason == EndUnconfirmed && last != nil && last.end.Route == UnseenEndInference &&
			(h.turn == last || h.acceptedDuring == last) {
			h.unseenEnd = last
		}
		t.turnsLog = append(t.turnsLog, turnLogEntry{Kind: HandoffReturned, At: at, Handoff: h, Reason: reason})
	}
	if len(folded) == 0 {
		return nil
	}
	last.legacyRest = false
	result := t.logTurnResult(t.handOn(last, folded, false), at)
	return &result
}

// foldedTellInference is needed because the CLI returns no identifier linking
// input submitted during working to the turn in which it was accepted.
func foldedTellInference(h *handoff, last *turn) bool {
	return last != nil && last.end.Route != UnseenEndInference && h.acceptedDuring == last
}
