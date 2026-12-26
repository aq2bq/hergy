package recovery

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// Phase records one member's current recovery state and attempt progress.
type Phase struct {
	Agent staffing.AgentRef
	Attempts
	State PhaseState
}

// Attempts records the replacement budget and how much of it went to missing reports.
type Attempts struct {
	Try                int
	ReportsMissed      int
	KnowsReportsMissed bool
}

// PhaseState identifies the facts that belong to a single recovery phase.
//
//sumtype:decl
type PhaseState interface{ phaseState() }

// SettledPhase records a member that has returned or is within exit grace.
type SettledPhase struct {
	Outcome  Outcome
	ExitSeen time.Time
}

// EndedPhase records a member whose process stayed exited past the grace period.
type EndedPhase struct{}

// CheckingPhase measures the grace period for a member under review.
type CheckingPhase struct {
	Since time.Time
	// Unreadable carries the last sample when checking resumes before retry is due.
	Unreadable LiveReading
}

// WaitingPhase holds live evidence while another observation is needed.
type WaitingPhase struct {
	Since time.Time
	LiveReading
	Rest *RestInterval
}

// RestartingPhase holds a claim until the replacement reports or times out.
type RestartingPhase struct {
	Since          time.Time
	Previous       staffing.InvocationID
	Conversation   staffing.ConversationRef
	AwaitingReport staffing.AgentRef
}

// NeedsPersonPhase records why recovery needs a person to intervene.
type NeedsPersonPhase struct{ Cause NeedsPersonCause }

// UnknownPhase preserves a phase written by a version with different phase names.
type UnknownPhase struct {
	Name   string
	Reason Reason
}

func (SettledPhase) phaseState()     {}
func (EndedPhase) phaseState()       {}
func (CheckingPhase) phaseState()    {}
func (WaitingPhase) phaseState()     {}
func (RestartingPhase) phaseState()  {}
func (NeedsPersonPhase) phaseState() {}
func (UnknownPhase) phaseState()     {}

// WaitingReason describes a live observation that leaves recovery waiting.
type WaitingReason string

// LiveReading records the reason and process of a live observation.
// UnclearSince measures consecutive unreadable or inconclusive observations.
type LiveReading struct {
	Reason       WaitingReason
	PID          int
	UnclearSince time.Time
}

// RestInterval links consecutive resting observations of one process.
// Rex cannot report whether a process was resting between observations.
type RestInterval struct {
	Since          time.Time
	ProcessStarted time.Time
}

func (r RestInterval) reachedGrace(now time.Time) bool {
	return !r.Since.IsZero() && !now.Before(r.Since.Add(RestingGrace))
}

// NeedsPersonCause describes what prevents automatic recovery.
//
//sumtype:decl
type NeedsPersonCause interface{ needsPersonCause() }

// NeedsPersonReason is the saved reason automatic recovery needs a person.
type NeedsPersonReason string

// ObservationUnavailable keeps the observation window and last unclear reading.
type ObservationUnavailable struct {
	Since   time.Time
	Reading LiveReading
}

// AttemptsExhaustedCause indicates that the replacement budget was spent.
type AttemptsExhaustedCause struct{}

// ConversationUnavailable records the conversation that recovery could not resume.
type ConversationUnavailable struct {
	Reason        NeedsPersonReason
	Conversation  staffing.ConversationRef
	Alternatives  []string
	ObservedSince time.Time
	Claim         *FailedClaim
}

// FailedClaim identifies the invocation and start time of an unsuccessful claim.
type FailedClaim struct {
	Previous staffing.InvocationID
	At       time.Time
}

// UnknownCause preserves an unrecognized reason for needing a person.
type UnknownCause struct{ Reason NeedsPersonReason }

func (ObservationUnavailable) needsPersonCause()  {}
func (AttemptsExhaustedCause) needsPersonCause()  {}
func (ConversationUnavailable) needsPersonCause() {}
func (UnknownCause) needsPersonCause()            {}

// Reason is the shared projection of a phase's reason for status JSON and state files.
func (p Phase) Reason() Reason {
	switch s := p.State.(type) {
	case CheckingPhase:
		return Reason(s.Unreadable.Reason)
	case WaitingPhase:
		return Reason(s.Reason)
	case NeedsPersonPhase:
		switch cause := s.Cause.(type) {
		case ObservationUnavailable:
			return Reason(cause.Reading.Reason)
		case AttemptsExhaustedCause:
			return AttemptsExhausted
		case ConversationUnavailable:
			return Reason(cause.Reason)
		case UnknownCause:
			return Reason(cause.Reason)
		}
	case UnknownPhase:
		return s.Reason
	case SettledPhase, EndedPhase, RestartingPhase:
	}
	return NoClassifier
}

func (s ObservationUnavailable) unreadable() bool { return Reason(s.Reading.Reason) == NoObservation }

// ObservesLive reports whether another screen observation can advance the phase.
func (p Phase) ObservesLive() bool {
	switch s := p.State.(type) {
	case CheckingPhase, WaitingPhase:
		return true
	case NeedsPersonPhase:
		_, observes := s.Cause.(ObservationUnavailable)
		return observes
	case SettledPhase, EndedPhase, RestartingPhase, UnknownPhase:
	}
	return false
}

// A changed registration ends the association of live evidence with a process.
func (p Phase) forgetProcess() Phase {
	switch s := p.State.(type) {
	case CheckingPhase:
		s.Unreadable.PID = 0
		p.State = s
	case WaitingPhase:
		s.PID, s.Rest = 0, nil
		p.State = s
	case NeedsPersonPhase:
		if cause, ok := s.Cause.(ObservationUnavailable); ok {
			cause.Reading.PID = 0
			p.State = NeedsPersonPhase{Cause: cause}
		}
	case SettledPhase, EndedPhase, RestartingPhase, UnknownPhase:
	}
	return p
}
