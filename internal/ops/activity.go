package ops

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/settings/environment"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/hqprogress"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/source"
	stafffile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// Reader is the shared reading behind a headquarters and activity screen. Agent is read for each
// request; the watcher remembers when each agent's state was first seen (6 A2).
type Reader struct {
	env environment.Env
	// now is the clock: a test places the moments with it. A serve built without
	// one reads the serve's own clock (serveClock).
	now func() time.Time
	// ctx is the serve's own lifetime: a start from the screens stops waiting
	// when the serve st hq is the headquarters reading built on this one, so
	// the screens' running teams and the activity are one reading (r-b7e1).
	ctx context.Context
	hq  *hqRead
	// reader is how this reading opens the settings files: a serve hands it one
	// reading that holds each file under its version (d-e00b); a command uses
	// the disk as it always did.
	reader   source.Reader
	settings environment.Readings

	builds *source.MemoTable[domainname.TeamName, serveBuild]

	rex    *host.RexReader
	rexErr error
}

// newActivityReadWith is this reading over one reader: a serve hands every
// project the same version-keyed reader, so a file is opened once and read
// again only when it changed (d-e00b).
func newActivityReadWith(env environment.Env, reader source.Reader, launches *hqprogress.Store) *Reader {
	read := &Reader{env: env, reader: reader}
	if _, ok := reader.(*source.Memo); ok {
		read.builds = &source.MemoTable[domainname.TeamName, serveBuild]{}
	}
	read.hq = newHQRead(read, launches)
	return read
}

// envAt reads a project's Settings environment.
func (a *Reader) envAt(want domainplace.Project) (environment.Env, error) {
	return a.settings.At(a.env, want)
}

// fileReader is how this reading opens files: the reader it was built with, or
// the disk when a test built one without it.
func (a *Reader) fileReader() source.Reader {
	if a.reader == nil {
		return source.Disk{}
	}
	return a.reader
}

// clock is now, or the test's own clock.
func (a *Reader) clock() time.Time {
	if a.now == nil {
		return time.Now()
	}
	return a.now()
}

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
func (a *Reader) List(ctx context.Context) ActivityList {
	now := a.clock()
	list := ActivityList{Items: []ActivityItem{}, Rex: ActivityNote{OK: true}}
	read := a.readActivityAt(ctx)
	if read.Err != nil {
		// Rex is not there: the screen says so in Rex's own words and the
		// band writes no number (2.7).
		list.Rex = ActivityNote{OK: false, Text: i18n.T("web.activity.rex_unavailable")}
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
			Workspace: ActivitySpace{ID: one.WorkspaceID, Label: one.WorkspaceLabel},
		})
	}
	list.Items, list.Running, list.Waiting = display.ActivityItems(rows)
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
func (a *Reader) One(ctx context.Context, name string) (ActivityDoc, bool) {
	key, err := domainname.ParseTeamName(name)
	if err != nil {
		return ActivityDoc{}, false
	}
	reader, release, err := a.rexReader(ctx)
	if err != nil {
		return ActivityDoc{}, false
	}
	defer release()
	snapshot, err := reader.Team(ctx, key)
	if err != nil {
		return ActivityDoc{}, false
	}
	read := snapshotSession(snapshot)
	teams := a.teamsOf(read)
	if len(teams) == 0 {
		return ActivityDoc{}, false
	}
	one := teams[0]
	inventory := read.forRun(one.state)
	panes := make(map[domainname.Seen]struct {
		text string
		err  error
	})
	pane := func(member domainname.Seen) (string, error) {
		if got, ok := panes[member]; ok {
			return got.text, got.err
		}
		text, err := reader.Screen(ctx, inventory.targets[member.String()])
		panes[member] = struct {
			text string
			err  error
		}{text, err}
		return text, err
	}
	now := a.clock()
	t := judgeOf(one, inventory, now).Team

	// What each agent's terminal says it is doing, and which member added a
	// worker: the title Rex strips for us (d-b4b9), and the hire lines of the
	// launch record. The title stands as Rex gives it, whatever the state.
	titles := map[string]string{}
	for _, agent := range inventory.Agents {
		if agent.Title != "" {
			titles[agent.Name.String()] = agent.Title
		}
	}
	return display.ActivityDetails(t, agentsOf(inventory, one.Name), titles, hireSources(one.state), pane), true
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
