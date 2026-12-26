package settings

import "slices"

// Ledger is one rule a team template writes in ledger:: a write, and the
// members allowed to make it. It is the shape hergy can check now; another
// shape (a chain, an order) would be a new field beside it (spec-ledger, 足さないもの).
type Ledger struct {
	// Write is the name of a gy write, as the first two words of its why: "req
	// approve", "question close", or "question to human" for a question whose
	// decider is no member of the team template.
	Write string
	// Members are the member names allowed to make the write, in the order the
	// line writes them. A worker's name cannot be here: a worker takes no rules.
	Members []string
}

// ledgerWrites is the writes ledger: may name. The first ten are gy's own write
// names (the first two words of the why a write carries); questionToHuman is
// opening a question whose decider is no member of the team template (spec-ledger).
var ledgerWrites = []string{
	"req add",
	"req approve",
	"req done",
	"req revise",
	"criterion satisfy",
	"need add",
	"need close",
	"decide",
	QuestionAdd,
	"question close",
	QuestionToHuman,
}

// The two writes a question needs, told apart by its decider: QuestionAdd is a
// question whose decider is a member of the team template, and QuestionToHuman is one
// whose decider is nobody in the team template (the human, or outside it). A template's
// ledger: may name either.
const (
	QuestionAdd     = "question add"
	QuestionToHuman = "question to human"
)

// AllowsLedgerWrite reports whether a name is one ledger: may write.
func AllowsLedgerWrite(name string) bool {
	return slices.Contains(ledgerWrites, name)
}

// LedgerWrites returns the names a template may use, in display order.
func LedgerWrites() []string { return slices.Clone(ledgerWrites) }

// Allows reports whether the rule permits this member to make its write.
func (r Ledger) Allows(member string) bool { return slices.Contains(r.Members, member) }

// LedgerPartyProblem checks that a writer named by a ledger rule is a member.
func LedgerPartyProblem(members []MemberNode, workers []WorkerSlot, name string) string {
	for _, member := range members {
		if name == member.Name.String() {
			return ""
		}
	}
	for _, worker := range workers {
		if name == worker.ID().Name || name == worker.Purpose.String() {
			return "error.ledger_worker_name"
		}
	}
	return "error.ledger_no_member"
}
