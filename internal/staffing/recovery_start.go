package staffing

import (
	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/domain/name"
)

// RecoveryStart identifies the template or saved hire that can be rebuilt.
type RecoveryStart struct {
	Configured *MemberStart
	Hired      *RecoveryHire
}

// RecoveryHire contains the hire inputs needed to rebuild a worker.
type RecoveryHire struct {
	Short, Purpose, From string
}

// RecoveryStart prefers the current team template to retained hire data.
func (l *Launch) RecoveryStart(teamInstance name.InstanceName, starts []MemberStart, member string) RecoveryStart {
	for _, start := range starts {
		if start.Name.String() == member {
			return RecoveryStart{Configured: &start}
		}
	}
	if hire, found := l.HiredWorker(member); found {
		short := name.ShortIn(name.Observe(member), teamInstance.Observation()).String()
		return RecoveryStart{Hired: &RecoveryHire{Short: short, Purpose: hire.Purpose, From: hire.From}}
	}
	return RecoveryStart{}
}

// MatchesRecoveryStart reports whether a prepared start can restore this agent.
func (a Agent) MatchesRecoveryStart(start MemberStart, found bool) bool {
	return found && start.Kind == a.Kind
}

// RecoveryInstructions is the exact system text last installed for the member.
// A chat receipt and receipts from older launches have no system text.
func (l *Launch) RecoveryInstructions(member string) (body, lang string) {
	receipt, ok := l.instructionReceipt(member)
	if !ok || receipt.Input.Delivery.Value() == instructions.Message {
		return "", ""
	}
	return receipt.Input.SystemBody, receipt.Input.Lang
}
