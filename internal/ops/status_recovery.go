package ops

import (
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/ops/internal/status"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/screenlog"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func readStatusRecovery(run staffingfile.Reading) recovery.Record {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return recovery.Record{}
	}
	return recoveryfile.LoadForLaunch(recoveryfile.Path(dir, run.Name().String()), run.Staffing().Ref())
}

func withStatusRecovery(row status.Row, record recovery.Record, run staffingfile.Reading) StatusRow {
	result := StatusRow{Row: row}
	if p, ok := record.StatusFor(row.Name, row.State); ok {
		session := p.Session
		if session == "" {
			if attempt, ok := run.RexAttempt(row.Name); ok {
				session = staffing.ConversationRef(attempt.SessionID)
			}
		}
		result.Recovery = &MemberRecovery{Phase: string(p.Kind), Reason: string(p.On), SessionID: string(session)}
		result.recoveryText = display.RecoveryPhaseText(p)
	}
	return result
}
