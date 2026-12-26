package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/display"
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

// DownEvent lets a caller display a plan and reports before a pane closes.
// Failure is emitted before cleanup; no event writes to a process stream.
type DownEvent struct {
	Plan    *DownPlan
	Text    string
	Warning string
	Failure error
}

// DownPlan is the input's resolved provenance and names, shared by text, JSON
// and the screen's confirmation. Built is absent when closing needs no template.
type DownPlan struct {
	Instance     staffingrex.Running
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
type DownedWorker struct{ Instance, Agent domainname.Seen }

// DownResult carries the counts and rendered report. OperationErr distinguishes an execution failure from a
// later cleanup failure, preserving the CLI's reporting and exit codes.
type DownResult struct {
	Plan         DownPlan
	Closed       staffing.DownCounts
	Output       string
	PluginNote   string
	ShowHeader   bool
	OperationErr error
	Started      bool
	Leftovers    worktree.Leftovers
	HasLeftovers bool
	Children     []string
	Next         string
}

// DownInstance owns preconditions, execution and cleanup for every whole-team instance stop.
// The run ends only after its registered panes have disappeared from Rex.
func DownInstance(ctx context.Context, in DownInput) (out DownResult, err error) {
	if in.Target.team.Instance.String() == "" {
		return out, i18n.Errorf("error.no_running_teams")
	}
	if in.Target.worker != nil {
		return out, i18n.Errorf("error.unhandled_command")
	}
	out.Plan = teamDownPlan(in)
	plan := &out.Plan
	dirs := staffingrex.InstancePaneDirs(in.Target.tabs, plan.Instance.Instance.Observation())
	if in.PlanOnly {
		out.Leftovers = worktree.GitLeftovers(plan.Project, plan.Owner.Since, dirs)
		out.HasLeftovers = true
		out.ShowHeader = plan.Reason != nil
		if out.ShowHeader {
			downEvent(in, DownEvent{Plan: plan})
		}
		return out, nil
	}
	// The old CLI printed a broken template before the pane guard, and a
	// stopped-team instance plugin warning before it. Retain that output ordering.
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
	text := &downText{input: in}
	l, err := downLauncher(ctx, in, plan, text.report)
	if err != nil {
		return out, err
	}
	var order launcher.DownReportOrder
	if !plan.Stopped {
		order = launcher.DownReportOrder{Members: plan.Members, RosterFirst: true}
	}
	execution, closeErr := l.Down(order, in.SelfPane, in.Dry)
	closeErr = display.StaffingError(closeErr)
	out.Output, out.Closed = text.String(), execution.Counts()
	if in.Dry {
		if closeErr == nil {
			out.Leftovers = worktree.GitLeftovers(plan.Project, plan.Owner.Since, dirs)
			out.HasLeftovers = true
		}
		return out, closeErr
	}
	return completeInstanceDown(ctx, in, out, execution.Outcome, closeErr, dirs)
}

func completeInstanceDown(ctx context.Context, in DownInput, out DownResult, outcome staffing.LaunchDown, closeErr error, dirs []domainplace.Seen) (DownResult, error) {
	plan := &out.Plan
	out.Started, out.OperationErr = true, closeErr
	if ctx.Err() != nil {
		return out, context.Canceled
	}
	if closeErr != nil {
		downEvent(in, DownEvent{Failure: closeErr})
		return out, closeErr
	}
	out.Leftovers = worktree.GitLeftovers(plan.Project, plan.Owner.Since, dirs)
	out.HasLeftovers = true
	finished, err := finishDownRun(in.Target.team.State.Staffing(), plan.Instance.Instance.String(), outcome)
	if finished.RelationErr != nil {
		downEvent(in, DownEvent{Warning: relationWarning(finished.RelationErr)})
	}
	if err != nil {
		return out, err
	}
	for _, other := range finished.Counterparts {
		if other.Kind == "child" {
			out.Children = append(out.Children, other.Run.Instance)
		}
	}
	in.Locks.CancelInstance(plan.Instance.Instance.String())
	if in.CancelPendingStart != nil {
		in.CancelPendingStart(plan.Instance.Instance.String(), in.Now)
	}
	out.Next = downResumeCommand(plan)
	return out, nil
}

func downResumeCommand(plan *DownPlan) string {
	if plan.Instance.Template == "" {
		return ""
	}
	return resumeCommand(plan.Instance.Template, plan.Instance.Instance.String()) + " -C '" + strings.ReplaceAll(plan.Project.String(), "'", "'\\''") + "'"
}

func teamDownPlan(in DownInput) DownPlan {
	chosen := in.Target.team
	project := stopProject(chosen.Project, in.Env.ProjectRoot)
	plan := DownPlan{Instance: chosen, Project: project,
		Workers: staffingrex.WorkerNames(chosen.State.Staffing()), Owner: worktree.InstanceOwner(project, chosen.Instance.String())}
	plan.Built, plan.Reason = buildRunningIn(in.Env.Catalog(source.Disk{}), in.Env.ProjectRoot, chosen, in.Layer)
	var configured []staffing.MemberStart
	var defined []domainname.Seen
	if plan.Built != nil {
		configured = plan.Built.Starts
		for _, start := range configured {
			defined = append(defined, start.Name.Observation())
		}
	}
	plan.MemberLabels = in.Target.observed.MemberLabels(chosen.Instance.Observation(), configured)
	plan.Members, plan.Stopped = in.Target.observed.Roster(defined, plan.Reason == nil)
	if plan.Stopped {
		plan.Reason = nil
	}
	return plan
}

func downLauncher(ctx context.Context, in DownInput, plan *DownPlan, report func(launcher.Event)) (*launcher.PaneOperations, error) {
	var starts []staffing.MemberStart
	if plan.Built != nil {
		starts = plan.Built.Starts
	}
	state := in.Target.team.State
	bound, err := rexdriver.OpenLaunch(ctx, state.Staffing())
	if err != nil {
		return nil, err
	}
	l := launcher.OnPanes(starts, plan.Instance.Instance.Observation(), bound, in.Timeout)
	l.Observe(report)
	l.WithContext(ctx)
	l.WithDownClock(in.Now, in.Pause)
	if !in.Dry && state.Generation().String() != "" {
		l.WithSessions(sessionRecorder(func() sessionlog.Run {
			return sessionlog.Run{Instance: state.Name(), Generation: state.Generation(), Project: state.Launch().Project}
		}, in.Now, func(text string) { downEvent(in, DownEvent{Text: text}) }))
	}
	return l, nil
}

// DownWorker closes one worker and lists its leftovers; it never clears the
// team instance's turn or cancels the team instance's pending launch.
func DownWorker(ctx context.Context, in DownInput) (out DownResult, err error) {
	worker := in.Target.worker
	if worker == nil {
		return out, i18n.Errorf("error.unhandled_command")
	}
	project := stopProject(in.Target.team.Project, in.Env.ProjectRoot)
	out.Plan = DownPlan{Instance: staffingrex.Running{Instance: domainname.InstanceFromObservation(worker.Instance)},
		Project: project, Worker: &DownedWorker{Instance: worker.Instance, Agent: worker.Agent},
		Workers: []domainname.Seen{worker.Agent}, Owner: worktree.WorkerOwner(project, worker.Instance.String(), worker.Agent.String())}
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
	text := &downText{input: in}
	l, err := downLauncher(ctx, in, &out.Plan, text.report)
	if err != nil {
		return out, err
	}
	if worker.Plan.Valid() {
		if err := confirmWorkerDown(in.Target.team.State.Name(), worker.Plan); err != nil {
			return out, err
		}
	}
	execution, err := l.DownWorker(worker.Label, in.SelfPane, in.Dry, worker.Plan)
	err = display.StaffingError(err)
	out.Output, out.Closed = text.String(), execution.Counts()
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
			name, nameErr := domainname.ParseInstanceName(worker.Instance.String())
			if nameErr == nil {
				if worker.Plan.Valid() {
					stateErr = store.FinishWorkerDown(name, in.Target.team.State.Generation(), worker.Plan, execution.Outcome)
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

func confirmWorkerDown(teamInstance domainname.InstanceName, plan staffing.Down) error {
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	current, exists, err := store.ReadLaunch(teamInstance)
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
	strings.Builder
	input DownInput
}

func (w *downText) report(e launcher.Event) {
	if text := display.StaffingReport(e.Report); text != "" {
		downEvent(w.input, DownEvent{Text: text})
		_, _ = w.WriteString(text)
	}
}

func finishDownRun(launch *staffing.Launch, teamName string, outcome staffing.LaunchDown) (staffingfile.FinishResult, error) {
	store, err := staffingfile.Open()
	if err != nil {
		return staffingfile.FinishResult{}, err
	}
	scope, teamInstance := launch.DownRecords(teamName)
	switch scope {
	case staffing.RegisteredDownRecords:
		return store.Finish(teamInstance, launch.Ref(), outcome, func() error {
			return errors.Join(clearTurn(teamName), staffingrex.ForgetDown(launch, ""))
		})
	case staffing.UnregisteredDownRecords:
		return staffingfile.FinishResult{}, store.IfUnregistered(teamInstance, func() error { return clearTurn(teamName) })
	default:
		return staffingfile.FinishResult{}, clearTurn(teamName)
	}
}
