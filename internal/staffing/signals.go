package staffing

import "time"

// TurnDoneSignal is a hook report as addressed by its writer.
type TurnDoneSignal struct {
	Launch       LaunchRef
	Label        string
	ID           InvocationID
	Pane         PaneRef
	At           time.Time
	Text         string
	Source       string
	Conversation ConversationCheck
}

// SignalDisposition determines what to do with one hook report.
type SignalDisposition uint8

// A hook is discarded, held for placement, or admitted. InternalThreadSignal
// identifies a discard caused by the absence of a member conversation.
const (
	DiscardSignal SignalDisposition = iota
	AwaitingPlacement
	SignalAccepted
	InternalThreadSignal
)

// AcceptedTurnDone proves that the addressed invocation matched the registration.
type AcceptedTurnDone struct {
	agent  AgentRef
	signal TurnDoneSignal
}

// Valid reports whether Staffing accepted the signal.
func (a AcceptedTurnDone) Valid() bool { return a.agent.ID != "" }

// Agent identifies the invocation that wrote the signal.
func (a AcceptedTurnDone) Agent() AgentRef { return a.agent }

// Signal returns the hook's admitted facts.
func (a AcceptedTurnDone) Signal() TurnDoneSignal { return a.signal }

// AcceptTurnDone holds early signals until placement and still accepts a
// matching signal written before its invocation's process exited.
func (l *Launch) AcceptTurnDone(signal TurnDoneSignal) (AcceptedTurnDone, SignalDisposition) {
	if l == nil || signal.Launch != l.Ref() || signal.Launch == "" {
		return AcceptedTurnDone{}, DiscardSignal
	}
	invocation, ok := l.Invocation(signal.Label)
	if !ok || invocation.ID == "" || invocation.ID != signal.ID ||
		(signal.Source != "" && invocation.Kind.String() != signal.Source) ||
		(invocation.Pane != "" && invocation.Pane != signal.Pane) {
		return AcceptedTurnDone{}, DiscardSignal
	}
	if signal.Conversation.Storage() == ConversationMissing {
		return AcceptedTurnDone{}, InternalThreadSignal
	}
	if invocation.Pane == "" {
		return AcceptedTurnDone{}, AwaitingPlacement
	}
	ref := AgentRef{Member: l.Member(signal.Label), ID: invocation.ID, Pane: invocation.Pane}
	return AcceptedTurnDone{ref, signal}, SignalAccepted
}

// ReportedConversation returns the conversation an admitted hook may record.
// A failed storage read preserves the reply and the previous conversation.
func (s TurnDoneSignal) ReportedConversation() ConversationRef {
	switch s.Conversation.Storage() {
	case ConversationMissing, ConversationReadFailed:
		return ""
	default:
		return s.Conversation.Ref()
	}
}

// PaneObservation ties a terminal label to an observed pane.
type PaneObservation struct {
	Label string
	Pane  PaneRef
}

// AcceptedTellOrigin identifies an observed member or an outside sender.
type AcceptedTellOrigin struct {
	member MemberRef
	valid  bool
}

// Member is empty for an accepted outside sender.
func (o AcceptedTellOrigin) Member() MemberRef { return o.member }

// Valid reports whether Staffing accepted the caller.
func (o AcceptedTellOrigin) Valid() bool { return o.valid }

// ResolveTellOrigin finds the sender in the observed roster. A retained old
// pane is ineligible even if Rex names it after the current member.
func (l *Launch) ResolveTellOrigin(pane PaneRef, observed []PaneObservation) (AcceptedTellOrigin, bool) {
	if l == nil {
		return AcceptedTellOrigin{valid: true}, true
	}
	for _, swap := range l.registration.Replacements {
		if swap.Previous.Pane == pane && pane != "" {
			return AcceptedTellOrigin{}, false
		}
	}
	for _, current := range observed {
		if current.Pane != pane || pane == "" {
			continue
		}
		if registered, ok := l.Invocation(current.Label); ok && registered.Pane != pane {
			return AcceptedTellOrigin{}, false
		}
		return AcceptedTellOrigin{member: l.Member(current.Label), valid: true}, true
	}
	return AcceptedTellOrigin{valid: true}, true
}

// AgentExited reports an exit observed for an agent Staffing still recognizes.
type AgentExited struct{ agent AgentRef }

// Valid reports whether Staffing recognized the observed agent.
func (e AgentExited) Valid() bool { return e.agent.ID != "" }

// Agent identifies the invocation whose process exited.
func (e AgentExited) Agent() AgentRef { return e.agent }

// ObserveAgentExit matches an exit read by the terminal adapter to the current
// registration. The caller supplies the observation that the process exited.
func (l *Launch) ObserveAgentExit(ref AgentRef) (AgentExited, bool) {
	if l == nil || ref.ID == "" {
		return AgentExited{}, false
	}
	current, ok := l.Agent(ref.Member.Name)
	if !ok || current.Ref != ref {
		return AgentExited{}, false
	}
	return AgentExited{agent: ref}, true
}
