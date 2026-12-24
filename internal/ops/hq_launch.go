package ops

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/startrequest"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	"github.com/aq2bq/hergy/internal/definition"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/hqprogress"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/progress"
	"github.com/aq2bq/hergy/internal/projectinput"
	"github.com/aq2bq/hergy/internal/source"
)

// This file starts a team from the screens: the options the start sheet draws,
// the start itself in the background, its progress and its startup question, and
// giving it up (d-73fc, d-d589, spec 5 章). A start does what hergy up does —
// the same tab, members, prompts and launch record — with the workspace chosen
// rather than taken from the calling pane.

// LaunchOptions is GET /api/hq/launch/options.
func (h *hqRead) LaunchOptions(input domainplace.Input, definitionName, place string) (HQLaunchOptions, error) {
	layer, err := placeLayer(place)
	if err != nil {
		return HQLaunchOptions{}, err
	}
	if input == "" && place == source.LayerGlobal {
		return h.globalOptions(definitionName), nil
	}
	project, err := projectinput.Read(input)
	if err != nil {
		return HQLaunchOptions{}, hqRefuse(http.StatusUnprocessableEntity, err.Error())
	}
	env, err := h.projectEnv(project)
	if err != nil {
		return HQLaunchOptions{}, err
	}
	cat := env.Catalog(h.act.fileReader())
	def, err := cat.Definition(definitionName, layer)
	if err != nil {
		return HQLaunchOptions{}, hqRefuse(http.StatusUnprocessableEntity, err.Error())
	}
	read := h.act.readActivity()
	out := HQLaunchOptions{
		Definition: definitionName, Place: place, Description: def.Description,
		Project:          &HQRef{Path: env.ProjectRoot, Name: h.projectNameIn(env.ProjectRoot), Display: h.act.env.DisplayPath(env.ProjectRoot.String())},
		Members:          memberOptions(def),
		Clash:            clashesIn(read, h.act, definitionName, env.ProjectRoot),
		SuggestedName:    definitionName + "-" + h.projectNameIn(env.ProjectRoot),
		NewWorkspaceName: definitionName,
		Workspaces:       h.workspaceChoices(read, cat.TeamPath(definitionName, layer), env.ProjectRoot),
	}
	if layer == source.LayerGlobal {
		out.Projects = h.projectChoices(definitionName)
	}
	out.LastWorkspace = h.lastWorkspaceOf(read, cat.TeamPath(definitionName, layer))
	return out, nil
}

// placeLayer is the layer a screen's place names: the project's own layer, or
// the global one. A screen reads "project" and "global"; the model calls the
// first "local" (source.LayerLocal).
func placeLayer(place string) (string, error) {
	switch place {
	case "project", source.LayerLocal:
		return domainplace.Selection(place).Layer(), nil
	case source.LayerGlobal:
		return domainplace.Selection(place).Layer(), nil
	default:
		return "", hqRefuse(http.StatusUnprocessableEntity, i18n.T("error.project_place"))
	}
}

// globalOptions is the start sheet before a global definition's project is
// chosen: the projects that can take it. A project that defines the same name
// itself cannot (spec 5 章). The description is read from the global definition
// itself, so the sheet names the case the team is meant for before a project is
// picked (d-5f55).
func (h *hqRead) globalOptions(definitionName string) HQLaunchOptions {
	out := HQLaunchOptions{
		Definition: definitionName, Place: source.LayerGlobal,
		Members: []HQMember{}, Clash: []HQClash{}, Workspaces: []HQWorkspaceChoice{},
		SuggestedName: definitionName, NewWorkspaceName: definitionName,
		Projects: h.projectChoices(definitionName),
	}
	if def, err := h.act.env.Catalog(h.act.fileReader()).Definition(definitionName, source.LayerGlobal); err == nil && def != nil {
		out.Description = def.Description
	}
	return out
}

// projectChoices is the projects a global definition can be started in: one that
// defines the same name itself cannot (spec 5 章). The reason sentence is what
// the sheet writes beside a project that cannot take it.
func (h *hqRead) projectChoices(definitionName string) []HQLaunchProject {
	out := []HQLaunchProject{}
	for _, project := range h.shownProjects() {
		env, err := h.act.envAt(project.Path)
		if err != nil {
			continue
		}
		cat := env.Catalog(h.act.fileReader())
		one := HQLaunchProject{Path: project.Path, Name: project.Name, Available: true}
		if cat.HoldsDefinition(definitionName, source.LayerLocal) {
			one.Available = false
			one.Reason = i18n.Tf("web.hq.project_shadows", project.Name, project.Name, definitionName)
		}
		out = append(out, one)
	}
	return out
}

// shownProjects is the projects the headquarters shows: the listed ones, or the
// project serve started in when the config names none.
func (h *hqRead) shownProjects() []HQProject {
	projects, err := h.Projects(h.act.context())
	if err != nil {
		return nil
	}
	if projects.Mode == "current" {
		return []HQProject{projects.Current}
	}
	out := make([]HQProject, 0, len(projects.Projects))
	for _, one := range projects.Projects {
		if one.Listed {
			out = append(out, one)
		}
	}
	return out
}

// memberOptions is a definition's members, as the start sheet names them.
func memberOptions(def *definition.Definition) []HQMember {
	if def == nil || def.Graph == nil {
		return []HQMember{}
	}
	out := make([]HQMember, 0, len(def.Graph.Members))
	for _, member := range def.Graph.Members {
		out = append(out, HQMember{Name: member.Name.String(), Agent: domainname.DefinitionNames(def.Name).Member(member.Name)})
	}
	return out
}

// clashesIn is the running teams already using one name, read from the Agent
// snapshot the caller just made: a clash is a decision, so it uses current state
// (r-b7e1).
func clashesIn(read session, act *Reader, name string, _ domainplace.Project) []HQClash {
	out := []HQClash{}
	if read.Err != nil {
		return out
	}
	for _, one := range act.teamsOf(read) {
		if one.Name.String() == name {
			out = append(out, HQClash{Team: one.Name.String(), Project: one.Project})
		}
	}
	return out
}

// workspaceChoices is the start sheet's workspaces in the order spec 5 章 gives:
// the one it last ran in, the ones starting with the project's name, the other
// free ones, and the ones with a team (which cannot be chosen).
func (h *hqRead) workspaceChoices(read session, teamYAML domainplace.Project, project domainplace.Project) []HQWorkspaceChoice {
	last := h.lastWorkspaceOf(read, teamYAML)
	busy := map[string]RunningTeam{}
	for _, one := range h.act.teamsOf(read) {
		if one.WorkspaceID != "" {
			busy[one.WorkspaceID] = one
		}
	}
	prefix := filepath.Base(project.String())
	choices := make([]HQWorkspaceChoice, 0, len(read.Workspaces))
	for _, space := range read.Workspaces {
		choice := HQWorkspaceChoice{
			HQWorkspace: HQWorkspace{ID: space.ID, Label: space.Label, Focused: space.Focused},
		}
		if one, taken := busy[space.ID]; taken {
			choice.Team, choice.TeamProject = one.Name.String(), one.Project
			choice.Why = "busy"
			choices = append(choices, choice)
			continue
		}
		choice.Selectable = true
		switch {
		case last != nil && last.ID == space.ID:
			choice.Why = "last"
		case strings.HasPrefix(space.Label, prefix):
			choice.Why = "project"
		default:
			choice.Why = "free"
		}
		choices = append(choices, choice)
	}
	rank := map[string]int{"last": 0, "project": 1, "free": 2, "busy": 3}
	sort.SliceStable(choices, func(i, j int) bool {
		if rank[choices[i].Why] != rank[choices[j].Why] {
			return rank[choices[i].Why] < rank[choices[j].Why]
		}
		return choices[i].Label < choices[j].Label
	})
	return choices
}

// projectEnv is one project the headquarters may act on.
func (h *hqRead) projectEnv(want domainplace.Project) (Environment, error) {
	allowed, err := h.allowedProjects()
	if err != nil {
		return Environment{}, hqError(err)
	}
	if !h.isListedProject(allowed, want) {
		return Environment{}, hqRefuse(http.StatusUnprocessableEntity, i18n.T("web.error.project_unknown"))
	}
	return h.act.envAt(want)
}

// StartLaunch is POST /api/hq/launch: the start is checked here, and goes on in
// the background. The answer is the state the polling reads.
func (h *hqRead) StartLaunch(in HQLaunchIn) (HQLaunch, error) {
	if h.launches == nil {
		return HQLaunch{}, errors.New(i18n.T("web.error.no_hq"))
	}
	env, err := h.startProjectEnv(in.Project)
	if err != nil {
		return HQLaunch{}, err
	}
	if _, err := placeLayer(in.Place.String()); err != nil {
		return HQLaunch{}, err
	}
	ctx, cancel := context.WithCancel(h.context())
	type answer struct {
		launch HQLaunch
		err    error
	}
	ready := make(chan answer, 1)
	go func() {
		defer cancel()
		var op *hqprogress.Operation
		input := h.startInput(env, in)
		input.Observe = func(event Event) {
			if event.Start != nil {
				start := event.Start
				r := start.Resolved
				op = h.launches.Start(HQLaunch{Action: ActionLaunch, Team: r.Team.Name.String(), Definition: r.Team.Definition.Name.String(), Place: in.Place.String(),
					Project: env.ProjectRoot, ProjectName: h.projectNameIn(env.ProjectRoot), Workspace: HQWorkspace{ID: start.Workspace.ID, Label: start.Workspace.Label},
					Tab: HQTab{Label: r.Team.Name.String()}, Phase: "starting", Steps: []HQLaunchStep{}},
					nil, cancel, i18n.T("progress.stage.creating_tab"))
				ready <- answer{launch: op.Snapshot()}
			}
			if op != nil && event.Progress != nil {
				observeLaunch(op, *event.Progress)
			}
		}
		_, err := StartTeam(ctx, input)
		if op == nil {
			ready <- answer{err: hqOperationError(err)}
			return
		}
		finishOperation(ctx, op, err)
	}()
	result := <-ready
	return result.launch, result.err
}

func (h *hqRead) startInput(env Environment, in HQLaunchIn) StartInput {
	definition, _ := domainname.ParseDefinitionName(in.Definition)
	return StartInput{Env: env, Place: in.Place,
		Request:          startrequest.Request{Definition: definition, Name: in.Name, Destination: hqStartDestination(in.Workspace), Timeout: 30000},
		keepNewWorkspace: true, ProjectName: h.projectNameIn(env.ProjectRoot), Locks: h.locks}
}

func hqStartDestination(in HQWorkspaceIn) domainplace.StartDestination {
	if label := strings.TrimSpace(in.New); label != "" {
		return domainplace.NewRexSession(label, "")
	}
	return domainplace.ExistingRexSession(in.ID)
}

func finishOperation(ctx context.Context, op *hqprogress.Operation, err error) {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		op.Finish("cancelled", "", launchDoneText)
		return
	}
	if err != nil {
		op.Finish("failed", err.Error(), launchDoneText)
		return
	}
	op.Finish("done", "", launchDoneText)
}

// startProjectEnv is a project a start may run in: one config.yaml lists, or the
// project serve started in when the config lists none. A start is the
// headquarters acting on a listed project, not a way to reach any directory.
func (h *hqRead) startProjectEnv(input domainplace.Input) (Environment, error) {
	paths, present, err := h.listedProjects()
	if err != nil {
		return Environment{}, hqError(err)
	}
	if !present {
		return h.projectEnv(h.act.env.ProjectRoot)
	}
	want, err := projectinput.Read(input)
	if err != nil {
		return Environment{}, hqRefuse(http.StatusUnprocessableEntity, err.Error())
	}
	if !h.isListedProject(paths, want) {
		return Environment{}, hqRefuse(http.StatusUnprocessableEntity, i18n.T("web.error.project_unknown"))
	}
	return h.act.envAt(want)
}

// context is the serve's own lifetime, or a background one for a reading built
// by a test.
func (h *hqRead) context() context.Context {
	if h.act.ctx != nil {
		return h.act.ctx
	}
	return context.Background()
}

// LaunchState reads the state of an operation kept by the Web UI.
func (h *hqRead) LaunchState(id string) (HQLaunch, bool) {
	return h.launches.State(id)
}

// CancelLaunch stops waiting for an operation the Web UI started.
func (h *hqRead) CancelLaunch(id string) (HQLaunch, bool) {
	return h.launches.Cancel(id)
}

// activeLaunch is the start this serve is carrying out for one team, if any.
func (h *hqRead) activeLaunch(teamName string) (string, bool) {
	var id string
	h.launches.Visit(func(launch HQLaunch, teams []string, _ func(), _ func(string, time.Time)) {
		if id == "" && (PendingLaunch{Team: launch.Team, Teams: teams, Phase: launch.Phase}).ActiveFor(teamName) {
			id = launch.ID
		}
	})
	return id, id != ""
}

func launchDoneText(launch HQLaunch) string {
	subject := launch.Team
	if launch.Action == ActionRefresh || launch.Action == ActionApply {
		subject = strings.Join(launch.Members, i18n.T("list.separator"))
	}
	return i18n.Tf("web.hq.started", subject)
}

// wayOn tells the user how to continue after answering a startup question.
func wayOn(launch HQLaunch, member string) string {
	switch launch.Action {
	case ActionRefresh:
		return i18n.Tf("web.hq.raise_command", member)
	case ActionApply:
		return i18n.Tf("web.apply.command", member)
	}
	return startCommand(launch.Definition, launch.Team)
}

// observeLaunch projects one startup event to the headquarters progress view.
func observeLaunch(op *hqprogress.Operation, event Progress) {
	op.Update(func(launch *HQLaunch, step func(string, string)) {
		if event.TabID != "" && launch.Tab.ID != event.TabID {
			launch.Tab.ID = event.TabID
		}
		if event.Waiting != nil {
			launch.Phase = "awaiting"
			launch.Waiting = &HQWaiting{
				Member: event.Waiting.Member, Agent: event.Waiting.Agent,
				Workspace: event.Waiting.Workspace, Tab: event.Waiting.Tab,
				Pane: event.Waiting.Pane, Command: wayOn(*launch, event.Waiting.Member),
			}
		} else if launch.Phase == "awaiting" {
			launch.Phase = "starting"
			launch.Waiting = nil
		}
		if event.CreatedTab != "" {
			step("done", i18n.Tf("web.hq.tab_created", event.CreatedTab))
		}
		if event.CreatedPanes > 0 {
			step("done", i18n.Tf("web.hq.panes_created", event.CreatedPanes))
		}
		if event.Stage != "" {
			step("stage", event.Stage)
		}
		if event.State == progress.StartupPromptReceived && event.Member != "" {
			step("member", i18n.Tf("web.hq.member_started", event.Member))
		}
	})
}
