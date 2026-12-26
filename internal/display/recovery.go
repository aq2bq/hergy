package display

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/words"
)

//hergy:observation-projection Maps a saved recovery reason to its failure message key.
func recoveryFailureText(reason recovery.Reason) string {
	switch reason {
	case recovery.NoConversation:
		return "status.recovery_no_session"
	case recovery.AttemptsExhausted:
		return "status.recovery_exhausted"
	case recovery.CannotTellIdle:
		return "status.recovery_unknown"
	case recovery.NoObservation:
		return "status.recovery_unreadable"
	default:
		return ""
	}
}

//hergy:observation-projection Maps a saved recovery reason to its waiting message key.
func recoveryWaitingText(reason recovery.Reason) string {
	switch reason {
	case recovery.UnsentText:
		return "status.recovery_waiting_draft"
	case recovery.BackgroundTask:
		return "status.recovery_waiting_background"
	case recovery.TurnRunning:
		return "status.recovery_waiting_turn"
	case recovery.RecentInput:
		return "status.recovery_waiting_input"
	default:
		return ""
	}
}

// RecoveryPhaseText renders the phase and its reason for status and logs.
//
//hergy:observation-projection Renders a recovery phase and its saved reason.
func RecoveryPhaseText(p recovery.Phase, disposition recovery.RecipientDisposition) string {
	var text string
	switch p.State.(type) {
	case recovery.SettledPhase, recovery.EndedPhase, recovery.UnknownPhase, nil:
		return ""
	case recovery.CheckingPhase:
		text = i18n.T("status.recovery_checking")
	case recovery.RestartingPhase:
		text = i18n.Tf("status.recovery_restarting", p.Try, recovery.MaxTries)
	case recovery.WaitingPhase:
		if p.On == recovery.Question {
			return words.TermWaitingForPermission.Text(i18n.English)
		}
		key := recoveryWaitingText(p.On)
		if key == "" {
			key = "status.recovery_checking"
		}
		text = i18n.T(key)
	case recovery.NeedsPersonPhase:
		if p.On == recovery.MissingConversation {
			text = i18n.Tf("status.recovery_missing_session", p.Conversation)
			if len(p.Alternatives) > 0 {
				text += i18n.Tf("status.recovery_alternatives", strings.Join(p.Alternatives, ", "))
			}
		} else if p.On == recovery.AttemptsExhausted && !p.MissedEveryReport() {
			text = i18n.Tf("status.recovery_attempts_failed", p.Try)
		} else if key := recoveryFailureText(p.On); key != "" {
			text = i18n.T(key)
		}
	}
	if text != "" && disposition.ReplacementPending() {
		text += i18n.T("status.recovery_held_suffix")
	}
	return text
}

// WriteRecoveryChanges renders the watcher log announcements.
func WriteRecoveryChanges(out io.Writer, changes []recovery.Change) {
	if out == nil {
		return
	}
	for _, change := range changes {
		if change.Back {
			fmt.Fprint(out, i18n.Tf("turns.recovery_back", change.Member, change.Elapsed.Round(time.Second).String()))
		} else if text := RecoveryPhaseText(change.Current, change.CurrentDisposition); text != RecoveryPhaseText(change.Previous, change.PreviousDisposition) {
			fmt.Fprint(out, i18n.Tf("turns.recovery_phase", change.Member, text))
		}
	}
}

// WriteRecoveryRestarted reports a completed replacement.
func WriteRecoveryRestarted(out io.Writer, member, conversation string, attempt int) {
	fmt.Fprint(out, i18n.Tf("turns.recovery_restarted", member, conversation, attempt, recovery.MaxTries))
}
