package activity

import (
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/turntaking"
	"github.com/aq2bq/hergy/internal/words"
)

// InstanceText is the state label a person reads in hergy status.
func InstanceText(state turntaking.InstanceActivity) string {
	return InstanceTerm(state).Text(i18n.English)
}

// JudgementText renders a team reply wait with its recipient and elapsed time.
func JudgementText(judgement turntaking.ActivityJudgement) string {
	if judgement.State() == turntaking.WaitingForTeam {
		return i18n.Tf("activity.line_waiting_team", judgement.Team(), durationWords(judgement.Timing()))
	}
	return InstanceText(judgement.State())
}

// InstanceTerm is the vocabulary ID the activity API gives the screen.
func InstanceTerm(state turntaking.InstanceActivity) words.TermID {
	switch state {
	case turntaking.WaitingAnswer:
		return words.TermWaitingForPermission
	case turntaking.WaitingTurn:
		return words.TermHanded
	case turntaking.Stalled:
		return words.TermStalled
	case turntaking.WaitingForTeam:
		return words.TermWaitingForTeam
	default:
		return words.TermWorking
	}
}

// Term is the vocabulary ID for a member's or worker's state.
func (s NodeState) Term() words.TermID {
	switch s {
	case Blocked:
		return words.TermWaitingForPermission
	case HandedOver:
		return words.TermHanded
	case Active:
		return words.TermWorking
	case Idle:
		return words.TermIdle
	default:
		return words.TermNotRunning
	}
}

// Slug is one node's state in the running-team instance state summaries: blocked,
// handed, active, idle or absent.
func (s NodeState) Slug() string {
	switch s {
	case Blocked:
		return "blocked"
	case HandedOver:
		return "handed"
	case Active:
		return "active"
	case Idle:
		return "idle"
	default:
		return "absent"
	}
}
