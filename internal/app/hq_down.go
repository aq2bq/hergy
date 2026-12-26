package app

import (
	"context"
	"net/http"
	"time"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/display/hqprogress"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/worktree"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/settings/environment"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/i18n"
)

// This file stops a team instance from the screens: the same result as hergy down, in the
// project the team instance belongs to, leaving the workspace open (d-73fc). It closes what
// hergy made even when no agent is running there (d-da92).

// Down handles POST /api/hq/stop.
func (h *hqRead) Down(teamName string) (display.HQDown, error) {
	read := h.act.readActivity()
	if read.Err != nil {
		return display.HQDown{}, hqRefuse(http.StatusServiceUnavailable, read.Err.Error())
	}
	target, found, err := registeredInstanceDown(read, teamName)
	if err != nil {
		return display.HQDown{}, hqRefuse(http.StatusServiceUnavailable, err.Error())
	}
	one := target.team
	project, visible := projectOf(one, h.act.projectViews())
	if !found || !visible {
		return display.HQDown{}, hqRefuse(http.StatusNotFound, i18n.Tf("error.team_not_running", teamName))
	}
	env, err := h.act.envAt(project.Path)
	if err != nil {
		return display.HQDown{}, hqError(err)
	}
	result, err := DownInstance(context.Background(), h.stopInput(env, target))
	if err != nil {
		return display.HQDown{}, hqRefuse(http.StatusInternalServerError, err.Error())
	}
	workspace := one.State.Launch().Workspace
	return display.HQDown{Instance: teamName, Template: one.Template, Project: project.Path,
		Workspace: hqprogress.Workspace{ID: workspace.ID, Label: workspace.Label},
		Closed:    display.HQClosed{Members: result.Closed.Members, Workers: result.Closed.Workers},
		StoppedAt: time.Now().Format(time.RFC3339), Leftovers: hqLeftoversOf(result.Leftovers)}, nil
}

func (h *hqRead) stopInput(env environment.Env, target DownTarget) DownInput {
	layer := target.team.State.Launch().Layer.At(env.ProjectRoot).Layer()
	return DownInput{Env: env, Target: target, Layer: layer, Timeout: staffing.DefaultStartupTimeoutMS,
		SelfPane: CurrentPane(), Now: h.stopNow, Pause: h.stopPause,
		CancelPendingStart: h.launches.CancelInstance, Locks: h.locks}
}

// findRunning is one running team instance the headquarters shows, by name.
func (h *hqRead) findRunning(read session, name string) (RunningInstance, bool) {
	for _, one := range h.act.teamsOf(read) {
		if one.Name.String() == name {
			return one, true
		}
	}

	return RunningInstance{}, false
}

// stopTarget is presentation of the operation's plan, without its execution.
type stopTarget struct{ members, workers []string }

func (h *hqRead) stopTargets(env environment.Env, one RunningInstance, read session) stopTarget {
	running := staffingrex.Running{Instance: domainname.InstanceFromObservation(one.Name), Template: one.Template, Project: one.Project, State: one.state}
	target := teamDownTarget(running, read.forRun(one.state).Tabs)
	in := h.stopInput(env, target)
	in.PlanOnly = true
	result, _ := DownInstance(context.Background(), in)
	plan := result.Plan
	return stopTarget{members: plan.MemberLabels, workers: seenStrings(plan.Workers)}
}

// hqLeftoversOf is what a stopped team instance left in git, as the stop sheet reads it.
func hqLeftoversOf(left worktree.Leftovers) display.HQLeftovers {
	out := display.HQLeftovers{Worktrees: []display.HQWorktree{}, Stashes: left.Stashes}
	for _, one := range left.Worktrees {
		out.Worktrees = append(out.Worktrees, display.HQWorktree(one))
	}
	return out
}

func seenStrings(names []domainname.Seen) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = n.String()
	}
	return out
}
