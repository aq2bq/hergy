package ops

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/ops/internal/catalog"
	"github.com/aq2bq/hergy/internal/ops/internal/protocol"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/check"
	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
	"github.com/aq2bq/hergy/internal/ops/internal/launcher"
	"github.com/aq2bq/hergy/internal/ops/internal/launchlog"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/words"
)

// Refusal identifies a precondition for an adapter's error presentation.
type Refusal struct {
	Kind              string
	At, SuggestedName string
	Err               error
}

func (e *Refusal) Error() string          { return e.Err.Error() }
func (e *Refusal) Unwrap() error          { return e.Err }
func refuse(kind string, err error) error { return &Refusal{Kind: kind, Err: err} }

// WorkspaceInput preserves the current-workspace CLI policy and the screen's
// explicit free workspace or new label as different inputs.
type WorkspaceInput struct {
	Current bool
	ID, New string
}

// StartInput is a team start, shared by CLI and screens.
type StartInput struct {
	Locks                         *OperationLocks
	Env                           Environment
	Definition                    domainname.DefinitionName
	Name                          string
	Place                         domainplace.Selection
	Workspace                     WorkspaceInput
	ProjectName                   string
	Command                       string
	RequirePane, ManagedPane, Dry bool
	Resume                        bool
	Timeout                       int
	Port                          Port
	Observe                       func(Event)
	Now                           func() time.Time
}

// StartPlan is published only once all start preconditions hold and the start
// lock is owned. The operation retains that lock until boot and recording end.
type StartPlan struct {
	Resolved  *Resolved
	Workspace WorkspaceInfo
	Command   string
}

// StartTeam owns definition checks, its start lock, name collision checking,
// workspace selection, boot, cancellation and the confirmed-recipient record.
func StartTeam(ctx context.Context, in StartInput) (*Plan, error) {
	r, err := resolveStart(in)
	if err != nil {
		return nil, err
	}
	in.Definition = r.Team.Definition.Name
	command := startCommand(in.Definition.String(), r.Team.Name.String())
	if in.Resume {
		command = resumeCommand(in.Definition.String(), r.Team.Name.String())
	}
	plan := &Plan{Resolved: r, Members: r.Starts, Mode: "boot", Next: strings.TrimPrefix(command, "hergy ")}
	if in.Dry {
		return plan, prepareResume(in, plan)
	}
	release, err := source.LockTeamStart(r.Team.Definition.TeamYAML.String())
	if err != nil {
		return nil, refuse("conflict", i18n.Errorf("web.rename.busy"))
	}
	defer release()
	r, err = resolveStart(in)
	if err != nil {
		return nil, err
	}
	plan.Resolved, plan.Members = r, r.Starts
	start, err := terminalForUp(ctx, in)
	if err != nil {
		return nil, err
	}
	if !start.IsRex() {
		if took, err := takeOverOlderTeam(in, r); took || err != nil {
			return plan, err
		}
		if _, err := startName(in, true); err != nil {
			return nil, err
		}
	}
	child, releaseOperation, err := in.Locks.acquire(ctx, []string{r.Team.Name.String()})
	if err != nil {
		return nil, err
	}
	defer releaseOperation()
	ctx = child
	if err := prepareResume(in, plan); err != nil {
		return plan, err
	}
	workspace := herdr.Workspace{}
	if !in.Workspace.Current {
		workspace, err = chooseWorkspace(in.Env, in.Workspace, in.Port)
		if err != nil {
			return nil, err
		}
	}
	if in.Command != "" {
		command = in.Command
	}
	emit(in.Observe, Event{Start: &StartPlan{Resolved: r, Workspace: WorkspaceInfo(workspace), Command: command}})
	emit(in.Observe, Event{Plan: plan})
	for _, note := range signalNotes(r.Starts, start.IsRex()) {
		emit(in.Observe, Event{Text: note})
	}
	emit(in.Observe, Event{Text: pluginNoteFor(start.IsRex())})
	l := launcher.OnBoot(r.Starts, r.Team.Name.Observation(), in.Env.ProjectRoot, start.Reads(), in.Timeout, eventWriter{in.Observe}).WithContext(ctx).WithWatcher(watcherCommand(r.Team.Name.String(), in.Env.ProjectRoot))
	l.Observe(func(e launcher.Event) { emit(in.Observe, Event{Progress: progressOf(e)}) })
	l.WithSessions(startSessionRecorder(r, in.Now, in.Observe))
	finishState := prepareRunningState(ctx, l, start, in, r, WorkspaceInfo(workspace))
	defer finishState()

	transform := func(err error) error {
		if launcher.IsUndelivered(err) {
			return err
		}
		f := StartFailure(l.Failure(err))
		project := in.ProjectName
		if project == "" {
			project = filepath.Base(in.Env.ProjectRoot.String())
		}
		return &LaunchFailure{Failed: f, Project: project, Command: failedStartCommand(f, r.Team.Name.String(), command)}
	}
	err = execute(ctx, l, in.Observe, transform, func() error {
		if in.Workspace.Current {
			return l.Boot(command)
		}
		return l.BootIn(workspace.ID, command)
	})
	if ctx.Err() == nil && (err == nil || launcher.IsUndelivered(err)) {
		label := workspace.Label
		if label == "" {
			label = l.WorkspaceLabel()
		}
		note := recordReceivedLaunch(in.Env, r, launchlog.CommandUp, r.Starts, l, launchlog.Workspace{Label: label, ID: l.WorkspaceID()}, in.Now)
		warning(in.Observe, note)
		warning(in.Observe, unlistedProjectNote(in.Env))
	}
	return plan, err
}

func resolveStart(in StartInput) (*Resolved, error) {
	cat := in.Env.Catalog(source.Disk{})
	layer := ""
	if in.Place != "" {
		layer = in.Place.Layer()
	}
	if err := sharedAgreementStops(cat); err != nil {
		return nil, refuse("invalid", err)
	}
	if in.Definition.String() == "" {
		def, err := cat.Definition("", layer)
		if err != nil {
			return nil, refuse("invalid", err)
		}
		in.Definition = def.Name
	}
	name, err := startName(in, false)
	if err != nil {
		return nil, err
	}
	build := func() (*Resolved, error) {
		def, err := cat.Definition(in.Definition.String(), layer)
		if err != nil {
			return nil, refuse("invalid", err)
		}
		r, err := BuildResolved(cat, in.Env.ProjectRoot, def, name)
		if err != nil {
			return nil, refuse("invalid", err)
		}
		return r, nil
	}
	if in.Place == domainplace.Selection(source.LayerGlobal) && cat.HoldsDefinition(in.Definition.String(), source.LayerLocal) {
		return nil, refuse("invalid", i18n.Errorf("web.hq.project_shadows", in.ProjectName, in.ProjectName, in.Definition))
	}
	r, err := build()
	if err != nil {
		return nil, err
	}
	return r, nil
}

func sharedAgreementStops(cat *catalog.Catalog) error {
	docs := cat.SharedAgreements()
	if len(docs) == 0 {
		return nil
	}
	return errors.New(check.SharedAgreementText(cat, docs))
}

// checkStartName is a read-only form of the operation's name precondition.
func checkStartName(in StartInput) (string, error) { return startName(in, true) }
func startName(in StartInput, checkRunning bool) (string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = in.Definition.String()
	}
	if _, err := domainname.NewTeamName(name); strings.TrimSpace(in.Name) != "" && err != nil {
		return "", &Refusal{Kind: "invalid", At: "name", Err: i18n.Errorf("error.team_name_pattern", name)}
	}
	if checkRunning && nameRunning(name, readSession(in.Port)) {
		return "", &Refusal{Kind: "conflict", At: "name", SuggestedName: in.Definition.String() + "-" + in.ProjectName, Err: words.Errorf("up.name-taken", i18n.English, name)}
	}
	return name, nil
}

func nameRunning(name string, read session) bool {
	if read.Err != nil {
		return false
	}
	running := team.RunningTeams(read.Tabs, currentTeamStates())
	prospective, _ := domainname.ParseDefinitionName(name)
	candidate := domainname.DefinitionNames(prospective)
	var known []domainname.Seen
	for _, one := range running {
		known = append(known, one.Team.Observation())
		if one.Team.String() == name {
			return true
		}
	}
	for _, agent := range read.Agents {
		if !candidate.Contains(agent.Name.String()) {
			continue
		}
		owner, _, ok := domainname.Resolve(agent.Name, known)
		if !ok || len(owner.String()) <= len(name) {
			return true
		}
	}
	return false
}

// chooseWorkspace resolves the screen's explicit choice, rejecting occupied workspaces.
func chooseWorkspace(env Environment, in WorkspaceInput, port Port) (herdr.Workspace, error) {
	h := herdr.New(portOrDefault(port))
	spaces, err := h.Workspaces()
	if err != nil {
		return herdr.Workspace{}, refuse("unavailable", err)
	}
	if label := strings.TrimSpace(in.New); label != "" {
		for _, space := range spaces {
			if space.Label == label {
				return herdr.Workspace{}, refuse("conflict", i18n.Errorf("web.hq.workspace_taken", label))
			}
		}
		space, err := h.CreateWorkspace(label, env.ProjectRoot.String())
		if err != nil {
			return herdr.Workspace{}, refuse("unavailable", err)
		}
		return space, nil
	}
	for _, space := range spaces {
		if space.ID != in.ID {
			continue
		}
		read := readSession(port)
		for _, one := range team.RunningTeams(read.Tabs, currentTeamStates()) {
			for _, tab := range read.Tabs {
				if tab.WorkspaceID == space.ID && protocol.NamesTeam(tab.Label.String(), one.Team.String()) {
					return herdr.Workspace{}, refuse("conflict", i18n.Errorf("web.hq.workspace_busy", space.Label, one.Team))
				}
			}
		}
		return space, nil
	}
	return herdr.Workspace{}, refuse("invalid", i18n.Errorf("web.hq.workspace_missing", in.ID))
}

// startCommand is the recovery command shared by startup progress and errors.
func startCommand(definition, name string) string {
	command := "hergy up " + definition
	if name != definition {
		command += " --as " + name
	}
	return command
}
func resumeCommand(definition, name string) string {
	return startCommand(definition, name) + " --resume"
}

func watcherCommand(name string, project domainplace.Project) []string {
	return []string{executable(), "turns", name, "-C", project.String(), "--lang", i18n.HandedLanguage()}
}

// WorkspaceInfo is the selected workspace as an operation result.
type WorkspaceInfo herdr.Workspace
