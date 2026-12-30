package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/settings/catalog"

	"github.com/aq2bq/hergy/internal/display"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings/check"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"

	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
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

// StartInput is a team instance start, shared by CLI and screens.
type StartInput struct {
	startrequest.Request
	Locks            *staffing.OperationLocks
	Env              environment.Env
	Place            domainplace.Selection
	RemoteDir, Lang  string
	ProjectName      string
	Command          string
	ReportRexResume  bool
	keepNewWorkspace bool
	Observe          func(Event)
	Now              func() time.Time
}

// StartPlan is published only once all start preconditions hold and the start
// lock is owned. The operation retains that lock until boot and recording end.
type StartPlan struct {
	Resolved  *Resolved
	Workspace WorkspaceInfo
	Command   string
	parent    staffing.Run
}

// StartInstance owns template checks, its start lock, name collision checking,
// workspace selection, boot, cancellation and the confirmed-recipient record.
func StartInstance(ctx context.Context, in StartInput) (*Plan, error) {
	rex, isRex := in.Destination.(domainplace.RexSession)
	if isRex && rex.Server() != "" {
		if in.Parent.String() != "" {
			return nil, i18n.Errorf("up.parent.local_only")
		}
		return nil, startInNewRexSession(ctx, in, rex, nil)
	}
	r, err := resolveStart(in)
	if err != nil {
		return nil, err
	}
	in.Template = r.Instance.Template.Name
	if isRex && !in.Dry && !in.keepNewWorkspace && in.Parent.String() == "" {
		return nil, startInNewRexSession(ctx, in, rex, r)
	}
	return startHere(ctx, in, r)
}

func startHere(ctx context.Context, in StartInput, r *Resolved) (*Plan, error) {
	command := startCommand(in.Template.String(), r.Instance.Name.String())
	if in.Resume {
		command = resumeCommand(in.Template.String(), r.Instance.Name.String())
	}
	plan := &Plan{Resolved: r, Members: r.Starts, Mode: "boot", Next: strings.TrimPrefix(command, "hergy ")}
	if in.Dry {
		err := prepareResume(ctx, in, plan)
		plan.Members = PreviewInstructions(plan.Members, in.Parent)
		if in.ReportRexResume && err == nil {
			checkPlannedRexResume(ctx, plan)
		}
		return plan, err
	}
	release, err := source.LockTeamStart(r.Instance.Template.TeamYAML.String())
	if err != nil {
		return nil, refuse("conflict", i18n.Errorf("web.rename.busy"))
	}
	defer release()
	r, err = resolveStart(in)
	if err != nil {
		return nil, err
	}
	plan.Resolved, plan.Members = r, r.Starts
	child, releaseOperation, err := in.Locks.Acquire(ctx, []string{r.Instance.Name.String()})
	if err != nil {
		return nil, operationRefusal(err)
	}
	defer releaseOperation()
	ctx = child
	if err := prepareResume(ctx, in, plan); err != nil {
		return plan, err
	}
	var parent staffing.Run
	automaticSession := in.Parent.String() != "" && in.Destination == nil
	if in.Parent.String() != "" {
		parent, err = startParentRun(ctx, in.Parent, r.ModelInstanceName())
		if err != nil {
			return nil, err
		}
		if automaticSession {
			in.Destination = domainplace.NewRexSession(r.Instance.Name.String(), "")
		}
	}
	var start rexdriver.Start
	var workspace staffingrex.Workspace
	if in.Destination == nil {
		start, err = terminalForUp(ctx, in)
		if err != nil {
			return nil, err
		}
	}
	if err := checkStartNameAvailable(ctx, in, r); err != nil {
		return nil, err
	}
	if in.Destination != nil {
		workspace, err = chooseWorkspace(ctx, in.Env, in.Destination, automaticSession)
		if err != nil {
			return nil, err
		}
		in.Destination = domainplace.ExistingRexSession(workspace.ID)
		start, err = terminalForUp(ctx, in)
		if err != nil {
			return nil, err
		}
	}
	if in.Command != "" {
		command = in.Command
	}
	launch := StartPlan{Resolved: r, Workspace: WorkspaceInfo(workspace), Command: command, parent: parent}
	if in.ReportRexResume {
		plan.Members = PreviewInstructions(plan.Members, in.Parent)
		checkPlannedRexResume(ctx, plan)
	}
	return plan, bootHere(ctx, in, plan, launch, start)
}

// PreviewInstructions resolves what a launch would pass without creating any files.
func PreviewInstructions(members []staffing.MemberStart, parent domainname.InstanceName) []staffing.MemberStart {
	members = slices.Clone(members)
	lang := i18n.HandedLanguage()
	for i := range members {
		member := &members[i]
		if parent.String() != "" {
			*member = withParentPrompt(*member, parent, lang)
		}
		staffingrex.PrepareInstructions(member, member.Prompt, lang)
	}
	return members
}

func bootHere(ctx context.Context, in StartInput, plan *Plan, launch StartPlan, start rexdriver.Start) error {
	r, command, workspace := launch.Resolved, launch.Command, launch.Workspace
	emit(in.Observe, Event{Start: &launch})
	emit(in.Observe, Event{Plan: plan})
	for _, note := range display.SignalNotes(r.Starts) {
		emit(in.Observe, Event{Text: note})
	}
	emit(in.Observe, Event{Text: pluginNote()})
	var warnings recordingWarnings
	recording := promptRecording(r, launchlog.CommandUp, in.Now, &warnings)
	l := launcher.OnBoot(r.Starts, r.Instance.Name.Observation(), in.Env.ProjectRoot, start, in.Timeout, recording)
	l.WithContext(ctx)
	l.WithWatcher(watcherCommand(r.Instance.Name.String(), in.Env.ProjectRoot))
	l.Observe(observeLauncher(in.Observe))
	l.WithSessions(startSessionRecorder(r, in.Now, in.Observe))
	defer warnings.emit(in.Observe)
	finishState := prepareRunningState(ctx, l, start, in, r, workspace, launch.parent)
	startupResult := staffing.StartupPartial
	defer func() { warnings.stateFailed(finishState(startupResult)) }()

	transform := func(err error) error {
		if launcher.IsUndelivered(err) {
			return err
		}
		f := l.Failure(err)
		project := in.ProjectName
		if project == "" {
			project = filepath.Base(in.Env.ProjectRoot.String())
		}
		return &display.LaunchFailure{Failed: f, Project: project, Command: display.FailedStartCommand(f, r.Instance.Name.String(), command)}
	}
	observe := startFailureObserver(in.Observe)
	err := execute(ctx, l, observe, transform, func() error {
		if in.Destination == nil {
			return l.Boot(command)
		}
		return l.BootIn(workspace.ID, command)
	})
	switch {
	case errors.Is(err, context.Canceled):
		startupResult = staffing.StartupCancelled
	case err == nil:
		startupResult = staffing.StartupComplete
	}
	if ctx.Err() == nil && (err == nil || launcher.IsUndelivered(err)) {
		label := workspace.Label
		if label == "" {
			label = l.WorkspaceLabel()
		}
		warnings.launchFailed(recordReceivedLaunch(in.Env, r, launchlog.CommandUp, r.Starts, l, launchlog.Workspace{Label: label, ID: l.WorkspaceID()}))
		warning(in.Observe, unlistedProjectNote(in.Env))
	}
	return err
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
	if in.Template.String() == "" {
		def, err := cat.Template("", layer)
		if err != nil {
			return nil, refuse("invalid", err)
		}
		in.Template = def.Name
	}
	name, err := startName(in)
	if err != nil {
		return nil, err
	}
	build := func() (*Resolved, error) {
		def, err := cat.Template(in.Template.String(), layer)
		if err != nil {
			return nil, refuse("invalid", err)
		}
		r, err := BuildResolved(cat, in.Env.ProjectRoot, def, name)
		if err != nil {
			return nil, refuse("invalid", err)
		}
		return r, nil
	}
	if in.Place == domainplace.Selection(source.LayerGlobal) && cat.HoldsTemplate(in.Template.String(), source.LayerLocal) {
		return nil, refuse("invalid", i18n.Errorf("web.hq.project_shadows", in.ProjectName, in.ProjectName, in.Template))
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

func startName(in StartInput) (string, error) {
	name, err := (staffing.LaunchNaming{Template: in.Template.String()}).Resolve(in.Name)
	if err != nil {
		return "", &Refusal{Kind: "invalid", At: "name", Err: i18n.Errorf("error.team_name_pattern", name)}
	}
	return name, nil
}

func checkStartNameAvailable(ctx context.Context, in StartInput, r *Resolved) error {
	store, err := staffingfile.Open()
	if err != nil {
		return refuse("unavailable", err)
	}
	saved, _, err := store.Read(r.ModelInstanceName())
	if err != nil {
		return refuse("unavailable", err)
	}
	_, err = checkRegisteredStartName(ctx, in, r, saved.Staffing())
	return err
}

func checkRegisteredStartName(ctx context.Context, in StartInput, r *Resolved, launch *staffing.Launch) (staffing.LaunchDown, error) {
	if launch == nil {
		return staffing.LaunchDown{}, nil
	}
	if launch.Reserved() {
		return staffing.LaunchDown{}, reservedStartName(r)
	}
	driver, err := rexdriver.OpenLaunch(ctx, launch)
	if err != nil {
		return staffing.LaunchDown{}, refuse("unavailable", err)
	}
	plan, panes, err := driver.LaunchPaneLocations()
	if err != nil {
		return staffing.LaunchDown{}, refuse("unavailable", err)
	}
	if len(panes) != 0 {
		return staffing.LaunchDown{}, occupiedStartName(in, r)
	}
	result, _ := plan.CheckClosed(nil, time.Time{}, time.Time{})
	return result, nil
}

func occupiedStartName(in StartInput, r *Resolved) error {
	return &Refusal{Kind: "conflict", At: "name", SuggestedName: (staffing.LaunchNaming{Template: in.Template.String()}).Alternative(in.ProjectName), Err: words.Errorf("up.name-taken", i18n.English, r.Instance.Name.String())}
}

func reservedStartName(r *Resolved) error {
	return &Refusal{Kind: "conflict", At: "name", Err: i18n.Errorf("up.name_reserved", r.Instance.Name.String(), r.Instance.Name.String())}
}

// chooseWorkspace resolves the screen's explicit Rex session choice.
func chooseWorkspace(ctx context.Context, env environment.Env, destination domainplace.StartDestination, automatic bool) (staffingrex.Workspace, error) {
	read := discoverSession(ctx, "")
	if read.Err != nil {
		return staffingrex.Workspace{}, refuse("unavailable", read.Err)
	}
	spaces := read.Workspaces
	if newSession, ok := destination.(domainplace.RexSession); ok {
		label := newSession.Label()
		used := make(map[string]bool, len(spaces))
		for _, space := range spaces {
			used[space.Label] = true
		}
		if used[label] && !automatic {
			return staffingrex.Workspace{}, refuse("conflict", i18n.Errorf("web.hq.workspace_taken", label))
		}
		for suffix := 2; used[label]; suffix++ {
			label = newSession.Label() + "-" + strconv.Itoa(suffix)
		}
		space, err := rexdriver.CreateSession(ctx, label, env.ProjectRoot.String())
		if err != nil {
			return staffingrex.Workspace{}, refuse("unavailable", err)
		}
		return space, nil
	}
	id, _ := destination.(domainplace.ExistingRexSession)
	for _, space := range spaces {
		if space.ID != string(id) {
			continue
		}
		if run, occupied := staffingrex.RunInWorkspace(read.Runs, space.ID); occupied {
			return staffingrex.Workspace{}, refuse("conflict", i18n.Errorf("web.hq.workspace_busy", space.Label, run.Instance))
		}
		return space, nil
	}
	return staffingrex.Workspace{}, refuse("invalid", i18n.Errorf("web.hq.workspace_missing", id))
}

// startCommand is the recovery command shared by startup progress and errors.
func startCommand(template, name string) string {
	return display.StartCommand(template, name)
}

func resumeCommand(template, name string) string {
	return startCommand(template, name) + " --resume"
}

func watcherCommand(name string, project domainplace.Project) []string {
	return []string{executable(), "turns", name, "-C", project.String(), "--lang", i18n.HandedLanguage()}
}

func watcherRule(bin string) rexrules.Rule {
	return rexrules.Rule{
		Name: "hergy-turns", Detect: true,
		Command: []rexrules.Word{rexrules.Literal(bin), rexrules.Literal("turns"), rexrules.Name()},
		Flags:   rexrules.Keep("-C --lang", ""),
	}
}

// WorkspaceInfo is the selected workspace as an operation result.
type WorkspaceInfo staffingrex.Workspace
