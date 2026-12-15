package ops

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/launcher"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/words"
)

func operationTime(now func() time.Time) time.Time {
	if now != nil {
		return now()
	}
	return time.Now()
}

func launchFacts(env Environment, r *Resolved, workspace runningstate.Workspace, now func() time.Time) runningstate.Launch {
	launch := runningstate.Launch{Definition: r.Team.Definition.Name, Project: env.ProjectRoot,
		Layer: domainplace.Selection(r.Team.Definition.Layer), TeamYAML: r.Team.Definition.TeamYAML.Project(),
		Workspace: workspace, StartedAt: operationTime(now), Executable: executable(), Lang: i18n.HandedLanguage()}
	for _, worker := range r.Team.Definition.Graph.Workers {
		p, ok := r.Profiles[worker.Profile]
		if !ok {
			continue
		}
		launch.Workers = append(launch.Workers, runningstate.WorkerDefinition{
			From: worker.From, Purpose: worker.Purpose.String(), Profile: worker.Profile,
			Start: runningstate.StartFingerprint(p.Kind, p.Args), Env: runningstate.EnvFingerprint(p.Env)})
	}
	return launch
}

func receiveRunningState(r *Resolved, command string, members []definition.Start, now func() time.Time, started, created func(string) bool) error {
	if len(members) == 0 {
		return nil
	}
	store, err := runningstate.Open()
	if err != nil {
		return err
	}
	// Read no rules and create no state for teams that predate this store.
	if _, exists, err := store.Read(r.ModelTeamName()); err != nil || !exists {
		return err
	}
	at := operationTime(now)
	var receipts, restarts, resends []runningstate.Receipt
	for i := range members {
		member := &members[i]
		receipt := runningstate.Receipt{Name: member.Name.String(), Short: member.Short.String(),
			Prompt: member.Prompt, Command: command, Time: at, Executable: executable(), Lang: i18n.HandedLanguage(),
			Start: runningstate.StartFingerprint(member.Kind, member.Args), Env: runningstate.EnvFingerprint(member.Env)}
		for _, doc := range member.Documents {
			receipt.Docs = append(receipt.Docs, runningstate.Doc{Path: doc.Doc.Path, Layer: doc.Doc.Layer, Text: doc.Text})
		}
		switch {
		case !started(member.Name.String()):
			resends = append(resends, receipt)
		case created(member.Name.String()):
			receipts = append(receipts, receipt)
		default:
			restarts = append(restarts, receipt)
		}
	}
	if err := store.Receive(r.ModelTeamName(), r.generation, receipts); err != nil {
		return err
	}
	if err := store.Restart(r.ModelTeamName(), r.generation, restarts); err != nil {
		return err
	}
	return store.Resend(r.ModelTeamName(), r.generation, resends)
}

func hireRunningState(r *Resolved, worker definition.Start, now func() time.Time) error {
	store, err := runningstate.Open()
	if err != nil {
		return err
	}
	workerName, _ := domainname.ParseWorkerName(worker.Short.String())
	return store.Hire(r.ModelTeamName(), r.generation, runningstate.Worker{Name: worker.Name.String(), From: worker.From.String(),
		Purpose: worker.Purpose, Tab: r.ModelTeamName().WorkerTab(workerName).String(), Time: operationTime(now)})
}

func runningStateWarning(err error) string {
	if err != nil {
		return i18n.Tf("state.not_recorded", err)
	}
	return ""
}

// prepareRunningState installs the start operation's write at the launcher's
// workspace boundary; cleanup removes it only if no tab was created.
func prepareRunningState(ctx context.Context, l *launcher.Launcher, start host.Start, in StartInput, r *Resolved, workspace WorkspaceInfo) func(bool) {
	store, stateErr := runningstate.Open()
	began := false
	l.BeforeBoot(func(id, label string) (terminal.Driver, error) {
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
		if previous.Generation().String() != "" {
			running, err := discoverTeams(ctx, in.Port, r.Team.Name.String())
			if err != nil {
				return nil, err
			}
			if len(running) > 0 {
				return nil, words.Errorf("up.name-taken", i18n.English, r.Team.Name.String())
			}
		}
		facts := launchFacts(in.Env, r, runningstate.Workspace{ID: id, Label: label}, in.Now)
		driver, gen, err := start.Begin(store, r.ModelTeamName(), facts, previous.Generation())
		if err != nil {
			return nil, words.Errorf("up.state-unavailable", i18n.English, err)
		}
		r.generation, began = gen, true
		return driver, nil
	})
	return func(keepRun bool) {
		if !began {
			return
		}
		if keepRun && l.CreatedTeamTab() {
			warning(in.Observe, runningStateWarning(store.Publish(r.ModelTeamName(), r.generation)))
			return
		}
		warning(in.Observe, runningStateWarning(store.EndGeneration(r.ModelTeamName(), r.generation)))
	}
}
