package ops

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/status"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/words"
)

var recoveryFailureText = map[recovery.Reason]string{
	recovery.NoSession:         "status.recovery_no_session",
	recovery.AttemptsExhausted: "status.recovery_exhausted",
	recovery.Unknown:           "status.recovery_unknown",
	recovery.NoObservation:     "status.recovery_unreadable",
}

var recoveryWaitingText = map[recovery.Reason]string{
	recovery.Draft:       "status.recovery_waiting_draft",
	recovery.Background:  "status.recovery_waiting_background",
	recovery.Turn:        "status.recovery_waiting_turn",
	recovery.RecentInput: "status.recovery_waiting_input",
}

func recoveryPhaseText(p recovery.Phase) string {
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
		if p.On == recovery.MissingSession {
			text = i18n.Tf("status.recovery_missing_session", p.Session)
			if len(p.Alternatives) > 0 {
				text += i18n.Tf("status.recovery_alternatives", strings.Join(p.Alternatives, ", "))
			}
		} else if p.On == recovery.AttemptsExhausted && (!p.KnowsReportsMissed || p.ReportsMissed != recovery.MaxTries) {
			text = i18n.Tf("status.recovery_attempts_failed", p.Try)
		} else if key := recoveryFailureText[p.On]; key != "" {
			text = i18n.T(key)
		}
	}
	if text == "" {
		return ""
	}
	return text + i18n.T("status.recovery_held_suffix")
}

func readStatusRecovery(run runningstate.State) recovery.Record {
	var record recovery.Record
	dir, err := screenlog.DefaultDir()
	if err == nil {
		err = recoveryfile.Load(recoveryfile.Path(dir, run.Name().String()), &record)
	}
	if err != nil || record.Generation != run.Staffing().Ref() {
		return recovery.Record{}
	}
	return record
}

func withStatusRecovery(row status.Row, record recovery.Record, run runningstate.State) StatusRow {
	result := StatusRow{Row: row}
	if recovery.Ready(row.State) {
		return result
	}
	p := record.Members[row.Name]
	if text := recoveryPhaseText(p); text != "" {
		session := p.Session
		if session == "" {
			if attempt, ok := run.RexAttempt(row.Name); ok {
				session = staffing.ConversationRef(attempt.SessionID)
			}
		}
		result.Recovery = &MemberRecovery{Phase: string(p.Kind), Reason: string(p.On), SessionID: string(session)}
		result.recoveryText = text
	}
	return result
}

func (r *turnRecovery) logChanges(before recovery.Record, now time.Time) {
	if r.out == nil {
		return
	}
	for _, member := range slices.Sorted(maps.Keys(r.record.Members)) {
		old, current := before.Members[member], r.record.Members[member]
		if current.Kind == recovery.Settled && recoveryPhaseText(old) != "" {
			since := r.record.Since
			if since.IsZero() {
				since = old.Since
			}
			fmt.Fprint(r.out, i18n.Tf("turns.recovery_back", member, now.Sub(since).Round(time.Second).String()))
		} else if text := recoveryPhaseText(current); current.Kind != recovery.Restarting && text != "" &&
			text != recoveryPhaseText(old) {
			fmt.Fprint(r.out, i18n.Tf("turns.recovery_phase", member, text))
		}
	}
}
