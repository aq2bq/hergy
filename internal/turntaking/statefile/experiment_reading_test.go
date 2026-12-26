package statefile_test

import (
	"slices"

	"github.com/aq2bq/hergy/internal/staffing"
	tt "github.com/aq2bq/hergy/internal/turntaking"
)

func recordedMember(record tt.InstanceRecord, ref staffing.MemberRef) *tt.MemberRecord {
	for _, member := range record.Participations {
		if member.Ref == ref {
			return member
		}
	}
	return nil
}

func recordedHook(record tt.InstanceRecord, accepted staffing.AcceptedTurnDone) bool {
	signal := accepted.Signal()
	signal.At = signal.At.UTC()
	return slices.ContainsFunc(record.Hooks, func(h tt.HookRecord) bool {
		return h.Agent == accepted.Agent() && h.Signal == signal
	})
}

func partyLabel(party tt.PartyRecord) string {
	if party.Member == nil {
		return "human"
	}
	return party.Member.Name
}

func recordedWaiting(q *tt.QuestionRecord) []string {
	var waiting []string
	seen := make(map[*tt.MemberRecord]bool)
	for _, handoff := range q.Handoffs {
		if m := handoff.From.Member; m != nil && !seen[m] {
			seen[m] = true
			waiting = append(waiting, m.Name)
		}
	}
	return waiting
}
