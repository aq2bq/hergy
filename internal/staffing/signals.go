package staffing

import "time"

// TurnDoneSignal is a hook report as addressed by its writer.
type TurnDoneSignal struct {
	Launch LaunchRef
	Label  string
	ID     InvocationID
	Pane   PaneRef
	At     time.Time
	Text   string
	Source string
}

type SignalDisposition uint8

const (
	DiscardSignal SignalDisposition = iota
	AwaitingPlacement
	SignalAccepted
)

type AcceptedTurnDone struct {
	agent  AgentRef
	signal TurnDoneSignal
}

func (a AcceptedTurnDone) Valid() bool            { return a.agent.ID != "" }
func (a AcceptedTurnDone) Agent() AgentRef        { return a.agent }
func (a AcceptedTurnDone) Signal() TurnDoneSignal { return a.signal }

// AcceptTurnDone holds early signals until placement and still accepts a
// matching signal written before its invocation's process exited.
func (l *Launch) AcceptTurnDone(signal TurnDoneSignal) (AcceptedTurnDone, SignalDisposition) {
	if l == nil || signal.Launch != l.Ref() || signal.Launch == "" {
		return AcceptedTurnDone{}, DiscardSignal
	}
	invocation, ok := l.Invocation(signal.Label)
	if !ok || invocation.ID == "" || invocation.ID != signal.ID {
		return AcceptedTurnDone{}, DiscardSignal
	}
	if invocation.Pane == "" {
		return AcceptedTurnDone{}, AwaitingPlacement
	}
	if invocation.Pane != signal.Pane {
		return AcceptedTurnDone{}, DiscardSignal
	}
	ref := AgentRef{Member: l.Member(signal.Label), ID: invocation.ID, Pane: invocation.Pane}
	return AcceptedTurnDone{ref, signal}, SignalAccepted
}

type PaneObservation struct {
	Label string
	Pane  PaneRef
}

type AcceptedTellOrigin struct {
	member MemberRef
	valid  bool
}

func (o AcceptedTellOrigin) Member() MemberRef { return o.member }
func (o AcceptedTellOrigin) Valid() bool       { return o.valid }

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
