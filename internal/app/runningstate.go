package app

import (
	"context"
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/staffing"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/words"
)

func operationTime(now func() time.Time) time.Time {
	if now != nil {
		return now()
	}
	return time.Now()
}

func launchFacts(env environment.Env, r *Resolved, workspace staffingfile.Workspace, now func() time.Time) staffingfile.LaunchInputs {
	launch := staffingfile.LaunchInputs{Template: r.Instance.Template.Name, Project: env.ProjectRoot,
		Layer: domainplace.Selection(r.Instance.Template.Layer), TeamYAML: r.Instance.Template.TeamYAML.Project(),
		Workspace: workspace, StartedAt: operationTime(now), Executable: executable(), Lang: i18n.HandedLanguage()}
	for _, worker := range r.workerProfiles {
		launch.Workers = append(launch.Workers, staffingfile.WorkerTemplate(worker))
	}
	return launch
}

type recordingWarnings struct {
	state, launch, relations error
}

func (w *recordingWarnings) stateFailed(err error) {
	if w.state == nil {
		w.state = err
	}
}

func (w *recordingWarnings) launchFailed(err error) {
	if w.launch == nil {
		w.launch = err
	}
}

func (w *recordingWarnings) relationsFailed(err error) {
	if w.relations == nil {
		w.relations = err
	}
}

func (w *recordingWarnings) emit(observe func(Event)) {
	if w.state != nil {
		warning(observe, i18n.Tf("state.not_recorded", w.state))
	}
	if w.launch != nil {
		warning(observe, i18n.Tf("launch.not_recorded", w.launch))
	}
	if w.relations != nil {
		warning(observe, relationWarning(w.relations))
	}
}

func promptRecording(r *Resolved, command string, now func() time.Time, warnings *recordingWarnings) launcher.PromptRecording {
	lang := i18n.HandedLanguage()
	return launcher.PromptRecording{
		Render:  teamPrompt(r, lang, warnings),
		Command: command, Executable: executable(), Lang: lang,
		Now: func() time.Time { return operationTime(now) }, SaveFailed: warnings.stateFailed,
	}
}

// prepareRunningState installs the start operation's write at the launcher's
// workspace boundary; cleanup removes it only if no tab was created.
func prepareRunningState(ctx context.Context, l *launcher.Launcher, start rexdriver.Start, in StartInput, r *Resolved, workspace WorkspaceInfo, parent staffing.Run) func(staffing.StartupResult) error {
	store, stateErr := staffingfile.Open()
	began, linked := false, false
	l.BeforeBoot(func(id, label string) (launcher.Terminal, error) {
		if stateErr != nil {
			return nil, words.Errorf("up.state-unavailable", i18n.English, stateErr)
		}
		if label == "" {
			label = workspace.Label
		}
		previous, _, err := store.Read(r.ModelInstanceName())
		if err != nil {
			return nil, words.Errorf("up.state-unavailable", i18n.English, err)
		}
		result, err := checkRegisteredStartName(ctx, in, r, previous.Staffing())
		if err != nil {
			return nil, err
		}
		facts := launchFacts(in.Env, r, staffingfile.Workspace{ID: id, Label: label}, in.Now)
		driver, gen, err := start.Begin(store, r.ModelInstanceName(), facts, previous.Generation(), result)
		if errors.Is(err, staffingfile.ErrReserved) {
			current, _, readErr := store.ReadLaunch(r.ModelInstanceName())
			if readErr != nil {
				return nil, words.Errorf("up.state-unavailable", i18n.English, readErr)
			}
			if current.Reserved() {
				return nil, reservedStartName(r)
			}
			return nil, occupiedStartName(in, r)
		}
		if err != nil {
			return nil, words.Errorf("up.state-unavailable", i18n.English, err)
		}
		r.generation, began = gen, true
		if parent.Launch != "" {
			child := staffing.Run{Instance: r.Instance.Name.String(), Launch: gen}
			if err := store.LinkParentForStartup(parent, child); err != nil {
				return nil, err
			}
			linked = true
		}
		return driver, nil
	})
	return func(result staffing.StartupResult) error {
		if !began {
			return nil
		}
		var relationErr error
		if linked && result != staffing.StartupComplete {
			relationErr = store.RetireStartupRelations(r.ModelInstanceName(), r.generation)
		}
		if l.CreatedInstanceTab() {
			return errors.Join(relationErr, store.PublishStartup(r.ModelInstanceName(), r.generation, result))
		}
		return errors.Join(relationErr, store.EndGeneration(r.ModelInstanceName(), r.generation))
	}
}
