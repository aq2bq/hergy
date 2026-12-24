package staffing

import "fmt"

// PromptKind distinguishes the first prompt on an invocation from a resend.
type PromptKind uint8

// Member prompts are either the initial submission or a resend.
const (
	PromptBootstrap PromptKind = iota + 1
	PromptResend
)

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

// RecordPromptResult accepts a completed prompt for the addressed invocation
// and returns whether the member has received a confirmed prompt. Only
// bootstrap outcomes belong in the registration's bootstrap history.
func (l *Launch) RecordPromptResult(label string, id InvocationID, pane PaneRef, kind PromptKind, result ReceiptResult) (bool, error) {
	if kind != PromptBootstrap && kind != PromptResend {
		return false, fmt.Errorf("unknown member prompt kind %d", kind)
	}
	switch result {
	case ReceiptConfirmed, ReceiptUnconfirmed, ReceiptRefused:
	default:
		return false, fmt.Errorf("member prompt has no completed receipt: %q", result)
	}
	agent, ok := l.AgentAt(label, id, pane)
	if !ok {
		return false, ErrRunChanged
	}
	member := agent.Ref.Member
	if kind == PromptBootstrap {
		l.registration.Bootstrap = append(l.registration.Bootstrap, PromptOutcome{Agent: agent.Ref, Result: result})
	} else if result == ReceiptConfirmed {
		if l.confirmedResends == nil {
			l.confirmedResends = make(map[MemberRef]struct{})
		}
		l.confirmedResends[member] = struct{}{}
	}
	return l.hasConfirmedPrompt(member), nil
}

// hasConfirmedPrompt answers for the member. A saved Receipt is keyed by
// name and can survive a replacement, so it cannot prove receipt by the
// current invocation. Successful resends are saved separately by Receive.
func (l *Launch) hasConfirmedPrompt(member MemberRef) bool {
	if _, ok := l.confirmedResends[member]; ok {
		return true
	}
	if _, ok := l.applyReceipt(member.Name); ok {
		return true
	}
	for _, outcome := range l.registration.Bootstrap {
		if outcome.Agent.Member == member && outcome.Result == ReceiptConfirmed {
			return true
		}
	}
	return false
}
