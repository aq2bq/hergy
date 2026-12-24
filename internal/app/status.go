package app

import (
	"context"
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/display"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"

	"github.com/aq2bq/hergy/internal/display/status"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

// StatusRow is one member or worker observed by the status operation.
type StatusRow struct {
	status.Row
	Recovery     *MemberRecovery
	recoveryText string
}

// MemberRecovery is the machine-readable recovery observation for a status row.
type MemberRecovery struct {
	Phase     string `json:"phase"`
	Reason    string `json:"reason,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

// Text returns the shared status wording for this read row.
func (r StatusRow) Text() string {
	if r.recoveryText != "" {
		if r.Worker {
			return r.recoveryText + i18n.T("status.worker_suffix")
		}
		return r.recoveryText
	}
	return r.Row.Text()
}

// TeamStatus contains every value a CLI or DTO needs to display one team.
type TeamStatus struct {
	Team              RunningTeam
	Rows              []StatusRow
	Members, Workers  int
	Judgement         string
	Turn              []display.Field
	NoWatcher         string
	Watching          bool
	RexResumeWarnings []display.RexResumeWarning
}

// StatusInput gives status the same unresolved team selection and an injectable clock.
type StatusInput struct {
	MemberInput
	Now func() time.Time
}

// Status reads live teams, rows and turn state and updates screen observations.
func Status(ctx context.Context, in StatusInput) ([]TeamStatus, error) {
	reader, err := openRex(ctx)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	read := observeSession(ctx, reader, in.Team.String())
	if read.Err != nil {
		return nil, read.Err
	}
	var assessment recoveryrex.ResumeAssessment
	if len(read.Runs) > 0 {
		assessment = readRexResumeAssessment(ctx)
	}
	if in.Team.String() != "" {
		r, err := resolveObservedMember(in.MemberInput, read)
		if err != nil {
			if len(read.Runs) > 0 {
				return nil, errors.New(err.Error() + "\n" + i18n.Tf("status.can_down", in.Team.String()))
			}
			return nil, err
		}
		state := read.ByTeam[r.Team.Name.String()].state
		one := RunningTeam{Name: r.Team.Name.Observation(), Definition: r.Team.Definition.Name.String(), Project: in.Env.ProjectRoot, Built: r, state: state}
		result, err := statusTeam(ctx, in, one, read.forRun(state), reader, assessment)
		if err != nil {
			return nil, err
		}
		return []TeamStatus{result}, nil
	}
	running := readRunningTeams(in.Env, read)
	out := make([]TeamStatus, 0, len(running))
	var unavailable []error
	for _, one := range running {
		result, err := statusTeam(ctx, in, one, read.forRun(one.state), reader, assessment)
		if err != nil {
			unavailable = append(unavailable, err)
			continue
		}
		out = append(out, result)
	}
	if len(out) == 0 {
		return out, errors.Join(unavailable...)
	}
	return out, nil
}

func statusTeam(ctx context.Context, in StatusInput, one RunningTeam, read session, reader *rexdriver.RexReader, assessment recoveryrex.ResumeAssessment) (TeamStatus, error) {
	out := TeamStatus{Team: one, Watching: read.watching}
	if one.Built == nil {
		return out, nil
	}
	if read.Err != nil {
		return out, read.Err
	}
	tabs := make([]rexadapter.Tab, 0, len(read.Tabs))
	for _, tab := range read.Tabs {
		tabs = append(tabs, rexadapter.Tab{Label: tab.Label, ID: tab.ID, WorkspaceID: tab.WorkspaceID})
	}
	observed := rexadapter.ObserveStatusRows(one.Name, one.Built.Starts, read.Agents, tabs)
	rows := status.FromObservedRows(observed, func(member domainname.Seen) (string, error) {
		return reader.Screen(ctx, read.targets[member.String()])
	})
	status.ObserveScreens(rows, in.Now)
	record := readStatusRecovery(read.state)
	presence := statusPresence(ctx, reader, read.state.Launch().Workspace.ID)
	for _, row := range rows {
		out.Rows = append(out.Rows, withStatusRecovery(row, record, read.state, presence))
	}
	out.Members, out.Workers = status.Counts(rows)
	out.RexResumeWarnings = runningRexResume(ctx, assessment, read, reader)
	turn, watching := readTeamTurn(one.Name, read.watching)
	input := activity.Input{Team: one.Name, Turn: turn, Watching: watching, Now: operationTime(in.Now)}
	for _, row := range rows {
		if row.Live {
			input.Agents = append(input.Agents, activity.Agent{Agent: domainname.Observe(row.Name), Status: row.State})
		}
	}
	out.Judgement = activity.Of(input).State.Text()
	if in.Team.String() != "" {
		out.Turn, out.NoWatcher = display.StatusTurn(one.Name, turn, watching)
	}
	return out, nil
}
