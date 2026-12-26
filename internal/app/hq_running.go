package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/aq2bq/hergy/internal/display/hqprogress"

	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/i18n"
)

// This file is the running team instances and the workspaces as the headquarters reads
// them (d-73fc). Both stand on the activity reading: the team instances, their states and
// their waiting members are judged once, by internal/activity, so the activity
// screen and the headquarters cannot disagree about a team instance (lead's addition 1).

// Running is GET /api/hq/running.
func (h *hqRead) Running(ctx context.Context) display.HQRunning {
	now := h.act.clock()
	read := h.act.readActivityAt(ctx)
	out := display.HQRunning{Rex: display.ActivityNote{OK: true}, Instances: []display.HQRunningInstance{}}
	if read.Err != nil {
		out.Rex = display.ActivityNote{OK: false, Text: i18n.T("web.activity.rex_unavailable")}
		return out
	}
	for _, one := range h.act.teamsOf(read) {
		out.Instances = append(out.Instances, h.runningOf(one, read, now))
	}
	return out
}

// runningOf is one running team instance as the headquarters names it.
func (h *hqRead) runningOf(one RunningInstance, read session, now time.Time) display.HQRunningInstance {
	judged := judgeRead(one, read, now)
	teamName := one.Name
	out := display.HQRunningInstance{

		Instance:    domainname.InstanceFromObservation(teamName),
		Template:    one.Template,
		Place:       one.Place.API(),
		Project:     one.Project,
		ProjectName: one.ProjectName,
		Workspace:   hqprogress.Workspace{ID: one.WorkspaceID, Label: one.WorkspaceLabel},
		Tab:         hqprogress.Tab{ID: one.TabID, Label: teamName.String()},
		Error:       one.Broken,
		Members:     []display.HQMember{},
		Workers:     []display.HQWorker{},
		Waiting:     []string{},
		NotUp:       []string{},
	}
	if id, active := h.activeLaunch(teamName.String()); active {
		out.Starting = true
		out.Launch = id
	}
	for _, node := range judged.Nodes {
		out.Members = append(out.Members, display.HQMember{
			Name: node.Name, Agent: node.Agent.String(), Live: node.Agent.String() != "",
			State: node.State.Slug(),
		})
		// A member no agent is live for is one hergy has not started, or one whose
		// agent ended: a screen offers to start it (r-5d1a).
		if node.Agent.String() == "" {
			out.NotUp = append(out.NotUp, node.Name)
		}
		if response, ok := judged.Responses.WaitingFor(node.Name); ok {
			out.Waiting = append(out.Waiting, response.Member)
		}
	}
	out.ReplyTargets = display.ActivityReplyTargets(judged.Responses, out.Starting)
	for _, hired := range judged.Hired {
		out.Workers = append(out.Workers, display.HQWorker{
			Name: domainname.ShortIn(hired.Agent, teamName).String(),
			Tab:  protocolWorkerTab(teamName, domainname.ShortIn(hired.Agent, teamName)),
			Live: hired.Agent.String() != "",
		})
	}
	return out
}

// protocolWorkerTab is the label hergy gives one worker's tab.
func protocolWorkerTab(teamName, worker domainname.Seen) string {
	return domainname.RunningNames(domainname.InstanceFromObservation(teamName)).WorkerTab(worker.String())
}

// Workspaces is GET /api/hq/workspaces: Rex's workspaces, the team instance in each, and
// the team instance that last ran there.
func (h *hqRead) Workspaces(ctx context.Context) display.HQWorkspaces {
	read := h.act.readLayout(ctx)
	out := display.HQWorkspaces{Workspaces: []hqprogress.Workspace{}}
	if read.Err != nil {
		return out
	}
	teamInstances := h.visibleWorkspaceInstances(read)
	last := launchlog.LastInstancesByWorkspace(h.launchRecords())
	for _, space := range read.Workspaces {
		out.Workspaces = append(out.Workspaces, display.WorkspaceFrom(space, teamInstances[space.ID], last[space.Label]))
	}
	return out
}

// visibleWorkspaceInstances projects Staffing's matching tab registrations into the
// workspaces visible to this headquarters.
func (h *hqRead) visibleWorkspaceInstances(read session) map[string]hqprogress.Workspace {
	teamInstances := make(map[string]hqprogress.Workspace)
	views := h.act.projectViews()
	for _, run := range read.Runs {
		workspace := run.State.Launch().Workspace.ID
		if project, ok := projectOf(run, views); ok && workspace != "" {
			teamInstances[workspace] = hqprogress.Workspace{Instance: run.Instance.String(), InstanceProject: project.Path}
		}
	}
	return teamInstances
}

// lastWorkspaceOf is the workspace the template last ran in, when it is still
// free: the start sheet offers it first (spec 5 章). A template is told by the
// team.yaml its launch read, so two projects' same-named templates do not take
// each other's launch (M1).
func (h *hqRead) lastWorkspaceOf(read session, teamYAML domainplace.Project) *hqprogress.Workspace {
	record, ok, err := launchlog.Latest(teamYAML)
	if err != nil || !ok {
		return nil
	}
	squatter := ""
	for _, running := range read.Runs {
		if running.State.Launch().Workspace.ID == record.WorkspaceID {
			squatter = running.Instance.String()
			break
		}
	}
	if squatter != "" {
		return nil
	}
	return &hqprogress.Workspace{ID: record.WorkspaceID, Label: record.Workspace}
}

// projectNameIn is one project's name among the projects this serve shows.
func (h *hqRead) projectNameIn(path domainplace.Project) string {
	for _, view := range h.act.projectViews() {
		if view.Path.Compare(path) == domainplace.Same {
			return view.Name
		}
	}
	return filepath.Base(path.String())
}
