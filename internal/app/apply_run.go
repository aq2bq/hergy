package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/display"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/staffing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
	"github.com/aq2bq/hergy/internal/words"
)

// ApplyInput requests one complete apply under a named selection policy.
type ApplyInput struct {
	Now              func() time.Time
	Env              environment.Env
	Views            []ProjectView
	read             func() session
	Selection        staffing.ApplySelectionInput
	Timeout          int
	Dry, RequirePane bool
	Observe          func(Event)
	Locks            *staffing.OperationLocks
	Accepted         func(ApplySelection)
}

// ApplyResult holds the common plan, selection, and partial-policy exit result.
type ApplyResult struct {
	Plan       DeliveryPlan
	Selection  ApplySelection
	FinalError error
}

// Applied is a confirmed member and the way its changes were applied.
type Applied struct{ Member PlannedMember }

// Apply owns selection, reservation, execution and confirmed-recipient records.
func Apply(ctx context.Context, in ApplyInput) (ApplyResult, error) {
	var out ApplyResult
	if err := sharedAgreementStops(in.Env.Catalog(source.Disk{})); err != nil {
		return out, err
	}
	var read session
	if in.read != nil {
		read = in.read()
	} else {
		read = readSession(ctx)
	}
	views := in.Views
	if views == nil {
		views = projectViews(in.Env, source.Disk{})
	}
	now := time.Now
	if in.Now != nil {
		now = in.Now
	}
	out.Plan = computeDelivery(ctx, deliveryInput{Views: views, Session: read, Now: now()})
	if !out.Plan.Apply.Rex.OK {
		return out, refuse("unavailable", errors.New(out.Plan.Apply.Rex.Text))
	}
	selection, err := selectApply(out.Plan, in.Selection)
	out.Selection = selection
	if err != nil {
		return out, err
	}
	if len(selection.Refusals) > 0 {
		return out, refuse("invalid", errors.New(strings.Join(selection.Refusals, "\n")))
	}
	out.FinalError = applyRemainingError(selection, in.Dry)
	if in.Dry {
		for i := range selection.Selected {
			previewApplyInstructions(&selection.Selected[i])
		}
		return out, nil
	}
	if len(selection.Selected) == 0 {
		return out, nil
	}
	if in.RequirePane && CurrentPane() == "" {
		return out, words.Errorf("runtime.managed-pane", i18n.English)
	}
	child, release, err := in.Locks.Acquire(ctx, selection.Instances())
	if err != nil {
		return out, operationRefusal(err)
	}
	defer release()
	ctx = child
	if in.Accepted != nil {
		in.Accepted(selection)
	}
	var warnings recordingWarnings
	defer warnings.emit(in.Observe)
	var missing []error
	for _, batch := range selection.batches() {
		err := applyGroup(ctx, in, selection, batch, &warnings)
		if err == nil {
			continue
		}
		if !launcher.IsUndelivered(err) {
			return out, err
		}
		missing = append(missing, err)
	}
	err = errors.Join(missing...)
	if err != nil {
		emit(in.Observe, Event{Failure: err})
		return out, &OperationError{Err: err}
	}
	return out, nil
}
func applyGroup(ctx context.Context, in ApplyInput, selection ApplySelection, batch staffing.ApplyBatch, warnings *recordingWarnings) error {
	group := selection.membersAt(batch.Members)
	state, err := applyInstanceState(group[0].Instance)
	if err != nil {
		return err
	}
	env, err := in.Env.AtProject(group[0].Instance.Project)
	if err != nil {
		return err
	}
	cat := env.Catalog(source.Disk{})
	r, err := buildRunningIn(cat, env.ProjectRoot, staffingrex.Running{Instance: domainname.InstanceFromObservation(group[0].Instance.Name), Template: group[0].Instance.Template, State: state}, group[0].Instance.Place.Layer())
	if err != nil {
		return err
	}
	l, err := operationLauncher(ctx, r, in.Timeout, promptRecording(r, launchlog.CommandApply, in.Now, warnings), in.Observe)
	if err != nil {
		return err
	}
	l.WithoutNextHint()
	l.WithSessions(startSessionRecorder(r, in.Now, in.Observe))
	run := func() error { return applyChanges(l, r, env, selection, batch) }
	err = run()
	if ctx.Err() != nil || errors.Is(err, launcher.ErrCancelled) || (err != nil && !launcher.IsUndelivered(err)) {
		return execute(ctx, l, in.Observe, nil, func() error { return err })
	}
	var all []staffing.MemberStart
	for _, member := range group {
		all = append(all, member.Start)
		if l.Received(member.Start.Name.String()) {
			emit(in.Observe, Event{Applied: &Applied{Member: member}})
		}
	}
	warnings.launchFailed(recordReceivedLaunch(env, r, launchlog.CommandApply, all, l, launchlog.Workspace{}))
	return err
}

// applyInstanceState checks the planned generation before resolving or touching the
// replacement's members. Building from this reading keeps the execution and its
// eventual receipt writes on that generation.
func applyInstanceState(planned RunningInstance) (staffingfile.Reading, error) {
	store, err := staffingfile.Open()
	if err != nil {
		return staffingfile.Reading{}, err
	}
	state, exists, err := store.Read(planned.state.Name())
	if err != nil {
		return staffingfile.Reading{}, err
	}
	if !exists || !state.Staffing().HoldsApplyPlan(planned.state.Staffing()) {
		return staffingfile.Reading{}, refuse("conflict", words.Errorf("apply.run-changed", i18n.English, planned.Name.String()))
	}
	return state, nil
}

func applyFix(group []PlannedMember) string {
	names := make([]string, 0, len(group))
	for _, member := range group {
		names = append(names, member.Start.Short.String())
	}
	return i18n.Tf("web.apply.command", strings.Join(names, " "))
}
func applyRemainingError(selection ApplySelection, dry bool) error {
	if len(selection.Remaining) > 0 {
		key := "apply.left_count"
		if dry {
			key = "apply.plan_left_count"
		}
		return i18n.Errorf(key, len(selection.Remaining))
	}
	if len(selection.Broken) > 0 {
		return i18n.Errorf("apply.broken_left", len(selection.Broken))
	}
	return nil
}

// projectViews reads the projects exposed by this environment.
func projectViews(env environment.Env, reader source.Reader) []ProjectView {
	cfg, err := env.ReadConfigFile()
	if err != nil {
		return []ProjectView{projectViewOf(env, reader)}
	}
	paths, present, err := cfg.ProjectPaths()
	if err != nil || !present {
		return []ProjectView{projectViewOf(env, reader)}
	}
	return projectViewsAt(paths, reader, env.AtProject)
}

func projectViewOf(env environment.Env, reader source.Reader) ProjectView {
	return ProjectView{Path: env.ProjectRoot, Name: filepath.Base(env.ProjectRoot.String()), Env: env, Cat: env.Catalog(reader)}
}

func projectViewsAt(paths []domainplace.Project, reader source.Reader, resolve func(domainplace.Project) (environment.Env, error)) []ProjectView {
	views := make([]ProjectView, 0, len(paths))
	for _, path := range paths {
		if env, err := resolve(path); err == nil {
			views = append(views, projectViewOf(env, reader))
		}
	}
	return nameProjects(views)
}

// nameProjects disambiguates equal project labels in one reading.
func nameProjects(views []ProjectView) []ProjectView {
	count := map[string]int{}
	for _, view := range views {
		count[view.Name]++
	}
	for i := range views {
		if count[views[i].Name] > 1 {
			views[i].Name = filepath.Join(filepath.Base(filepath.Dir(views[i].Path.String())), views[i].Name)
		}
	}
	return views
}

func applyChanges(l *launcher.Launcher, r *Resolved, env environment.Env, selection ApplySelection, batch staffing.ApplyBatch) error {
	var missing []error
	cat := env.Catalog(source.Disk{})
	for _, phase := range batch.Phases() {
		members := make([]staffing.MemberStart, 0, len(phase.Members))
		for _, i := range phase.Members {
			members = append(members, selection.Selected[i].Start)
		}
		var err error
		switch phase.Kind {
		case staffing.ApplyResend:
			err = l.Reprompt(members, resendPreambles(cat, env.ProjectRoot, r, members))
		case staffing.ApplyRewrite:
			for _, i := range phase.Members {
				planned := selection.Selected[i]
				agent, ok := planned.Instance.state.Staffing().Agent(planned.Start.Name.String())
				if !ok {
					return staffing.ErrRunChanged
				}
				if err := l.RewriteInstructions(planned.Start, agent.Ref); err != nil {
					return fmt.Errorf("update system instructions for %s: %w", planned.Start.Name, err)
				}
			}
		case staffing.ApplyPlace:
			err = l.ApplyPlacements(members, CurrentPane(), resendPreambles(cat, env.ProjectRoot, r, members))
		}
		if err == nil {
			continue
		}
		if launcher.IsUndelivered(err) {
			missing = append(missing, err)
			continue
		}
		if phase.Kind == staffing.ApplyResend || errors.Is(err, launcher.ErrCancelled) {
			return err
		}
		f := l.Failure(display.StaffingError(err))
		if f.Member == "" && f.Panes == 0 {
			return err
		}
		group := selection.membersAt(batch.Members)
		return &display.LaunchFailure{Failed: f, Project: group[0].Instance.ProjectName, Command: applyFix(group)}
	}
	return errors.Join(missing...)
}
