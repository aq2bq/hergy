package turntaking

import (
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// HookReplyDestination identifies how an accepted reply was retained.
type HookReplyDestination uint8

// Reply destinations describe how accepted text was retained.
const (
	// ReplyPassed means the member handed on its reply itself.
	ReplyPassed HookReplyDestination = iota
	ReplyUsedByQuestion
	ReplyOutside
)

type hookKey struct {
	Agent staffing.AgentRef
	Fact  staffing.TurnDoneSignal
}

func keyForHook(receipt staffing.AcceptedTurnDone) hookKey {
	fact := receipt.Signal()
	fact.At = fact.At.UTC()
	return hookKey{Agent: receipt.Agent(), Fact: fact}
}

// HookReply reports where an accepted completion's text was retained.
func (t *Team) HookReply(receipt staffing.AcceptedTurnDone) (HookReplyDestination, bool) {
	destination, ok := t.hookReplies[keyForHook(receipt)]
	return destination, ok
}

func containsReply(text []string, reply string) bool { return slices.Contains(text, reply) }

// The adapter knows when a hook was written, but the CLI has no turn ID.
// The latest known start before that time bounds the possible association.
func (a *Agent) inferredEndFor(written time.Time) *turn {
	var best *turn
	for _, candidate := range a.turns {
		if candidate.start == NextTurnInference || candidate.startedAt.After(written) {
			continue
		}
		if best == nil || !candidate.startedAt.Before(best.startedAt) {
			best = candidate
		}
	}
	if best != nil && best.end != nil &&
		(best.end.Route == UnseenEndInference || best.end.Route == LateStopInference) {
		return best
	}
	return nil
}

func (t *Team) correctInferredEnd(turn *turn, written, read time.Time, source, reply string) *turnResult {
	a := turn.agent
	m := a.member
	turn.end = &TurnEnd{Route: TurnDone, At: written, Source: source, Stop: turn.end.Stop,
		ObservedSequence: turn.end.ObservedSequence}
	turn.reply = reply
	// An already issued question still points at this turn. Its reply is now
	// authoritative and the question need not be sent a second time.
	if q := m.question; q != nil && q.turn == turn {
		return &turnResult{Kind: QuestionUpdated, Corrected: true, Turn: turn, Question: q, Waiting: q.Waiting()}
	}

	for _, h := range t.handoffs {
		returnedByInference := h.state == ReturnedToOutside && h.unseenEnd != nil
		canReturn := h.state == Awaiting || returnedByInference
		if h.carriedFrom == turn && h.state == Asked {
			canReturn = t.releaseUnaskedHandoff(h)
		}
		carried := h.carriedFrom == turn && canReturn
		if !carried && (h.unseenEnd != turn || h.carriedFrom != nil || !returnedByInference) {
			continue
		}
		if next := h.turn; next != nil && next != turn {
			next.handoffs = slices.DeleteFunc(next.handoffs, func(other *handoff) bool { return other == h })
		}
		h.turn, h.unseenEnd, h.carriedFrom = turn, nil, nil
		h.state = Awaiting
		if !slices.Contains(turn.handoffs, h) {
			turn.handoffs = append(turn.handoffs, h)
		}
	}
	associated := slices.DeleteFunc(slices.Clone(turn.handoffs), func(h *handoff) bool { return h.turn != turn })
	protected := m.question
	result := t.handOn(turn, associated, false)
	result.Corrected = true
	if q := result.Question; q != nil && (a.current != nil || protected != nil || !a.readiness.acceptsBox()) {
		m.question = protected
		m.waitingQuestions = append(m.waitingQuestions, q)
		result.Kind = QuestionBoxed
	}
	logged := t.logTurnResult(result, read)
	return &logged
}

func (t *Team) startQueuedQuestion(a *Agent, at time.Time) *turnResult {
	m := a.member
	if a.current != nil || !a.readiness.acceptsBox() || m.question != nil || len(m.waitingQuestions) == 0 {
		return nil
	}
	q := m.waitingQuestions[0]
	m.waitingQuestions = slices.Delete(m.waitingQuestions, 0, 1)
	m.question = q
	result := t.logTurnResult(turnResult{Kind: TurnAsked, Turn: q.turn, Question: q, Waiting: q.Waiting()}, at)
	return &result
}

// Before a queued question is sent, a late hook can still take back its own
// handoff. An active question has already been asked and is left alone.
func (t *Team) releaseUnaskedHandoff(h *handoff) bool {
	m := h.to.member
	for i, q := range m.waitingQuestions {
		if !slices.Contains(q.handoffs, h) {
			continue
		}
		q.handoffs = slices.DeleteFunc(q.handoffs, func(other *handoff) bool { return other == h })
		if len(q.handoffs) != 0 {
			q.candidates = t.Candidates(m, q.Waiting())
			return true
		}
		q.state = QuestionUnanswered
		m.waitingQuestions = slices.Delete(m.waitingQuestions, i, i+1)
		for receipt := range t.hookReplies {
			if receipt.Agent == q.turn.agent.ref && receipt.Fact.At.Equal(q.turn.end.At) && receipt.Fact.Text == q.turn.reply {
				t.hookReplies[receipt] = ReplyOutside // the recorded reply remains available outside
			}
		}
		return true
	}
	return false
}
