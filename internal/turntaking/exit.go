package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

// ObserveExit makes one registered invocation unavailable without ending its
// member's pending handoffs while Recovery can still replace it.
func (t *Instance) ObserveExit(exit staffing.AgentExited) bool {
	if !exit.Valid() {
		return false
	}
	agent := t.agent(exit.Agent())
	if agent == nil || agent.exited {
		return false
	}
	agent.exited, agent.readiness, agent.stop = true, Unknown, nil
	return true
}

// UnsettledExits reports previously accepted exit observations that are
// waiting for a Recovery decision.
func (t *Instance) UnsettledExits() []staffing.AgentRef {
	var refs []staffing.AgentRef
	for _, member := range t.members {
		if a := member.agent; a != nil && a.exited && !a.exitSettled {
			refs = append(refs, a.ref)
		}
	}
	return refs
}

// SettleExit closes work for an observed exit only after Recovery has ruled
// out replacement. A replacement registered in the meantime takes precedence.
func (t *Instance) SettleExit(disposition recovery.RecipientDisposition, at time.Time) bool {
	if !disposition.ReplacementRuledOut() {
		return false
	}
	agent := t.agent(disposition.Agent())
	if agent == nil || !agent.exited || agent.exitSettled {
		return false
	}
	agent.exitSettled = true
	member := agent.member
	if current := agent.current; current != nil {
		agent.last, agent.current = current, nil
		current.end = &TurnEnd{Route: AgentEnded, At: at}
	}
	if q := member.question; q != nil {
		t.abandonQuestion(q)
		member.question = nil
	}
	for _, q := range member.waitingQuestions {
		t.abandonQuestion(q)
	}
	member.waitingQuestions = nil

	returned := false
	for _, handoff := range t.handoffs {
		if handoff.to.member != member || handoff.state != Awaiting && handoff.state != Asked {
			continue
		}
		returned = true
		t.returnAfterExit(handoff, at)
	}
	member.box = nil
	if !returned && t.DisplayTurn().Holder == member.Party() {
		t.turnsLog = append(t.turnsLog, turnLogEntry{At: at, Fact: holderExitedFact{Member: member}})
	}
	return true
}

func (t *Instance) returnAfterExit(h *handoff, at time.Time) {
	h.state = ReturnedToOutside
	if msg := h.message; msg != nil && (msg.state == Boxed || msg.state == Submitted) {
		msg.state = Undelivered
	}
	t.turnsLog = append(t.turnsLog, turnLogEntry{At: at, Fact: handoffReturnedFact{Handoff: h, Reason: RecipientExited}})
}
