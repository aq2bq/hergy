package recovery

import "github.com/aq2bq/hergy/internal/staffing"

// ScreenFacts records what the screen parser could find. A false field means
// the parser did not find that evidence, even if the screen is incomplete.
type ScreenFacts struct {
	Question       bool // A question or permission prompt was found.
	BackgroundHint bool // A background activity hint was found.
	InterruptHint  bool // An interrupt hint was found.
	InputDraft     bool // A draft was found in the input field.
	InputEmpty     bool // The input field was identified as empty.
	CompleteFooter bool // A complete footer was found.
}

// BeforeTurnHistory gives the provisional reason and whether reading the
// current process's turn history can inform the observation.
func (s ScreenFacts) BeforeTurnHistory() (reason Reason, readHistory bool) {
	reason = s.reason(true)
	switch reason {
	case Resting, TurnRunning, BackgroundTask:
		return reason, true
	case CannotTellIdle:
		return reason, s.reason(false) == Resting
	default:
		return reason, false
	}
}

// AfterTurnHistory gives the final reason and whether to read the terminal's
// last input to measure possible quiet time.
func (s ScreenFacts) AfterTurnHistory(hadTurn bool) (reason Reason, readLastInput bool) {
	reason = s.reason(hadTurn)
	return reason, reason == Resting
}

// The footer describes activity only after a turn. A truncated footer then
// cannot establish that an agent with empty input is resting.
func (s ScreenFacts) reason(hadTurn bool) Reason {
	switch {
	case s.Question:
		return Question
	case hadTurn && s.BackgroundHint:
		return BackgroundTask
	case hadTurn && s.InterruptHint:
		return TurnRunning
	case s.InputDraft:
		return UnsentText
	case s.InputEmpty && (!hadTurn || s.CompleteFooter):
		return Resting
	default:
		return CannotTellIdle
	}
}

// NeedsShellCheck reports whether the reader must confirm the shell has no
// children before observing its screen and last input.
func (p Presence) NeedsShellCheck() bool { return p == Shell }

// NeedsLiveReplacementRecheck selects a detailed live read for the final
// replacement check when the original observation was live.
func (p PaneObservation) NeedsLiveReplacementRecheck() bool { return p.Presence == Live }

// AddLivePane adds a successful detailed read and retains the pane sample
// when it can support a future replacement check.
func (o *Observation) AddLivePane(pane PaneObservation, samples map[string]PaneObservation) map[string]PaneObservation {
	o.On, o.LastInput, o.Started = pane.State, pane.LastInput, pane.Started
	if o.On == Resting {
		if samples == nil {
			samples = make(map[string]PaneObservation)
		}
		samples[o.Member()] = pane
	}
	return samples
}

// WitnessedExit asks Staffing to resolve the observed exit to a registered
// invocation.
func (o Observation) WitnessedExit(launch *staffing.Launch) (staffing.AgentExited, bool) {
	if o.Presence != Exited {
		return staffing.AgentExited{}, false
	}
	return launch.ObserveAgentExit(o.Agent)
}
