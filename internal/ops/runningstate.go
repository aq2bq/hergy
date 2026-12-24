package ops

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/ops/internal/host"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/launcher"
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
	if len(members) == 0 {
		return nil
	}
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	// Read no rules and create no state for teams that predate this store.
	if _, exists, err := store.Read(r.ModelTeamName()); err != nil || !exists {
		return err
	}
	at := operationTime(now)
	var receipts, restarts, resends []staffingfile.Receipt
	for i := range members {
		member := &members[i]
		receipt := staffingfile.Receipt{Name: member.Name.String(), Short: member.Short.String(),
			Prompt: member.Prompt, Command: command, Time: at, Executable: executable(), Lang: i18n.HandedLanguage(),
			Start: staffingfile.StartFingerprint(member.Kind.String(), member.Args), Env: staffingfile.EnvFingerprint(member.Env)}
		for _, doc := range member.Documents {
			receipt.Docs = append(receipt.Docs, staffingfile.Doc{Path: doc.Doc.Path, Layer: doc.Doc.Layer, Text: doc.Text})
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

func hireRunningState(r *Resolved, worker staffing.MemberStart, now func() time.Time) error {
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	workerName, _ := domainname.ParseWorkerName(worker.Short.String())
	return store.Hire(r.ModelTeamName(), r.generation, staffingfile.Worker{Name: worker.Name.String(), From: worker.From.String(),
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
func prepareRunningState(ctx context.Context, l *launcher.Launcher, start host.Start, in StartInput, r *Resolved, workspace WorkspaceInfo) func(staffing.StartupResult) {
	store, stateErr := staffingfile.Open()
	began := false
	l.BeforeBoot(func(id, label string) (*host.Rex, error) {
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
			if err := checkStartNameAvailable(ctx, in, r); err != nil {
				return nil, err
			}
		}
		facts := launchFacts(in.Env, r, staffingfile.Workspace{ID: id, Label: label}, in.Now)
		driver, gen, err := start.Begin(store, r.ModelTeamName(), facts, previous.Generation())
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
