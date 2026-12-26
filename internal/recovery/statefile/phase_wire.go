package statefile

import (
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Keep the spellings shared by the legacy fields and recovery_model. A file
// with an unrecognized phase or reason has always kept that text on rewrite.
func savePhaseState(state recovery.PhaseState) string {
	switch phase := state.(type) {
	case recovery.SettledPhase:
		return "settled"
	case recovery.EndedPhase:
		return "ended"
	case recovery.CheckingPhase:
		return "checking"
	case recovery.WaitingPhase:
		return "waiting"
	case recovery.RestartingPhase:
		return "restarting"
	case recovery.NeedsPersonPhase:
		return "needs-person"
	case recovery.UnknownPhase:
		return phase.Name
	case nil:
		return ""
	}
	return ""
}

func readPhaseState(value string, history recovery.PhaseHistory) (recovery.PhaseState, recovery.PhaseHistory) {
	switch value {
	case "":
		return nil, history
	case "settled":
		state := recovery.SettledPhase{Outcome: history.Outcome}
		history.Outcome = ""
		return state, history
	case "ended":
		return recovery.EndedPhase{}, history
	case "checking":
		return recovery.CheckingPhase{}, history
	case "waiting":
		return recovery.WaitingPhase{}, history
	case "restarting":
		state := recovery.RestartingPhase{AwaitingReport: history.AwaitingReport}
		history.AwaitingReport = staffing.AgentRef{}
		return state, history
	case "needs-person":
		return recovery.NeedsPersonPhase{}, history
	default:
		return recovery.UnknownPhase{Name: value}, history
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
