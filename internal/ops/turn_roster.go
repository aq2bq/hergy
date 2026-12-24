package ops

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/screenlog"
	"github.com/aq2bq/hergy/internal/settings"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func turnRoster(graph *settings.Graph, run staffingfile.Reading) func(string) bool {
	names := map[string]bool{}
	if graph != nil {
		for _, member := range graph.Members {
			names[member.Name.String()] = true
		}
	}
	for _, worker := range run.Workers() {
		names[domainname.ShortIn(observedname.Observe(worker.Name), run.Name().Observation()).String()] = true
	}
	return func(name string) bool { return names[name] }
}

func readTurnRun(name domainname.TeamName) (staffingfile.Reading, error) {
	store, err := staffingfile.Open()
	if err != nil {
		return staffingfile.Reading{}, err
	}
	run, _, err := store.Read(name)
	return run, err
}

// Closing a worker establishes only that worker's absence. The watcher owns
// the complete roster; other parties may be live before their hire is recorded.
func forgetDownWorker(in DownInput, worker *downWorker) error {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return err
	}
	path := turnfile.Path(dir, worker.Team.String())
	model, legacy, err := turnfile.ReadTeam(path)
	if err != nil {
		return err
	}
	at := operationTime(in.Now)
	if model != nil {
		if model.RemoveWorker(worker.Plan, at) {
			return turnfile.Write(path, worker.Team.String(), model)
		}
		return nil
	}
	if legacy != nil && legacy.RemoveMember(worker.Short.String(), at) {
		return turnfile.WriteLegacy(path, legacy)
	}
	return nil
}
