package app

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/staffing"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings/check"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/source"
)

// RunningInstance is one running team instance with its team template built: what hergy
// status lists and what the activity screen shows. Broken says why a template
// that cannot be built could not be, in the words hergy status writes; the team instance
// is still listed then, so one such team instance does not hide the rest.
type RunningInstance struct {
	state staffingfile.Reading
	// Name is the team instance's registered name.
	Name domainname.Seen
	// Template is the team template named in the saved run state. It differs from Name for a team instance booted with --as.
	Template string
	// Built is the built template: its graph, its members and its workers.
	// nil when the template cannot be built.
	Built *Resolved
	// Broken is why the template cannot be built, as hergy status's 詳細 line
	// reads. Empty when it builds.
	Broken string
	// Elsewhere says the template is not in its project's catalog at all.
	Elsewhere bool
	// Project is the registered project. Catalog is the reading of that
	// project used by the delivery check and the opened part.
	Project domainplace.Project
	// Place is the template's layer: "local" for a project's template,
	// "global" for one started in a project from the global layer.
	Place       domainplace.Place
	ProjectName string
	Catalog     *catalog.Catalog
	// Workspace is the workspace saved when this run began.
	WorkspaceID    string
	WorkspaceLabel string
	// TabID is the tab's id, for the answer location.
	TabID string
}

// readRunningInstances reads this machine's running team instances and builds each one's team instance
// template. It is the one reading hergy status and the activity screen call
// (6 A1), so the two cannot disagree about which team instances are running, which
// template a team instance was booted from, or why one's template does not read.
//
// The reading of Agent is handed in rather than done here, so one snapshot can
// be used for all the team instance lookups in this answer.
func readRunningInstances(env environment.Env, read session) []RunningInstance {
	cat := env.Catalog(source.Disk{})
	view := ProjectView{Path: env.ProjectRoot, Name: filepath.Base(env.ProjectRoot.String()), Env: env, Cat: cat}
	views := []ProjectView{view}
	seen := map[domainplace.Project]bool{env.ProjectRoot: true}
	for _, run := range read.Runs {
		project := run.Project
		if seen[project] {
			continue
		}
		seen[project] = true
		other, err := env.AtProject(project)
		if err != nil {
			continue
		}
		views = append(views, ProjectView{Path: project, Name: filepath.Base(project.String()), Env: other, Cat: other.Catalog(source.Disk{})})
	}
	return readRunningInstancesIn(views, read, true)
}

// ProjectView is one project the activity reads: its root, the name a person
// reads, the environment its layer lives in, and the catalog over that layer.
type ProjectView struct {
	Path domainplace.Project
	Name string
	Env  environment.Env
	Cat  *catalog.Catalog
}

// readRunningInstancesIn keeps the runs whose registered projects are visible.
// Agent supplies tab existence; state supplies each run's provenance.
func readRunningInstancesIn(views []ProjectView, read session, _ bool) []RunningInstance {
	return buildRunningInstances(views, read, buildInstance)
}

type teamBuild func(*catalog.Catalog, staffingrex.Running) (*catalog.Catalog, *Resolved, error)

func buildInstance(cat *catalog.Catalog, entry staffingrex.Running) (*catalog.Catalog, *Resolved, error) {
	if entry.State.Name().String() == "" {
		built, err := buildRunning(cat, cat.Base(), entry)
		return cat, built, err
	}
	cat = catalogOfRun(cat, entry.State.Launch())
	built, err := buildFromRun(cat, entry.State)
	return cat, built, err
}

func buildRunningInstances(views []ProjectView, read session, build teamBuild) []RunningInstance {
	running := read.Runs
	out := make([]RunningInstance, 0, len(running))
	for _, entry := range running {
		view, ok := projectOf(entry, views)
		if !ok {
			continue
		}
		launch := entry.State.Launch()
		one := RunningInstance{
			Name: entry.Instance.Observation(), Template: entry.Template, state: entry.State,
			Project: view.Path, ProjectName: view.Name, Place: launch.Layer.At(view.Path),
		}
		if entry.TabID != "" {
			one.TabID = entry.TabID
			one.WorkspaceID = launch.Workspace.ID
			one.WorkspaceLabel = launch.Workspace.Label
		}
		cat, r, err := build(view.Cat, entry)
		one.Catalog = cat
		if err != nil {
			// A template that does not read is not this reading's failure: the
			// row says why in the template's own words (2.2), as hergy status
			// says it, so the reason is kept on the team instance rather than returned.
			one.Broken = brokenInstanceLine(view.Env, err)
			one.Elsewhere = errors.Is(err, catalog.ErrNotFound)
			out = append(out, one)
			continue
		}
		one.Built = r
		one.Place = domainplace.Selection(r.Instance.Template.Layer).At(view.Path)
		out = append(out, one)
	}
	return out
}

// projectOf selects only the project registered by this run.
func projectOf(entry staffingrex.Running, views []ProjectView) (ProjectView, bool) {
	for _, view := range views {
		if entry.Project.Compare(view.Path) == domainplace.Same {
			return view, true
		}
	}
	return ProjectView{}, false
}

// brokenInstanceLine is a template read failure as the status result presents it.
func brokenInstanceLine(env environment.Env, err error) string {
	if readErr, ok := errors.AsType[*catalog.ReadError](err); ok {
		return check.BreakLine(env.Display, readErr.Path, err)
	}
	return strings.Join(strings.Fields(err.Error()), " ")
}

// judgeOf derives the live state of one team instance from a snapshot.
func judgeOf(one RunningInstance, read session, now time.Time) judgedInstance {
	var graph *settings.Graph
	agents := agentsOf(read, one.Name)
	if one.Built != nil {
		graph = one.Built.Instance.Template.Graph
	} else {
		// The template is the thing that could not be read, so the graph here
		// is made of the team instance's live agents alone: the row and the right-hand
		// column then name the members that are really there, by the short name
		// hergy gave them, rather than showing nothing at all (2.2).
		graph = nil
	}
	turn, watching := readInstanceTurn(one.Name, read.watching)
	return judgedInstance{Instance: activity.Of(activity.Input{
		Instance: one.Name,
		Graph:    graph,
		Agents:   agents,
		Seen:     read.Seen,
		Now:      now,
		Turn:     turn, Watching: watching,
	}), turn: turn}
}

// agentsOf is one team instance's live agents as the judgement reads them: the name Rex
// knows each by, the node it stands for when the graph names it, its state and
// its state_change_seq.
func agentsOf(read session, name domainname.Seen) []activity.Agent {
	live := staffingrex.InstanceAgents(read.state.Staffing(), read.Agents)
	out := make([]activity.Agent, 0, len(live))
	for _, agent := range live {
		out = append(out, activity.Agent{
			Agent:  agent.Name,
			Node:   domainname.ShortIn(agent.Name, name),
			Status: agent.Status,
			Seq:    agent.Seq,
			Pane:   staffing.PaneRef(agent.PaneID),
		})
	}
	return out
}
