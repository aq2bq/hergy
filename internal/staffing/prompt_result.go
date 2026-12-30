package staffing

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/domain/instructions"
)

// PromptOperation distinguishes an invocation's initial prompt from a resend.
type PromptOperation uint8

// A replacement also receives its own initial prompt.
const (
	PromptInitial PromptOperation = iota + 1
	PromptResend
	PromptFileUpdate
)

// PromptInput holds the original text and the facts used to build it.
type PromptInput struct {
	Agent            AgentRef
	Short            string
	Body             string
	Delivery         instructions.Method
	SystemBody       string
	Docs             []RuleText
	TurnDestinations []string // Nil on receipts saved before edges were recorded.
	Start            string
	Env              string
	Executable       string
	Lang             string
	Command          string
	Operation        PromptOperation
}

// ReceiptResult describes the state of one member prompt.
type ReceiptResult string

// A pending prompt has been requested. The other values describe completed reports.
const (
	ReceiptPending     ReceiptResult = "pending"
	ReceiptConfirmed   ReceiptResult = "confirmed"
	ReceiptUnconfirmed ReceiptResult = "unconfirmed"
	ReceiptRefused     ReceiptResult = "refused"
)

// PromptOutcome records a bootstrap result against the addressed agent.
type PromptOutcome struct {
	Agent  AgentRef
	Result ReceiptResult
}

// BootstrapRetries lists members whose current bootstrap needs a confirmed resend.
func (l *Launch) BootstrapRetries() []string {
	pending := make(map[string]AgentRef)
	for _, outcome := range l.registration.Bootstrap {
		ref := outcome.Agent
		if _, current := l.CurrentAgent(ref); !current || ref.Member.Hire != (HireRef{}) {
			continue
		}
		switch outcome.Result {
		case ReceiptRefused, ReceiptUnconfirmed:
			pending[ref.Member.Name] = ref
		case ReceiptConfirmed:
			delete(pending, ref.Member.Name)
		case ReceiptPending:
		}
	}
	for _, receipt := range l.registration.Received {
		ref := receipt.Input.Agent
		if ref.ID != "" && pending[ref.Member.Name].ID == ref.ID {
			delete(pending, ref.Member.Name)
		}
	}
	return slices.Sorted(maps.Keys(pending))
}

// RecordPromptResult accepts a completed report for the addressed invocation
// and reports whether the registration changed.
func (l *Launch) RecordPromptResult(input PromptInput, result ReceiptResult, at time.Time) (bool, error) {
	if input.Operation != PromptInitial && input.Operation != PromptResend && input.Operation != PromptFileUpdate {
		return false, fmt.Errorf("unknown member prompt operation %d", input.Operation)
	}
	switch result {
	case ReceiptConfirmed, ReceiptUnconfirmed, ReceiptRefused:
	default:
		return false, fmt.Errorf("member prompt has no completed receipt: %q", result)
	}
	if _, ok := l.CurrentAgent(input.Agent); !ok || input.Agent.ID == "" {
		return false, ErrRunChanged
	}
	initial := input.Operation == PromptInitial
	if initial {
		l.registration.Bootstrap = append(l.registration.Bootstrap, PromptOutcome{Agent: input.Agent, Result: result})
	}
	member := input.Agent.Member.Name
	if _, hired := l.HiredWorker(member); hired {
		return initial, nil
	}
	// A later terminal report can be saved first when submissions overlap.
	if previous, exists := l.instructionReceipt(member); exists && at.Before(previous.Time) {
		return initial, nil
	}
	receipt := Receipt{Input: input, Time: at}
	if result != ReceiptConfirmed {
		if initial {
			if input.SystemBody == "" {
				delete(l.registration.UnconfirmedSystem, member)
			} else {
				if l.registration.UnconfirmedSystem == nil {
					l.registration.UnconfirmedSystem = make(map[string]Receipt)
				}
				l.registration.UnconfirmedSystem[member] = receipt.clone()
			}
		}
		return initial, nil
	}
	l.Receive([]Receipt{receipt}, input.Operation)
	return true, nil
}

func (l *Launch) unconfirmedSystem(member string) (Receipt, bool) {
	saved, ok := l.registration.UnconfirmedSystem[member]
	return saved, ok && saved.Input.Agent.ID == l.registration.Invocations[member].ID
}

func (l *Launch) discardPreviousUnconfirmedSystem(member string, current InvocationID) {
	if saved, ok := l.registration.UnconfirmedSystem[member]; ok && saved.Input.Agent.ID != current {
		delete(l.registration.UnconfirmedSystem, member)
	}
}

// CarryRecoveredInstructions reattaches an unconfirmed system snapshot
// after recovery has installed it for the replacement invocation.
func (l *Launch) CarryRecoveredInstructions(ref AgentRef) {
	label := ref.Member.Name
	saved, ok := l.registration.UnconfirmedSystem[label]
	replacement := l.registration.Replacements[label]
	if ok && replacement.Request == ref.ID && replacement.Previous.ID == saved.Input.Agent.ID {
		saved.Input.Agent = ref
		l.registration.UnconfirmedSystem[label] = saved
	}
}
