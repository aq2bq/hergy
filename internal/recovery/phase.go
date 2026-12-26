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
type PhaseState interface{ kind() Kind }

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
	Name   Kind
	Reason Reason
}

func (SettledPhase) kind() Kind     { return Settled }
func (EndedPhase) kind() Kind       { return Ended }
func (CheckingPhase) kind() Kind    { return Checking }
func (WaitingPhase) kind() Kind     { return Waiting }
func (RestartingPhase) kind() Kind  { return Restarting }
func (NeedsPersonPhase) kind() Kind { return NeedsPerson }
func (s UnknownPhase) kind() Kind   { return s.Name }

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
type NeedsPersonCause interface{ why() NeedsPersonReason }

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

func (s ObservationUnavailable) why() NeedsPersonReason  { return NeedsPersonReason(s.Reading.Reason) }
func (AttemptsExhaustedCause) why() NeedsPersonReason    { return NeedsPersonReason(AttemptsExhausted) }
func (s ConversationUnavailable) why() NeedsPersonReason { return s.Reason }
func (s UnknownCause) why() NeedsPersonReason            { return s.Reason }

// Kind identifies the phase for status and persistence projections.
func (p Phase) Kind() Kind {
	if p.State == nil {
		return ""
	}
	return p.State.kind()
}

// Reason returns the phase's reason as shown in status and persisted to disk.
func (p Phase) Reason() Reason {
	switch s := p.State.(type) {
	case CheckingPhase:
		return Reason(s.Unreadable.Reason)
	case WaitingPhase:
		return Reason(s.Reason)
	case NeedsPersonPhase:
		return Reason(s.Cause.why())
	case UnknownPhase:
		return s.Reason
	default:
		return NoClassifier
	}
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
	default:
		return false
	}
}

func (p Phase) since() time.Time {
	switch s := p.State.(type) {
	case CheckingPhase:
		return s.Since
	case WaitingPhase:
		return s.Since
	case RestartingPhase:
		return s.Since
	case NeedsPersonPhase:
		switch cause := s.Cause.(type) {
		case ObservationUnavailable:
			return cause.Since
		case ConversationUnavailable:
			if cause.Claim != nil {
				return cause.Claim.At
			}
			return cause.ObservedSince
		}
	}
	return time.Time{}
}

func (p Phase) previousInvocation() staffing.InvocationID {
	switch s := p.State.(type) {
	case RestartingPhase:
		return s.Previous
	case NeedsPersonPhase:
		if cause, ok := s.Cause.(ConversationUnavailable); ok && cause.Claim != nil {
			return cause.Claim.Previous
		}
	}
	return ""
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
	}
	return p
}
