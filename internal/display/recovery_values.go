package display

import "github.com/aq2bq/hergy/internal/recovery"

// RecoveryPhaseValue projects a phase to the status JSON value.
func RecoveryPhaseValue(kind recovery.Kind) string {
	switch kind {
	case recovery.Settled:
		return "settled"
	case recovery.Ended:
		return "ended"
	case recovery.Checking:
		return "checking"
	case recovery.Waiting:
		return "waiting"
	case recovery.Restarting:
		return "restarting"
	case recovery.NeedsPerson:
		return "needs-person"
	default:
		// Preserve the spelling of an unrecognized saved phase.
		return string(kind)
	}
}

// RecoveryReasonValue projects a reason to the status JSON value.
//
//hergy:observation-projection Writes the public recovery reason.
func RecoveryReasonValue(reason recovery.Reason) string {
	switch reason {
	case recovery.NoClassifier:
		return ""
	case recovery.Resting:
		return "resting"
	case recovery.UnsentText:
		return "draft"
	case recovery.BackgroundTask:
		return "background-task"
	case recovery.TurnRunning:
		return "turn"
	case recovery.Question:
		return "question"
	case recovery.CannotTellIdle:
		return "unknown"
	case recovery.RecentInput:
		return "recent-input"
	case recovery.NoObservation:
		return "no-observation"
	case recovery.MissingConversation:
		return "missing-session"
	case recovery.NoConversation:
		return "no-session"
	case recovery.AttemptsExhausted:
		return "attempts-exhausted"
	default:
		// Old records can carry reasons that this version does not recognize.
		return string(reason)
	}
}
