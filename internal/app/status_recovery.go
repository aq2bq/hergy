package app

import (
	"context"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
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

func withStatusRecovery(row status.Row, record recovery.Record, run staffingfile.Reading, presence func(staffing.AgentRef) recovery.Presence) StatusRow {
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
		var disposition recovery.RecipientDisposition
		if launch := run.Staffing(); launch != nil {
			if agent, ok := launch.Agent(row.Name); ok {
				disposition = record.RecipientDisposition(record.Instance, agent.Ref, func() recovery.Presence {
					if presence == nil {
						return recovery.Unavailable
					}
					return presence(agent.Ref)
				})
			}
		}
		result.recoveryText = display.RecoveryPhaseText(p, disposition)
	}
	return result
}

// statusPresence reuses the process observation tracked by the status reader.
func statusPresence(ctx context.Context, reader *rexdriver.RexReader, workspace string) func(staffing.AgentRef) recovery.Presence {
	return func(agent staffing.AgentRef) recovery.Presence {
		var presence recovery.Presence
		_ = reader.ObservePanes(ctx, func(source staffingrex.PaneObservations) error {
			if process, ok := source.CachedProcess(workspace, agent); ok {
				presence = recoveryrex.Presence(process)
			}
			return nil
		})
		return presence
	}
}
