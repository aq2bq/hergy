package app

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func recordedTurnMember(record turntaking.InstanceRecord, name string) *turntaking.MemberRecord {
	for _, member := range record.Participations {
		if member.Name == name {
			return member
		}
	}
	return nil
}

func readWorkingTurn(team *turntaking.Instance, agent staffing.AgentRef, at time.Time) {
	team.ReadPanes(turntaking.PaneReadings{
		Before: []turntaking.PaneReading{{Agent: agent, Readiness: turntaking.Idle}},
		Now:    []turntaking.PaneReading{{Agent: agent, Readiness: turntaking.Working}},
		At:     at,
	})
}

func readBoxDelivery(t *testing.T, team *turntaking.Instance, agent staffing.AgentRef, at time.Time) turntaking.BoxDelivery {
	t.Helper()
	for _, effect := range team.ReadPanes(turntaking.PaneReadings{
		Now: []turntaking.PaneReading{{Agent: agent, Readiness: turntaking.Idle}}, At: at,
	}) {
		if effect.Delivery != nil {
			return effect.Delivery
		}
	}
	t.Fatal("missing delivery batch")
	return nil
}
