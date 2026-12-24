package app

import (
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
)

func readStatusRecovery(run staffingfile.Reading) recovery.Record {
	dir, err := statefile.DefaultDir()
	if err != nil {
		return recovery.Record{}
	}
	return recoveryfile.LoadForLaunch(recoveryfile.Path(dir, run.Name().String()), run.Staffing().Ref())
}

func withStatusRecovery(row status.Row, record recovery.Record, run staffingfile.Reading) StatusRow {
	result := StatusRow{Row: row}
	readiness := recoveryrex.ReadinessReport(rexclient.ParseStatus(row.State))
	if p, ok := record.StatusFor(row.Name, readiness); ok {
		session := p.Conversation
		if session == "" {
			if attempt, ok := run.RexAttempt(row.Name); ok {
				session = staffing.ConversationRef(attempt.SessionID)
			}
		}
		result.Recovery = &MemberRecovery{Phase: display.RecoveryPhaseValue(p.Kind), Reason: display.RecoveryReasonValue(p.On), SessionID: string(session)}
		result.recoveryText = display.RecoveryPhaseText(p)
	}
	return result
}
