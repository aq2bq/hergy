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

var recoveryFailureText = map[recovery.Reason]string{
	recovery.NoConversation:    "status.recovery_no_session",
	recovery.AttemptsExhausted: "status.recovery_exhausted",
	recovery.CannotTellIdle:    "status.recovery_unknown",
	recovery.NoObservation:     "status.recovery_unreadable",
}

var recoveryWaitingText = map[recovery.Reason]string{
	recovery.UnsentText:     "status.recovery_waiting_draft",
	recovery.BackgroundTask: "status.recovery_waiting_background",
	recovery.TurnRunning:    "status.recovery_waiting_turn",
	recovery.RecentInput:    "status.recovery_waiting_input",
}

// RecoveryPhaseText renders the phase and its reason for status and logs.
func RecoveryPhaseText(p recovery.Phase, disposition recovery.RecipientDisposition) string {
	var text string
	switch p.Kind {
	case recovery.Settled, recovery.Ended:
		return ""
	case recovery.Checking:
		text = i18n.T("status.recovery_checking")
	case recovery.Restarting:
		text = i18n.Tf("status.recovery_restarting", p.Try, recovery.MaxTries)
	case recovery.Waiting:
		if p.On == recovery.Question {
			return words.TermWaitingForPermission.Text(i18n.English)
		}
		key := recoveryWaitingText[p.On]
		if key == "" {
			key = "status.recovery_checking"
		}
		text = i18n.T(key)
	case recovery.NeedsPerson:
		if p.On == recovery.MissingConversation {
			text = i18n.Tf("status.recovery_missing_session", p.Conversation)
			if len(p.Alternatives) > 0 {
				text += i18n.Tf("status.recovery_alternatives", strings.Join(p.Alternatives, ", "))
			}
		} else if p.On == recovery.AttemptsExhausted && !p.MissedEveryReport() {
			text = i18n.Tf("status.recovery_attempts_failed", p.Try)
		} else if key := recoveryFailureText[p.On]; key != "" {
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
