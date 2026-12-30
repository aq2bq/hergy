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
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
)

// InstanceStatus contains every value a CLI or DTO needs to display one team instance.
type InstanceStatus struct {
	Instance          RunningInstance
	Rows              []status.Row
	Undelivered       []status.Undelivered
	Members, Workers  int
	Judgement         string
	Turn              []display.Field
	NoWatcher         string
	Watching          bool
	MoveHint          string
	PromptRetries     []string
	RexResumeWarnings []display.RexResumeWarning
	Relations         []staffing.Counterpart
}

// StatusInput gives status the same unresolved team instance selection and an injectable clock.
type StatusInput struct {
	MemberInput
	Now func() time.Time
}

// Status reads live team instances, rows and turn state and updates screen observations.
func Status(ctx context.Context, in StatusInput) ([]InstanceStatus, error) {
	store, err := staffingfile.Open()
	if err != nil {
		return nil, err
	}
	reader, err := rexdriver.OpenRex(ctx, store)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	read := observeLocatedSession(ctx, reader, in.Instance.String(), true)
	if read.Err != nil {
		return nil, read.Err
	}
	relations, err := store.Relations()
	if err != nil {
		warning(in.Observe, relationWarning(err))
	}
	var assessment recoveryrex.ResumeAssessment
	if len(read.Runs) > 0 {
		assessment = readRexResumeAssessment(ctx)
	}
	if in.Instance.String() != "" {
		r, err := resolveObservedMember(in.MemberInput, read)
		if err != nil {
			if len(read.Runs) > 0 {
				return nil, errors.New(err.Error() + "\n" + i18n.Tf("status.can_down", in.Instance.String()))
			}
			return nil, err
		}
		state := read.ByInstance[r.Instance.Name.String()].state
		one := RunningInstance{Name: r.Instance.Name.Observation(), Template: r.Instance.Template.Name.String(), Project: r.Project, Built: r, state: state}
		result, err := statusInstance(ctx, in, one, read.forRun(state), reader, assessment, relations)
		if err != nil {
			return nil, err
		}
		return []InstanceStatus{result}, nil
	}
	running := readRunningInstances(in.Env, read)
	out := make([]InstanceStatus, 0, len(running))
	var unavailable []error
	for _, one := range running {
		result, err := statusInstance(ctx, in, one, read.forRun(one.state), reader, assessment, relations)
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

func statusInstance(ctx context.Context, in StatusInput, one RunningInstance, read session, reader *rexdriver.RexReader, assessment recoveryrex.ResumeAssessment, relations staffing.Relations) (InstanceStatus, error) {
	out := InstanceStatus{Instance: one, Watching: read.watching, Relations: relations.Of(one.state.Run())}
	now := operationTime(in.Now)
	launch := read.state.Staffing()
	var turn *turntaking.DisplayReading
	if launch != nil {
		turn, out.Undelivered = readStatusTurns(launch, read.watching, now, in.Observe)
	}
	if one.Built == nil {
		return out, nil
	}
	if read.Err != nil {
		return out, read.Err
	}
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
	roster.Turn, roster.Watching = turn, read.watching
	reading := roster.Read(now)
	out.Rows = status.Rows(reading)
	retries := launch.BootstrapRetries()
	for _, row := range out.Rows {
		if row.Live && slices.Contains(retries, row.Name) {
			command := i18n.Tf("effect.handover.reprompt_member", row.Name, one.Name.String())
			out.PromptRetries = append(out.PromptRetries, i18n.Tf("status.bootstrap_retry", row.Name, command))
		}
	}
	out.Members, out.Workers, out.MoveHint = reading.Members, reading.Workers, status.MoveHint(reading)
	out.Judgement = activity.JudgementText(reading.Activity)
	if in.Instance.String() != "" {
		out.Turn, out.NoWatcher = display.StatusTurn(one.Name, turn, read.watching)
	}
	return out, nil
}
