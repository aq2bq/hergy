package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"

	"github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
)

// TeamStatus contains every value a CLI or DTO needs to display one team.
type TeamStatus struct {
	Team              RunningTeam
	Rows              []status.Row
	Members, Workers  int
	Judgement         string
	Turn              []display.Field
	NoWatcher         string
	Watching          bool
	MoveHint          string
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
	read := observeLocatedSession(ctx, reader, in.Team.String(), true)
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
	launch := read.state.Staffing()
	agents := slices.Clone(read.Agents)
	moved := make(map[staffing.PaneRef]rexdriver.LocatedAgentReading)
	for _, invocation := range launch.Invocations() {
		location, movedPane := read.movedPane(invocation.Label)
		if !movedPane {
			continue
		}
		agent, err := reader.ReadLocatedAgent(ctx, invocation, location)
		if err != nil {
			return out, err
		}
		moved[invocation.Pane] = agent
		if agent.Agent.PaneID != "" {
			agents = append(agents, agent.Agent)
		}
	}
	observed := rexadapter.ObserveStatusRows(launch, one.Built.Starts, agents)
	roster := turntaking.StatusRoster{Members: make([]turntaking.StatusObservation, len(observed))}
	for i, row := range observed {
		roster.Members[i] = turntaking.StatusObservation{Member: row.StatusMember, Report: row.Agent.Status,
			Readiness: turnrex.ReadinessOf(row.Agent.RexStatus())}
	}
	observeStatusScreens(roster, func(member string) (string, error) {
		return reader.Screen(ctx, read.targets[member])
	}, in.Now)
	record := readStatusRecovery(read.state)
	localPresence := statusPresence(ctx, reader, read.state.Launch().Workspace.ID)
	for i := range roster.Members {
		row := &roster.Members[i]
		row.Recovery = statusRecovery(row.Member.Name, row.Report, record, read.state, func(ref staffing.AgentRef) recovery.Presence {
			if agent, ok := moved[ref.Pane]; ok {
				return recoveryrex.Presence(agent.Process)
			}
			return localPresence(ref)
		})
		if location, ok := read.movedPane(row.Member.Name); ok {
			space := read.workspace(location.Session.String())
			row.Session = &turntaking.StatusSession{ID: space.ID, Label: space.Label, Window: location.Window.String(), ReturnTo: read.state.Launch().Workspace.ID}
		}
	}
	out.RexResumeWarnings = runningRexResume(ctx, assessment, read, reader)
	turn, watching := readTeamTurn(one.Name, read.watching)
	roster.Turn, roster.Watching = turn, watching
	reading := roster.Read(operationTime(in.Now))
	out.Rows = status.Rows(reading)
	out.Members, out.Workers, out.MoveHint = reading.Members, reading.Workers, status.MoveHint(reading)
	out.Judgement = activity.TeamText(reading.Activity)
	if in.Team.String() != "" {
		out.Turn, out.NoWatcher = display.StatusTurn(one.Name, turn, watching)
	}
	return out, nil
}
