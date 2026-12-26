package statefile

import "github.com/aq2bq/hergy/internal/recovery"

func (p savedPhase) restore() recovery.Phase {
	if p.Kind == "" {
		return recovery.Phase{State: recovery.SettledPhase{}, Attempts: recovery.Attempts{KnowsReportsMissed: true}}
	}
	phase := recovery.Phase{Agent: p.Agent.restore(), Attempts: recovery.Attempts{Try: p.Try}, State: p.state()}
	if p.ReportsMissed != nil {
		phase.KnowsReportsMissed, phase.ReportsMissed = true, *p.ReportsMissed
	}
	return phase
}

//hergy:observation-projection Decodes the saved phase and reason.
func (p savedPhase) state() recovery.PhaseState {
	reason := recovery.Reason(p.On)
	reading := recovery.LiveReading{Reason: recovery.WaitingReason(reason), PID: p.PID, UnclearSince: p.UnclearSince}
	switch recovery.Kind(p.Kind) {
	case recovery.Settled:
		return recovery.SettledPhase{Outcome: recovery.Outcome(p.Outcome), ExitSeen: p.Since}
	case recovery.Ended:
		return recovery.EndedPhase{}
	case recovery.Checking:
		switch reason {
		case recovery.NoClassifier, recovery.NoObservation:
		case recovery.Resting, recovery.UnsentText, recovery.BackgroundTask, recovery.TurnRunning, recovery.Question,
			recovery.CannotTellIdle, recovery.RecentInput, recovery.MissingConversation, recovery.NoConversation, recovery.AttemptsExhausted:
			reading = recovery.LiveReading{}
		}
		return recovery.CheckingPhase{Since: p.Since, Unreadable: reading}
	case recovery.Waiting:
		wait := recovery.WaitingPhase{Since: p.Since, LiveReading: reading}
		if !p.RestingSince.IsZero() {
			wait.Rest = &recovery.RestInterval{Since: p.RestingSince, ProcessStarted: p.ProcessStarted}
		}
		return wait
	case recovery.Restarting:
		return recovery.RestartingPhase{Since: p.Since, Previous: p.Previous, Conversation: p.Session,
			AwaitingReport: p.AwaitingReport.restore()}
	case recovery.NeedsPerson:
		return recovery.NeedsPersonPhase{Cause: p.needsPersonCause(reason, reading)}
	default:
		return recovery.UnknownPhase{Name: recovery.Kind(p.Kind), Reason: reason}
	}
}

//hergy:observation-projection Decodes the saved reason for needing a person.
func (p savedPhase) needsPersonCause(reason recovery.Reason, reading recovery.LiveReading) recovery.NeedsPersonCause {
	switch reason {
	case recovery.CannotTellIdle, recovery.NoObservation:
		return recovery.ObservationUnavailable{Since: p.Since, Reading: reading}
	case recovery.AttemptsExhausted:
		return recovery.AttemptsExhaustedCause{}
	case recovery.MissingConversation, recovery.NoConversation:
		cause := recovery.ConversationUnavailable{
			Reason: recovery.NeedsPersonReason(reason), Conversation: p.Session, Alternatives: p.Alternatives,
		}
		if p.Previous != "" {
			cause.Claim = &recovery.FailedClaim{Previous: p.Previous, At: p.Since}
		} else {
			cause.ObservedSince = p.Since
		}
		return cause
	default:
		return recovery.UnknownCause{Reason: recovery.NeedsPersonReason(reason)}
	}
}

// projectPhase writes the original keys in both the legacy row and the model.
//
//hergy:observation-projection Writes the saved recovery phase and reason.
func projectPhase(phase recovery.Phase) savedPhase {
	p := savedPhase{phaseFields: phaseFields{Kind: string(phase.Kind()), On: string(phase.Reason()), Try: phase.Try},
		Agent: savedAgent(phase.Agent)}
	if phase.KnowsReportsMissed {
		p.ReportsMissed = &phase.ReportsMissed
	}

	switch s := phase.State.(type) {
	case recovery.SettledPhase:
		p.Since, p.Outcome = s.ExitSeen, string(s.Outcome)
	case recovery.CheckingPhase:
		p.Since, p.PID, p.UnclearSince = s.Since, s.Unreadable.PID, s.Unreadable.UnclearSince
	case recovery.WaitingPhase:
		p.Since, p.PID, p.UnclearSince = s.Since, s.PID, s.UnclearSince
		if s.Rest != nil {
			p.RestingSince, p.ProcessStarted = s.Rest.Since, s.Rest.ProcessStarted
		}
	case recovery.RestartingPhase:
		p.Since, p.Previous, p.Session = s.Since, s.Previous, s.Conversation
		p.AwaitingReport = savedAgent(s.AwaitingReport)
	case recovery.NeedsPersonPhase:
		switch cause := s.Cause.(type) {
		case recovery.ObservationUnavailable:
			p.Since, p.PID, p.UnclearSince = cause.Since, cause.Reading.PID, cause.Reading.UnclearSince
		case recovery.ConversationUnavailable:
			p.Session, p.Alternatives = cause.Conversation, cause.Alternatives
			if cause.Claim != nil {
				p.Since, p.Previous = cause.Claim.At, cause.Claim.Previous
			} else {
				p.Since = cause.ObservedSince
			}
		}
	}
	return p
}
