package app

import (
	"context"

	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func readStatusRecovery(run staffingfile.Reading) recovery.Record {
	dir, err := statefile.DefaultDir()
	if err != nil {
		return recovery.Record{}
	}
	return recoveryfile.LoadForLaunch(recoveryfile.Path(dir, run.Name().String()), run.Staffing().Ref())
}

func statusRecovery(member, report string, record recovery.Record, run staffingfile.Reading, presence func(staffing.AgentRef) recovery.Presence) *turntaking.StatusRecovery {
	readiness := recoveryrex.ReadinessReport(rexclient.ParseStatus(report))
	phase, ok := record.StatusFor(member, readiness)
	if !ok {
		return nil
	}
	attempt, _ := run.RexAttempt(member)
	result := &turntaking.StatusRecovery{Phase: phase, Conversation: phase.StatusConversation(staffing.ConversationRef(attempt.SessionID))}
	if launch := run.Staffing(); launch != nil {
		if agent, ok := launch.Agent(member); ok {
			result.Disposition = record.RecipientDisposition(record.Instance, agent.Ref, func() recovery.Presence {
				if presence == nil {
					return recovery.Unavailable
				}
				return presence(agent.Ref)
			})
		}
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
