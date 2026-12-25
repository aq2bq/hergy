package app

import (
	"context"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	stafffile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func (a *Reader) readActivity() session { return a.readActivityAt(a.context()) }

func (a *Reader) readActivityAt(ctx context.Context) session {
	r, release, err := a.rexReader(ctx)
	if err != nil {
		return session{Err: err}
	}
	defer release()
	got, err := r.All(ctx)
	if err != nil {
		return session{Err: err}
	}
	read := snapshotSession(got)
	a.pruneBuilds(read)
	return read
}

// teamsOf builds the definitions of the visible running teams in registration
// name order, from one Rex observation.
func (a *Reader) teamsOf(read session) []RunningTeam {
	return buildRunningTeams(a.projectViews(), read, a.buildReader(make(source.FileChecks)))
}

// List is GET /api/activity: the running teams of this project, in the order of
// activity.Sort, and the band's two numbers. It uses the registered runs and
// their terminal inventories.
func (a *Reader) List(ctx context.Context) display.ActivityList {
	return a.listActivity(ctx, turntaking.ActivityListOrder)
}

// Board reads the same teams in the order used by the HQ activity cards.
func (a *Reader) Board(ctx context.Context) display.ActivityList {
	return a.listActivity(ctx, turntaking.ActivityBoardOrder)
}

func (a *Reader) listActivity(ctx context.Context, order turntaking.ActivityOrder) display.ActivityList {
	now := a.clock()
	list := display.ActivityList{Items: []display.ActivityItem{}, Rex: display.ActivityNote{OK: true}}
	read := a.readActivityAt(ctx)
	if read.Err != nil {
		// Rex is not there: the screen says so in Rex's own words and the
		// band writes no number (2.7).
		list.Rex = display.ActivityNote{OK: false, Text: i18n.T("web.activity.rex_unavailable")}
		return list
	}
	teams := a.teamsOf(read)
	rows := make([]display.ActivityRow, 0, len(teams))
	for _, one := range teams {
		judged := judgeRead(one, read, now)
		rows = append(rows, display.ActivityRow{
			Team: judged.Team, Turn: judged.turn,
			Definition: one.Definition, Error: one.Broken, Project: one.Project,
			ProjectName: one.ProjectName, Place: one.Place,
			Workspace: display.ActivitySpace{ID: one.WorkspaceID, Label: one.WorkspaceLabel},
		})
	}
	list.Items, list.Running, list.Waiting = display.ActivityItems(rows, order)
	return list
}

// DownTargets describes the panes the down operation would close.
// One is GET /api/activity/{team}: one team's opened part. ok is false for a team
// that is not running in this project, which the handler answers as a 404.
// It is the down operation's answer, read without closing anything: the
// members and worker panes Stop would close (r-ccf8).
func (a *Reader) DownTargets(name string) ([]string, int, bool) {
	if a.hq == nil {
		return nil, 0, false
	}
	read := a.readActivity()
	one, found := a.hq.findRunning(read, name)
	if !found {
		return nil, 0, false
	}
	env, err := a.hq.act.envAt(one.Project)
	if err != nil {
		return nil, 0, false
	}
	target := a.hq.stopTargets(env, one, read)
	return target.members, len(target.workers), true
}

// One reads one team's members, workers and current question.
func (a *Reader) One(ctx context.Context, name string) (display.ActivityDoc, bool) {
	key, err := domainname.ParseTeamName(name)
	if err != nil {
		return display.ActivityDoc{}, false
	}
	reader, release, err := a.rexReader(ctx)
	if err != nil {
		return display.ActivityDoc{}, false
	}
	defer release()
	snapshot, err := reader.Team(ctx, key)
	if err != nil {
		return display.ActivityDoc{}, false
	}
	read := snapshotSession(snapshot)
	teams := a.teamsOf(read)
	if len(teams) == 0 {
		return display.ActivityDoc{}, false
	}
	one := teams[0]
	inventory := read.forRun(one.state)
	t := judgeOf(one, inventory, a.clock()).Team
	targets := make(map[string]rexdriver.ScreenTarget, len(inventory.Agents))
	for _, agent := range inventory.Agents {
		targets[agent.PaneID.String()] = inventory.targets[agent.Name.String()]
	}
	screens := make(map[turntaking.ActivityPane]string)
	capture := func(pane turntaking.ActivityPane) {
		if pane.Agent == "" {
			return
		}
		if _, ok := screens[pane]; ok {
			return
		}
		text, _ := reader.Screen(ctx, targets[string(pane.Pane)])
		screens[pane] = text
	}
	capture(t.Responses.Primary.ActivityPane)
	for _, node := range t.Nodes {
		if response, ok := t.Responses.WaitingFor(node.Name); ok {
			capture(response.ActivityPane)
		}
	}

	// What each agent's terminal says it is doing, and which member added a
	// worker: the title Rex strips for us (d-b4b9), and the hire lines of the
	// launch record. The title stands as Rex gives it, whatever the state.
	titles := map[string]string{}
	for _, agent := range inventory.Agents {
		if agent.Title != "" {
			titles[agent.Name.String()] = agent.Title
		}
	}
	return display.ActivityDetails(t, titles, hireSources(one.state), screens), true
}

// hireSources is the member that added each worker in the current run.
func hireSources(state stafffile.Reading) map[string]string {
	out := map[string]string{}
	for _, worker := range state.Workers() {
		if worker.Name != "" && worker.From != "" {
			out[worker.Name] = worker.From
		}
	}
	return out
}

// FocusMember rechecks membership before moving focus; it never answers a prompt.
func (a *Reader) FocusMember(teamName, member string) error {
	return hqOperationError(Focus(context.Background(), FocusInput{MemberInput: MemberInput{Env: a.env, Member: member}, Policy: FocusLive, TeamName: teamName, Views: a.projectViews()}))
}
