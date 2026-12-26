package recovery

import "github.com/aq2bq/hergy/internal/staffing"

type recipientOutcome uint8

const (
	recipientUndecided recipientOutcome = iota
	recipientWaiting
	recipientWaitingForPerson
	recipientEnded
)

// RecipientDisposition is Recovery's answer about one registered invocation.
// The zero value carries no decision.
type RecipientDisposition struct {
	agent   staffing.AgentRef
	outcome recipientOutcome
}

// Valid reports whether Recovery reached a decision for a registered invocation.
func (d RecipientDisposition) Valid() bool {
	return d.agent.ID != "" && d.outcome != recipientUndecided
}

// Agent identifies the invocation to which the decision applies.
func (d RecipientDisposition) Agent() staffing.AgentRef { return d.agent }

// ReplacementPending reports whether the member may return and receive held messages.
func (d RecipientDisposition) ReplacementPending() bool {
	return d.outcome == recipientWaiting || d.WaitingForPerson()
}

// WaitingForPerson reports whether the observed process can return after a human responds.
func (d RecipientDisposition) WaitingForPerson() bool { return d.outcome == recipientWaitingForPerson }

// ReplacementRuledOut reports whether Recovery has stopped waiting for this invocation to return.
func (d RecipientDisposition) ReplacementRuledOut() bool { return d.outcome == recipientEnded }

// RestoreHeldTell restores the original hold decision from a saved tell note.
// Such a note can predate tracked invocations and does not establish that the
// recipient is still recovering now.
func RestoreHeldTell(agent staffing.AgentRef) RecipientDisposition {
	return RecipientDisposition{agent: agent, outcome: recipientWaiting}
}

// RecipientDisposition decides whether this invocation can return. Presence is
// read only if a human's intervention might still let the process continue.
func (r Record) RecipientDisposition(instance ServerInstance, agent staffing.AgentRef, presence func() Presence) RecipientDisposition {
	if agent.ID == "" || agent.Member.Launch != r.Generation || r.Instance == "" || instance == "" {
		return RecipientDisposition{}
	}
	phase, found := r.Members[agent.Member.Name]
	if !found {
		phase = Phase{State: SettledPhase{}}
	}
	restart, _ := phase.State.(RestartingPhase)
	if r.previousParticipation(phase, agent) ||
		(phase.Agent.ID != "" && phase.Agent != agent && restart.AwaitingReport != agent) {
		return RecipientDisposition{}
	}
	if _, ended := phase.State.(EndedPhase); r.Instance != instance && !ended {
		return RecipientDisposition{agent: agent, outcome: recipientWaiting}
	}
	outcome := recipientPhaseOutcome(phase.State, presence)
	if outcome == recipientUndecided {
		return RecipientDisposition{}
	}
	return RecipientDisposition{agent: agent, outcome: outcome}
}

func recipientPhaseOutcome(state PhaseState, presence func() Presence) recipientOutcome {
	switch state.(type) {
	case CheckingPhase, WaitingPhase, RestartingPhase:
		return recipientWaiting
	case EndedPhase:
		return recipientEnded
	case SettledPhase, UnknownPhase:
		return recipientUndecided
	case NeedsPersonPhase:
		if presence != nil {
			switch presence() {
			case Live:
				return recipientWaitingForPerson
			case Exited, Shell:
				return recipientEnded
			case Unavailable:
				return recipientUndecided
			}
		}
	}
	return recipientUndecided
}

// ExitDisposition applies the recipient decision to an exit Staffing accepted.
func (r Record) ExitDisposition(exit staffing.AgentExited) (RecipientDisposition, bool) {
	if !exit.Valid() {
		return RecipientDisposition{}, false
	}
	agent := exit.Agent()
	decision := r.RecipientDisposition(r.Instance, agent, func() Presence { return Exited })
	return decision, decision.Valid()
}
