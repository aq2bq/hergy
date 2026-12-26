package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func readDelivery(teamInstance *Instance, member *Member, readiness Readiness, at time.Time) BoxDelivery {
	for _, effect := range teamInstance.ReadPanes(PaneReadings{
		Now: []PaneReading{{Agent: member.Agent().Ref(), Readiness: readiness}}, At: at,
	}) {
		if effect.Delivery != nil {
			return effect.Delivery
		}
	}
	return nil
}

func readWorking(teamInstance *Instance, agent *Agent, at time.Time, firstReading bool) *turn {
	input := PaneReadings{Now: []PaneReading{{Agent: agent.Ref(), Readiness: Working}}, At: at}
	if !firstReading {
		input.Before = []PaneReading{{Agent: agent.Ref(), Readiness: Idle}}
	}
	teamInstance.ReadPanes(input)
	return agent.current
}

func readHook(teamInstance *Instance, notice staffing.AcceptedTurnDone, correlate bool) (*TurnResult, bool) {
	input := PaneReadings{Signals: []staffing.AcceptedTurnDone{notice}, At: notice.Signal().At}
	if agent := teamInstance.agent(notice.Agent()); correlate && agent != nil {
		input.Now = []PaneReading{{Agent: agent.Ref(), Readiness: agent.readiness, ReportsDone: true}}
		input.Before = input.Now
	}
	for _, effect := range teamInstance.ReadPanes(input) {
		if effect.Dropped || effect.Completion != nil {
			return effect.Completion, effect.Dropped
		}
	}
	return nil, false
}

func isOpenTurn(turn *turn) bool {
	return turn.end == nil && turn.agent.member.agent == turn.agent && turn.agent.current == turn
}
