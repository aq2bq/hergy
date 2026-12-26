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
	switch p.Kind {
	case "settled":
		return recovery.SettledPhase{Outcome: recovery.Outcome(p.Outcome), ExitSeen: p.Since}
	case "ended":
		return recovery.EndedPhase{}
	case "checking":
		switch reason {
		case recovery.NoClassifier, recovery.NoObservation:
		case recovery.Resting, recovery.UnsentText, recovery.BackgroundTask, recovery.TurnRunning, recovery.Question,
			recovery.CannotTellIdle, recovery.RecentInput, recovery.MissingConversation, recovery.NoConversation, recovery.AttemptsExhausted:
			reading = recovery.LiveReading{}
		}
		return recovery.CheckingPhase{Since: p.Since, Unreadable: reading}
	case "waiting":
		wait := recovery.WaitingPhase{Since: p.Since, LiveReading: reading}
		if !p.RestingSince.IsZero() {
			wait.Rest = &recovery.RestInterval{Since: p.RestingSince, ProcessStarted: p.ProcessStarted}
		}
		return wait
	case "restarting":
		return recovery.RestartingPhase{Since: p.Since, Previous: p.Previous, Conversation: p.Session,
			AwaitingReport: p.AwaitingReport.restore()}
	case "needs-person":
		return recovery.NeedsPersonPhase{Cause: p.needsPersonCause(reason, reading)}
	default:
		return recovery.UnknownPhase{Name: p.Kind, Reason: reason}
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
	p := savedPhase{phaseFields: phaseFields{On: string(phase.Reason()), Try: phase.Try},
		Agent: savedAgent(phase.Agent)}
	if phase.KnowsReportsMissed {
		p.ReportsMissed = &phase.ReportsMissed
	}

	switch s := phase.State.(type) {
	case recovery.SettledPhase:
		p.Kind = "settled"
		p.Since, p.Outcome = s.ExitSeen, string(s.Outcome)
	case recovery.EndedPhase:
		p.Kind = "ended"
	case recovery.CheckingPhase:
		p.Kind = "checking"
		p.Since, p.PID, p.UnclearSince = s.Since, s.Unreadable.PID, s.Unreadable.UnclearSince
	case recovery.WaitingPhase:
		p.Kind = "waiting"
		p.Since, p.PID, p.UnclearSince = s.Since, s.PID, s.UnclearSince
		if s.Rest != nil {
			p.RestingSince, p.ProcessStarted = s.Rest.Since, s.Rest.ProcessStarted
		}
	case recovery.RestartingPhase:
		p.Kind = "restarting"
		p.Since, p.Previous, p.Session = s.Since, s.Previous, s.Conversation
		p.AwaitingReport = savedAgent(s.AwaitingReport)
	case recovery.NeedsPersonPhase:
		p.Kind = "needs-person"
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
		case recovery.AttemptsExhaustedCause, recovery.UnknownCause:
		}
	case recovery.UnknownPhase:
		p.Kind = s.Name
	}
	return p
}
