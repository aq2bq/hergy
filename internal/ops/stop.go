package ops

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/launcher"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/words"
)

// StopInput describes execution, not presentation. A screen supplies its port
// and cancellation adapter; the CLI requires a managed pane. PlanOnly and Dry
// pass through the same resolution and leftover reading as execution.
type StopInput struct {
	Locks           *OperationLocks
	Env             Environment
	Target          StopTarget
	Layer           string
	Timeout         int
	SelfPane        domainname.PaneID
	RequirePane     bool
	ManagedPane     bool
	Dry             bool
	PlanOnly        bool
	Port            Port
	Now             func() time.Time
	Pause           func(time.Duration)
	PendingLaunches func(func(PendingLaunch))
	Observe         func(StopEvent)
}

// StopEvent lets a caller display a plan and launcher text before a pane closes.
// Failure is emitted before cleanup; no event writes to a process stream.
type StopEvent struct {
	Plan    *StopPlan
	Text    string
	Failure error
}

// StopPlan is the input's resolved provenance and names, shared by text, JSON
// and the screen's confirmation. Built is absent when closing needs no definition.
type StopPlan struct {
	Team         TeamIdentity
	Built        *Resolved
	Reason       error
	Stopped      bool
	Worker       *StoppedWorker
	Project      domainplace.Project
	Members      []domainname.Seen
	MemberLabels []string
	Workers      []domainname.Seen
	Owner        LeftoverOwner
}

// StoppedWorker identifies the single worker selected by down.
type StoppedWorker struct{ Team, Herdr domainname.Seen }

// StopClosed counts successful pane closes. The watcher is separate so each
// entry point can select the counts it presents without altering the API.
type StopClosed struct{ Members, Workers, Watchers int }

// StopResult carries display text from the lower-level launcher without writing
// to a process stream. OperationErr distinguishes an execution failure from a
// later cleanup failure, preserving the CLI's reporting and exit codes.
type StopResult struct {
	Plan         StopPlan
	Closed       StopClosed
	Output       string
	PluginNote   string
	ShowHeader   bool
	OperationErr error
	Started      bool
	Leftovers    Leftovers
	HasLeftovers bool
	Next         string
}

// StopTeam owns preconditions, execution and cleanup for every whole-team stop.
// Only success and name-release timeout end the run's turn records and cancel
// a pending screen launch. Other errors and cancellation retain them (d-aad0).
func StopTeam(ctx context.Context, in StopInput) (out StopResult, err error) {
	if in.Target.team.Team.String() == "" {
		return out, i18n.Errorf("error.no_running_teams")
	}
	if in.Target.worker != nil {
		return out, i18n.Errorf("error.unhandled_command")
	}
	out.Plan = teamStopPlan(in)
	plan := &out.Plan
	dirs := teamPaneDirs(in.Target.tabs, plan.Team.Team.Observation())
	if in.PlanOnly {
		out.Leftovers = readLeftovers(plan.Project, plan.Owner.Since, dirs)
		out.HasLeftovers = true
		out.ShowHeader = plan.Reason != nil
		if out.ShowHeader {
			stopEvent(in, StopEvent{Plan: plan})
		}
		return out, nil
	}
	// The old CLI printed a broken definition before the pane guard, and a
	// stopped-team plugin warning before it. Retain that output ordering.
	out.ShowHeader = plan.Reason != nil
	if out.ShowHeader {
		stopEvent(in, StopEvent{Plan: plan})
	}
	if plan.Stopped || plan.Reason != nil {
		out.PluginNote = pluginNoteFor(in.Target.team.State.Launch().Backend == runningstate.Rex())
		stopEvent(in, StopEvent{Text: out.PluginNote})
	}
	if !in.Dry && in.RequirePane && !managedStopPane(in) {
		return out, words.Errorf("runtime.managed-pane", i18n.English)
	}
	if !out.ShowHeader {
		out.ShowHeader = true
		stopEvent(in, StopEvent{Plan: plan})
	}
	if !plan.Stopped && plan.Reason == nil {
		out.PluginNote = pluginNoteFor(in.Target.team.State.Launch().Backend == runningstate.Rex())
		stopEvent(in, StopEvent{Text: out.PluginNote})
	}
	text := &stopText{observe: in.Observe}
	l, err := stopLauncher(ctx, in, plan, text)
	if err != nil {
		return out, err
	}
	self := stopSelf(in)
	var closeErr error
	switch {
	case plan.Stopped:
		_, closeErr = l.DownStopped(plan.Team.Team.Observation(), self, in.Dry)
	case plan.Built == nil:
		_, closeErr = l.DownByName(plan.Members, self, in.Dry)
	default:
		_, closeErr = l.Down(plan.Built.Starts, self, in.Dry)
	}
	out.Output, out.Closed = text.String(), closedOf(l.ClosedPanes())
	if in.Dry {
		if closeErr == nil {
			out.Leftovers = readLeftovers(plan.Project, plan.Owner.Since, dirs)
			out.HasLeftovers = true
		}
		return out, closeErr
	}
	closeErr = stopFailure(closeErr)
	out.Started, out.OperationErr = true, closeErr
	if ctx.Err() != nil {
		return out, context.Canceled
	}
	if closeErr != nil {
		stopEvent(in, StopEvent{Failure: closeErr})
	}
	if closeErr != nil {
		if _, timeout := errors.AsType[*launcher.TeamDownTimeout](closeErr); !timeout {
			return out, closeErr
		}
	}
	out.Leftovers = readLeftovers(plan.Project, plan.Owner.Since, dirs)
	out.HasLeftovers = true
	cleanupErr := finishStoppedRun(in.Target.team.State, plan.Team.Team.String())
	in.Locks.CancelTeam(plan.Team.Team.String())
	finishLaunchFor(plan.Team.Team.Observation(), in.PendingLaunches, in.Now)
	if cleanupErr != nil {
		return out, cleanupErr
	}
	out.Next = stopResumeCommand(plan, closeErr)
	return out, closeErr
}

func stopResumeCommand(plan *StopPlan, err error) string {
	if err != nil || plan.Team.Definition == "" {
		return ""
	}
	return resumeCommand(plan.Team.Definition, plan.Team.Team.String()) + " -C '" + strings.ReplaceAll(plan.Project.String(), "'", "'\\''") + "'"
}

func teamStopPlan(in StopInput) StopPlan {
	chosen := in.Target.team
	project := stopProject(chosen.Project, in.Env.ProjectRoot)
	plan := StopPlan{Team: TeamIdentity(chosen), Project: project, Stopped: in.Target.stopped,
		Workers: workerNamesOf(in.Target.tabs, chosen.Team.Observation()), Owner: teamLeftovers(project, chosen.Team.String())}
	plan.Built, plan.Reason = buildRunningIn(in.Env.Catalog(source.Disk{}), in.Env.ProjectRoot, chosen, in.Layer)
	plan.MemberLabels = stopMemberLabels(plan.Built, chosen, in.Target.tabs)
	if plan.Stopped {
		plan.Members = team.MemberPanes(in.Target.tabs, chosen.Team.Observation())
		plan.Reason = nil
		return plan
	}
	if plan.Reason != nil {
		plan.Members = team.MemberAgents(in.Target.tabs, chosen.Team.Observation())
		return plan
	}
	for _, start := range plan.Built.Starts {
		plan.Members = append(plan.Members, start.Name.Observation())
	}

	return plan
}

func stopMemberLabels(built *Resolved, run team.Running, tabs []team.Tab) []string {
	var labels []string
	name := run.Team.Observation()
	switch {
	case run.State.Launch().Backend == runningstate.Rex():
		for _, pane := range team.MemberPanes(tabs, name) {
			if pane.String() != name.Watcher().String() {
				labels = append(labels, domainname.ShortIn(pane, name).String())
			}
		}
	case built != nil:
		for _, start := range built.Starts {
			labels = append(labels, start.Short.String())
		}
	default:
		for _, member := range team.MemberAgents(tabs, name) {
			labels = append(labels, member.String())
		}
	}
	return labels
}

func stopLauncher(ctx context.Context, in StopInput, plan *StopPlan, text io.Writer) (*launcher.Launcher, error) {
	r := plan.Built
	if r == nil {
		r = &Resolved{Team: ResolvedTeam{Name: plan.Team.Team}}
	}
	state := in.Target.team.State
	var l *launcher.Launcher
	if state.Launch().Backend == runningstate.Rex() {
		bound, err := terminalForRun(ctx, state, in.Port)
		if err != nil {
			return nil, err
		}
		l = launcher.On(r.Starts, plan.Team.Team.Observation(), plan.Project, bound.Driver(), in.Timeout, text)
	} else {
		l = newLauncherWithPort(r, in.Timeout, text, stopPort{Port: portOrDefault(in.Port), ctx: ctx})
	}
	l.WithContext(ctx).WithWaitClock(in.Now, stopPause(ctx, in.Pause))
	if !in.Dry && state.Generation().String() != "" {
		l.WithSessions(sessionRecorder(func() sessionlog.Run {
			return sessionlog.Run{Team: state.Name(), Generation: state.Generation(), Project: state.Launch().Project}
		}, in.Now, func(text string) { stopEvent(in, StopEvent{Text: text}) }))
	}
	return l, nil
}

// StopWorker closes one worker and lists its leftovers; it never clears the
// team's turn or cancels the team's pending launch.
func StopWorker(ctx context.Context, in StopInput) (out StopResult, err error) {
	worker := in.Target.worker
	if worker == nil {
		return out, i18n.Errorf("error.unhandled_command")
	}
	project := stopProject(in.Target.team.Project, in.Env.ProjectRoot)
	out.Plan = StopPlan{Team: TeamIdentity{Team: domainname.TeamFromObservation(worker.Team)},
		Project: project, Worker: &StoppedWorker{Team: worker.Team, Herdr: worker.Herdr},
		Workers: []domainname.Seen{worker.Herdr}, Owner: workerLeftovers(project, worker.Team.String(), worker.Herdr.String())}
	dirs := workerPaneDirs(in.Target.tabs, worker.Label)
	if in.PlanOnly {
		out.Leftovers = readLeftovers(project, out.Plan.Owner.Since, dirs)
		out.HasLeftovers = true
		return out, nil
	}
	out.ShowHeader = true
	stopEvent(in, StopEvent{Plan: &out.Plan})
	out.PluginNote = pluginNoteFor(in.Target.team.State.Launch().Backend == runningstate.Rex())
	stopEvent(in, StopEvent{Text: out.PluginNote})
	if !in.Dry && in.RequirePane && !managedStopPane(in) {
		return out, words.Errorf("runtime.managed-pane", i18n.English)
	}
	text := &stopText{observe: in.Observe}
	l, err := stopLauncher(ctx, in, &out.Plan, text)
	if err != nil {
		return out, err
	}
	_, err = l.DownWorker(worker.Label, stopSelf(in), in.Dry)
	out.Output, out.Closed = text.String(), closedOf(l.ClosedPanes())
	out.Started = !in.Dry
	if !in.Dry {
		out.OperationErr = err
	}
	if ctx.Err() != nil {
		return out, context.Canceled
	}
	if err != nil && !in.Dry {
		stopEvent(in, StopEvent{Failure: err})
	}
	if err == nil && !in.Dry {
		store, stateErr := runningstate.Open()
		if stateErr == nil {
			name, nameErr := domainname.ParseTeamName(worker.Team.String())
			if nameErr == nil {
				stateErr = store.RemoveWorker(name, in.Target.team.State.Generation(), worker.Herdr.String())
				if stateErr == nil {
					stateErr = errors.Join(forgetStoppedWorker(in, worker), forgetStoppedRex(in.Target.team.State, worker.Herdr.String()))
				}
			}
		}
		if stateErr != nil {
			return out, stateErr
		}
	}
	if err == nil {
		out.Leftovers = readLeftovers(project, out.Plan.Owner.Since, dirs)
		out.HasLeftovers = true
	}
	return out, err
}

func clearTurn(teamName string) error {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return err
	}
	return turns.Clear(dir, teamName)
}

func closedOf(panes []launcher.ClosedPane) StopClosed {
	var count StopClosed
	for _, pane := range panes {
		switch {
		case pane.Watcher:
			count.Watchers++
		case pane.Worker:
			count.Workers++
		default:
			count.Members++
		}
	}
	return count
}

// stopProject uses the run's project whenever known. Only an unrecorded run
// falls back to the caller's project (stage C decision 2).
func stopProject(teamProject, callerProject domainplace.Project) domainplace.Project {
	if teamProject.IsZero() {
		return callerProject
	}
	return teamProject
}

func stopEvent(in StopInput, event StopEvent) {
	if in.Observe != nil {
		in.Observe(event)
	}
}

type stopText struct {
	bytes.Buffer
	observe func(StopEvent)
}

func (w *stopText) Write(text []byte) (int, error) {
	if w.observe != nil {
		w.observe(StopEvent{Text: string(text)})
	}
	return w.Buffer.Write(text)
}

func (w *stopText) WriteString(text string) (int, error) { return w.Write([]byte(text)) }

func stopSelf(in StopInput) domainname.PaneID {
	if in.Target.team.State.Launch().Backend == runningstate.Rex() {
		return currentRexPane()
	}
	return in.SelfPane
}
func managedStopPane(in StopInput) bool {
	return managedCaller(in.ManagedPane, in.SelfPane)
}
func finishStoppedRun(state runningstate.State, teamName string) error {
	store, err := runningstate.Open()
	if err != nil {
		return err
	}
	if state.Generation().String() == "" {
		team, err := domainname.ParseTeamName(teamName)
		if err != nil {
			return clearTurn(teamName)
		}
		return store.IfUnregistered(team, func() error { return clearTurn(teamName) })
	}
	return store.Finish(state.Name(), state.Generation(), func() error {
		return errors.Join(clearTurn(teamName), forgetStoppedRex(state, ""))
	})
}
