package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/staffing/worktree"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/staffing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"

	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/words"
)

// DownInput describes execution, not presentation. A screen supplies its port
// and cancellation adapter; the CLI requires a managed pane. PlanOnly and Dry
// pass through the same resolution and leftover reading as execution.
type DownInput struct {
	Locks              *staffing.OperationLocks
	Env                environment.Env
	Target             DownTarget
	Layer              string
	Timeout            int
	SelfPane           domainname.PaneID
	RequirePane        bool
	Dry                bool
	PlanOnly           bool
	Now                func() time.Time
	Pause              func(time.Duration)
	CancelPendingStart func(team string, now func() time.Time)
	Observe            func(DownEvent)
}

// DownEvent lets a caller display a plan and launcher text before a pane closes.
// Failure is emitted before cleanup; no event writes to a process stream.
type DownEvent struct {
	Plan    *DownPlan
	Text    string
	Failure error
}

// DownPlan is the input's resolved provenance and names, shared by text, JSON
// and the screen's confirmation. Built is absent when closing needs no definition.
type DownPlan struct {
	Team         staffingrex.Running
	Built        *Resolved
	Reason       error
	Stopped      bool
	Worker       *DownedWorker
	Project      domainplace.Project
	Members      []domainname.Seen
	MemberLabels []string
	Workers      []domainname.Seen
	Owner        worktree.LeftoverOwner
}

// DownedWorker identifies the single worker selected by down.
type DownedWorker struct{ Team, Agent domainname.Seen }

// DownClosed counts successful pane closes. The watcher is separate so each
// entry point can select the counts it presents without altering the API.
type DownClosed struct{ Members, Workers, Watchers int }

// DownResult carries display text from the lower-level launcher without writing
// to a process stream. OperationErr distinguishes an execution failure from a
// later cleanup failure, preserving the CLI's reporting and exit codes.
type DownResult struct {
	Plan         DownPlan
	Closed       DownClosed
	Output       string
	PluginNote   string
	ShowHeader   bool
	OperationErr error
	Started      bool
	Leftovers    worktree.Leftovers
	HasLeftovers bool
	Next         string
}

// DownTeam owns preconditions, execution and cleanup for every whole-team stop.
// Only success and name-release timeout end the run's turn records and cancel
// a pending screen launch. Other errors and cancellation retain them (d-aad0).
func DownTeam(ctx context.Context, in DownInput) (out DownResult, err error) {
	if in.Target.team.Team.String() == "" {
		return out, i18n.Errorf("error.no_running_teams")
	}
	if in.Target.worker != nil {
		return out, i18n.Errorf("error.unhandled_command")
	}
	out.Plan = teamDownPlan(in)
	plan := &out.Plan
	dirs := staffingrex.TeamPaneDirs(in.Target.tabs, plan.Team.Team.Observation())
	if in.PlanOnly {
		out.Leftovers = worktree.GitLeftovers(plan.Project, plan.Owner.Since, dirs)
		out.HasLeftovers = true
		out.ShowHeader = plan.Reason != nil
		if out.ShowHeader {
			downEvent(in, DownEvent{Plan: plan})
		}
		return out, nil
	}
	// The old CLI printed a broken definition before the pane guard, and a
	// stopped-team plugin warning before it. Retain that output ordering.
	out.ShowHeader = plan.Reason != nil
	if out.ShowHeader {
		downEvent(in, DownEvent{Plan: plan})
	}
	if plan.Stopped || plan.Reason != nil {
		out.PluginNote = pluginNote()
		downEvent(in, DownEvent{Text: out.PluginNote})
	}
	if !in.Dry && in.RequirePane && CurrentPane() == "" {
		return out, words.Errorf("runtime.managed-pane", i18n.English)
	}
	if !out.ShowHeader {
		out.ShowHeader = true
		downEvent(in, DownEvent{Plan: plan})
	}
	if !plan.Stopped && plan.Reason == nil {
		out.PluginNote = pluginNote()
		downEvent(in, DownEvent{Text: out.PluginNote})
	}
	text := &downText{observe: in.Observe}
	l, err := downLauncher(ctx, in, plan, text)
	if err != nil {
		return out, err
	}
	self := in.SelfPane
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
			out.Leftovers = worktree.GitLeftovers(plan.Project, plan.Owner.Since, dirs)
			out.HasLeftovers = true
		}
		return out, closeErr
	}
	return completeTeamDown(ctx, in, out, closeErr, dirs)
}

func completeTeamDown(ctx context.Context, in DownInput, out DownResult, closeErr error, dirs []domainplace.Seen) (DownResult, error) {
	plan := &out.Plan
	out.Started, out.OperationErr = true, closeErr
	if ctx.Err() != nil {
		return out, context.Canceled
	}
	if closeErr != nil {
		downEvent(in, DownEvent{Failure: closeErr})
		if _, timeout := errors.AsType[*launcher.TeamDownTimeout](closeErr); !timeout {
			return out, closeErr
		}
	}
	out.Leftovers = worktree.GitLeftovers(plan.Project, plan.Owner.Since, dirs)
	out.HasLeftovers = true
	cleanupErr := finishDownRun(in.Target.team.State.Staffing(), plan.Team.Team.String())
	in.Locks.CancelTeam(plan.Team.Team.String())
	if in.CancelPendingStart != nil {
		in.CancelPendingStart(plan.Team.Team.String(), in.Now)
	}
	if cleanupErr != nil {
		return out, cleanupErr
	}
	out.Next = downResumeCommand(plan, closeErr)
	return out, closeErr
}

func downResumeCommand(plan *DownPlan, err error) string {
	if err != nil || plan.Team.Definition == "" {
		return ""
	}
	return resumeCommand(plan.Team.Definition, plan.Team.Team.String()) + " -C '" + strings.ReplaceAll(plan.Project.String(), "'", "'\\''") + "'"
}

func teamDownPlan(in DownInput) DownPlan {
	chosen := in.Target.team
	project := stopProject(chosen.Project, in.Env.ProjectRoot)
	plan := DownPlan{Team: chosen, Project: project, Stopped: in.Target.stopped,
		Workers: staffingrex.WorkerNames(in.Target.tabs, chosen.Team.Observation()), Owner: worktree.TeamOwner(project, chosen.Team.String())}
	plan.Built, plan.Reason = buildRunningIn(in.Env.Catalog(source.Disk{}), in.Env.ProjectRoot, chosen, in.Layer)
	plan.MemberLabels = stopMemberLabels(chosen, in.Target.tabs, plan.Built)
	if plan.Stopped {
		plan.Members = staffingrex.MemberPanes(in.Target.tabs, chosen.Team.Observation())
		plan.Reason = nil
		return plan
	}
	if plan.Reason != nil {
		plan.Members = staffingrex.MemberAgents(in.Target.tabs, chosen.Team.Observation())
		return plan
	}
	for _, start := range plan.Built.Starts {
		plan.Members = append(plan.Members, start.Name.Observation())
	}

	return plan
}

func stopMemberLabels(run staffingrex.Running, tabs []staffingrex.TeamTab, built *Resolved) []string {
	name := run.Team.Observation()
	remaining := map[string]bool{}
	for _, pane := range staffingrex.MemberPanes(tabs, name) {
		if pane.String() != name.Watcher().String() {
			remaining[domainname.ShortIn(pane, name).String()] = true
		}
	}
	var labels []string
	if built != nil {
		for _, member := range built.Starts {
			short := member.Short.String()
			if remaining[short] {
				labels = append(labels, short)
				delete(remaining, short)
			}
		}
	}
	return append(labels, slices.Sorted(maps.Keys(remaining))...)
}

func downLauncher(ctx context.Context, in DownInput, plan *DownPlan, text io.Writer) (*launcher.Launcher, error) {
	r := plan.Built
	if r == nil {
		r = &Resolved{Team: ResolvedTeam{Name: plan.Team.Team}}
	}
	state := in.Target.team.State
	bound, err := rexdriver.OpenLaunch(ctx, state.Staffing())
	if err != nil {
		return nil, err
	}
	l := launcher.On(r.Starts, plan.Team.Team.Observation(), plan.Project, bound, in.Timeout, text)
	l.WithContext(ctx).WithDownClock(in.Now, in.Pause)
	if !in.Dry && state.Generation().String() != "" {
		l.WithSessions(sessionRecorder(func() sessionlog.Run {
			return sessionlog.Run{Team: state.Name(), Generation: state.Generation(), Project: state.Launch().Project}
		}, in.Now, func(text string) { downEvent(in, DownEvent{Text: text}) }))
	}
	return l, nil
}

// DownWorker closes one worker and lists its leftovers; it never clears the
// team's turn or cancels the team's pending launch.
func DownWorker(ctx context.Context, in DownInput) (out DownResult, err error) {
	worker := in.Target.worker
	if worker == nil {
		return out, i18n.Errorf("error.unhandled_command")
	}
	project := stopProject(in.Target.team.Project, in.Env.ProjectRoot)
	out.Plan = DownPlan{Team: staffingrex.Running{Team: domainname.TeamFromObservation(worker.Team)},
		Project: project, Worker: &DownedWorker{Team: worker.Team, Agent: worker.Agent},
		Workers: []domainname.Seen{worker.Agent}, Owner: worktree.WorkerOwner(project, worker.Team.String(), worker.Agent.String())}
	dirs := staffingrex.WorkerPaneDirs(in.Target.tabs, worker.Label)
	if in.PlanOnly {
		out.Leftovers = worktree.GitLeftovers(project, out.Plan.Owner.Since, dirs)
		out.HasLeftovers = true
		return out, nil
	}
	out.ShowHeader = true
	downEvent(in, DownEvent{Plan: &out.Plan})
	out.PluginNote = pluginNote()
	downEvent(in, DownEvent{Text: out.PluginNote})
	if !in.Dry && in.RequirePane && CurrentPane() == "" {
		return out, words.Errorf("runtime.managed-pane", i18n.English)
	}
	text := &downText{observe: in.Observe}
	l, err := downLauncher(ctx, in, &out.Plan, text)
	if err != nil {
		return out, err
	}
	if worker.Plan.Valid() {
		if err := confirmWorkerDown(in.Target.team.State.Name(), worker.Plan); err != nil {
			return out, err
		}
		_, err = l.DownWorkerPlanned(worker.Label, in.SelfPane, in.Dry, worker.Plan)
	} else {
		_, err = l.DownWorker(worker.Label, in.SelfPane, in.Dry)
	}
	out.Output, out.Closed = text.String(), closedOf(l.ClosedPanes())
	out.Started = !in.Dry
	if !in.Dry {
		out.OperationErr = err
	}
	if ctx.Err() != nil {
		return out, context.Canceled
	}
	if err != nil && !in.Dry {
		downEvent(in, DownEvent{Failure: err})
	}
	if err == nil && !in.Dry {
		store, stateErr := staffingfile.Open()
		if stateErr == nil {
			name, nameErr := domainname.ParseTeamName(worker.Team.String())
			if nameErr == nil {
				if worker.Plan.Valid() {
					stateErr = store.FinishWorkerDown(name, in.Target.team.State.Generation(), worker.Plan)
				} else {
					stateErr = store.RemoveWorker(name, in.Target.team.State.Generation(), worker.Agent.String())
				}
				if stateErr == nil {
					stateErr = errors.Join(forgetDownWorker(in, worker), staffingrex.ForgetDown(in.Target.team.State.Staffing(), worker.Agent.String()))
				}
			}
		}
		if stateErr != nil {
			return out, stateErr
		}
	}
	if err == nil {
		out.Leftovers = worktree.GitLeftovers(project, out.Plan.Owner.Since, dirs)
		out.HasLeftovers = true
	}
	return out, err
}

func confirmWorkerDown(team domainname.TeamName, plan staffing.Down) error {
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	current, exists, err := store.ReadLaunch(team)
	if err != nil {
		return err
	}
	if !exists || !current.OwnsWorkerDown(plan) {
		return staffingfile.ErrRunChanged
	}
	return nil
}

func clearTurn(teamName string) error {
	dir, err := statefile.DefaultDir()
	if err != nil {
		return err
	}
	return errors.Join(turnfile.Clear(dir, teamName), recoveryfile.Clear(dir, teamName))
}

func closedOf(panes []launcher.ClosedPane) DownClosed {
	var count DownClosed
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

func downEvent(in DownInput, event DownEvent) {
	if in.Observe != nil {
		in.Observe(event)
	}
}

type downText struct {
	bytes.Buffer
	observe func(DownEvent)
}

func (w *downText) Write(text []byte) (int, error) {
	if w.observe != nil {
		w.observe(DownEvent{Text: string(text)})
	}
	return w.Buffer.Write(text)
}

func (w *downText) WriteString(text string) (int, error) { return w.Write([]byte(text)) }

func finishDownRun(launch *staffing.Launch, teamName string) error {
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	if launch == nil || launch.Ref() == "" {
		team, err := domainname.ParseTeamName(teamName)
		if err != nil {
			return clearTurn(teamName)
		}
		return store.IfUnregistered(team, func() error { return clearTurn(teamName) })
	}
	return store.Finish(launch.Name(), launch.Ref(), func() error {
		return errors.Join(clearTurn(teamName), staffingrex.ForgetDown(launch, ""))
	})
}
