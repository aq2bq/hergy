package ops

import (
	"context"
	"path/filepath"
	"time"

	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/i18n"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

// This file is the running teams and the workspaces as the headquarters reads
// them (d-73fc). Both stand on the activity reading: the teams, their states and
// their waiting members are judged once, by internal/activity, so the activity
// screen and the headquarters cannot disagree about a team (lead's addition 1).

// Running is GET /api/hq/running.
func (h *hqRead) Running(ctx context.Context) HQRunning {
	now := h.act.clock()
	read := h.act.readActivityAt(ctx)
	out := HQRunning{Rex: ActivityNote{OK: true}, Teams: []HQRunningTeam{}}
	if read.Err != nil {
		out.Rex = ActivityNote{OK: false, Text: i18n.T("web.activity.rex_unavailable")}
		return out
	}
	for _, one := range h.act.teamsOf(read) {
		out.Teams = append(out.Teams, h.runningOf(one, read, now))
	}
	return out
}

// runningOf is one running team as the headquarters names it.
func (h *hqRead) runningOf(one RunningTeam, read session, now time.Time) HQRunningTeam {
	judged := judgeRead(one, read, now)
	teamName := one.Name
	out := HQRunningTeam{

		Team:        domainname.TeamFromObservation(teamName),
		Definition:  one.Definition,
		Place:       one.Place.API(),
		Project:     one.Project,
		ProjectName: one.ProjectName,
		Workspace:   HQWorkspace{ID: one.WorkspaceID, Label: one.WorkspaceLabel},
		Tab:         HQTab{ID: one.TabID, Label: teamName.String()},
		Error:       one.Broken,
		Members:     []HQMember{},
		Workers:     []HQWorker{},
		Waiting:     []string{},
		NotUp:       []string{},
	}
	if id, active := h.activeLaunch(teamName.String()); active {
		out.Starting = true
		out.Launch = id
	}
	for _, node := range judged.Nodes {
		out.Members = append(out.Members, HQMember{
			Name: node.Name, Agent: node.Agent.String(), Live: node.Agent.String() != "",
			State: node.State.Slug(),
		})
		// A member no agent is live for is one hergy has not started, or one whose
		// agent ended: a screen offers to start it (r-5d1a).
		if node.Agent.String() == "" {
			out.NotUp = append(out.NotUp, node.Name)
		}
		if node.State.WaitsForHuman() {
			out.Waiting = append(out.Waiting, node.Name)
		}
	}
	for _, hired := range judged.Hired {
		out.Workers = append(out.Workers, HQWorker{
			Name: domainname.ShortIn(hired.Agent, teamName).String(),
			Tab:  protocolWorkerTab(teamName, domainname.ShortIn(hired.Agent, teamName)),
			Live: hired.Agent.String() != "",
		})
	}
	return out
}

// protocolWorkerTab is the label hergy gives one worker's tab.
func protocolWorkerTab(teamName, worker domainname.Seen) string {
	return domainname.RunningNames(domainname.TeamFromObservation(teamName)).WorkerTab(worker.String())
}

// Workspaces is GET /api/hq/workspaces: Rex's workspaces, the team in each, and
// the team that last ran there.
func (h *hqRead) Workspaces(ctx context.Context) HQWorkspaces {
	read := h.act.readLayout(ctx)
	out := HQWorkspaces{Workspaces: []HQWorkspace{}}
	if read.Err != nil {
		return out
	}
	teams := h.visibleWorkspaceTeams(read)
	last := h.lastTeamsByWorkspace()
	for _, space := range read.Workspaces {
		out.Workspaces = append(out.Workspaces, h.workspaceOf(space, teams[space.ID], last[space.Label]))
	}
	return out
}

// visibleWorkspaceTeams projects Staffing's matching tab registrations into the
// workspaces visible to this headquarters.
func (h *hqRead) visibleWorkspaceTeams(read session) map[string]RunningTeam {
	teams := make(map[string]RunningTeam)
	views := h.act.projectViews()
	for _, run := range read.Runs {
		workspace := run.State.Launch().Workspace.ID
		if project, ok := projectOf(run, views); ok && workspace != "" {
			teams[workspace] = RunningTeam{Name: run.Team.Observation(), Project: project.Path}
		}
	}
	return teams
}

// workspaceOf is one workspace with the team in it and the team that last ran
// there.
func (h *hqRead) workspaceOf(space staffingrex.Workspace, running RunningTeam, last string) HQWorkspace {
	one := HQWorkspace{ID: space.ID, Label: space.Label, Focused: space.Focused, LastTeam: last}
	if running.Name.String() != "" {
		one.Team = running.Name.String()
		one.TeamProject = running.Project
	}
	return one
}

// lastTeamsByWorkspace is the newest team each workspace label appears with in
// the launch record.
func (h *hqRead) lastTeamsByWorkspace() map[string]string {
	out := map[string]string{}
	for _, record := range h.launchRecords() {
		if record.StartedInWorkspace() && record.Team != "" {
			out[record.Workspace] = record.Team
		}
	}
	return out
}

// lastWorkspaceOf is the workspace the definition last ran in, when it is still
// free: the start sheet offers it first (spec 5 章). A definition is told by the
// team.yaml its launch read, so two projects' same-named definitions do not take
// each other's launch (M1).
func (h *hqRead) lastWorkspaceOf(read session, teamYAML domainplace.Project) *HQWorkspace {
	record, ok, err := launchlog.Latest(teamYAML)
	if err != nil || !ok {
		return nil
	}
	squatter := ""
	for _, running := range read.Runs {
		if running.State.Launch().Workspace.ID == record.WorkspaceID {
			squatter = running.Team.String()
			break
		}
	}
	if squatter != "" {
		return nil
	}
	return &HQWorkspace{ID: record.WorkspaceID, Label: record.Workspace}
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
