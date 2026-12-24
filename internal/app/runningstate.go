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
	launch := staffingfile.LaunchInputs{Definition: r.Team.Definition.Name, Project: env.ProjectRoot,
		Layer: domainplace.Selection(r.Team.Definition.Layer), TeamYAML: r.Team.Definition.TeamYAML.Project(),
		Workspace: workspace, StartedAt: operationTime(now), Executable: executable(), Lang: i18n.HandedLanguage()}
	for _, worker := range r.Team.Definition.Graph.Workers {
		p, ok := r.Profiles[worker.Profile]
		if !ok {
			continue
		}
		launch.Workers = append(launch.Workers, staffingfile.WorkerDefinition{
			From: worker.From, Purpose: worker.Purpose.String(), Profile: worker.Profile,
			Start: staffingfile.StartFingerprint(p.Kind, p.Args), Env: staffingfile.EnvFingerprint(p.Env)})
	}
	return launch
}

func receiveRunningState(r *Resolved, command string, members []staffing.MemberStart, now func() time.Time, started, created func(string) bool) error {
	return staffingfile.SaveConfirmedPrompts(r.ModelTeamName(), r.generation, members, staffingfile.Confirmation{
		Command: command, Executable: executable(), Language: i18n.HandedLanguage(),
		Now: func() time.Time { return operationTime(now) }, Started: started, CreatedPane: created,
	})
}

func hireRunningState(r *Resolved, worker staffing.MemberStart, now func() time.Time) error {
	return staffingfile.SaveHire(r.ModelTeamName(), r.generation, worker, func() time.Time { return operationTime(now) })
}

func runningStateWarning(err error) string {
	if err != nil {
		return i18n.Tf("state.not_recorded", err)
	}
	return ""
}

// prepareRunningState installs the start operation's write at the launcher's
// workspace boundary; cleanup removes it only if no tab was created.
func prepareRunningState(ctx context.Context, l *launcher.Launcher, start rexdriver.Start, in StartInput, r *Resolved, workspace WorkspaceInfo) func(staffing.StartupResult) {
	store, stateErr := staffingfile.Open()
	began := false
	l.BeforeBoot(func(id, label string) (launcher.Terminal, error) {
		if stateErr != nil {
			return nil, words.Errorf("up.state-unavailable", i18n.English, stateErr)
		}
		if label == "" {
			label = workspace.Label
		}
		previous, _, err := store.Read(r.ModelTeamName())
		if err != nil {
			return nil, words.Errorf("up.state-unavailable", i18n.English, err)
		}
		result, err := checkRegisteredStartName(ctx, in, r, previous.Staffing())
		if err != nil {
			return nil, err
		}
		facts := launchFacts(in.Env, r, staffingfile.Workspace{ID: id, Label: label}, in.Now)
		driver, gen, err := start.Begin(store, r.ModelTeamName(), facts, previous.Generation(), result)
		if errors.Is(err, staffingfile.ErrReserved) {
			current, _, readErr := store.ReadLaunch(r.ModelTeamName())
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
		return driver, nil
	})
	return func(result staffing.StartupResult) {
		if !began {
			return
		}
		if l.CreatedTeamTab() {
			warning(in.Observe, runningStateWarning(store.PublishStartup(r.ModelTeamName(), r.generation, result)))
			return
		}
		warning(in.Observe, runningStateWarning(store.EndGeneration(r.ModelTeamName(), r.generation)))
	}
}
