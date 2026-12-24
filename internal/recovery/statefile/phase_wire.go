package statefile

import "github.com/aq2bq/hergy/internal/recovery"

// Keep the spellings shared by the legacy fields and recovery_model. A file
// with an unrecognized phase or reason has always kept that text on rewrite.
func savePhaseKind(value recovery.Kind) string {
	switch value {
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
		return string(value)
	}
}

func readPhaseKind(value string) recovery.Kind {
	switch value {
	case "settled":
		return recovery.Settled
	case "ended":
		return recovery.Ended
	case "checking":
		return recovery.Checking
	case "waiting":
		return recovery.Waiting
	case "restarting":
		return recovery.Restarting
	case "needs-person":
		return recovery.NeedsPerson
	default:
		return recovery.Kind(value)
	}
}

//hergy:observation-projection Writes the saved value of a recovery reason.
func savePhaseReason(value recovery.Reason) string {
	switch value {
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
		return string(value)
	}
}

func readPhaseReason(value string) recovery.Reason {
	switch value {
	case "":
		return recovery.NoClassifier
	case "resting":
		return recovery.Resting
	case "draft":
		return recovery.UnsentText
	case "background-task":
		return recovery.BackgroundTask
	case "turn":
		return recovery.TurnRunning
	case "question":
		return recovery.Question
	case "unknown":
		return recovery.CannotTellIdle
	case "recent-input":
		return recovery.RecentInput
	case "no-observation":
		return recovery.NoObservation
	case "missing-session":
		return recovery.MissingConversation
	case "no-session":
		return recovery.NoConversation
	case "attempts-exhausted":
		return recovery.AttemptsExhausted
	default:
		return recovery.Reason(value)
	}
}

func saveOutcome(value recovery.Outcome) string {
	switch value {
	case recovery.Restored:
		return "restored"
	case recovery.Recovered:
		return "recovered"
	case "":
		return ""
	default:
		return string(value)
	}
}

func readOutcome(value string) recovery.Outcome {
	switch value {
	case "restored":
		return recovery.Restored
	case "recovered":
		return recovery.Recovered
	case "":
		return ""
	default:
		return recovery.Outcome(value)
	}
}
