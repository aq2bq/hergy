package app

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/statefile"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func readTurnRun(name domainname.InstanceName) (staffingfile.Reading, error) {
	store, err := staffingfile.Open()
	if err != nil {
		return staffingfile.Reading{}, err
	}
	run, _, err := store.Read(name)
	return run, err
}

// Closing a worker establishes only that worker's absence. The watcher owns
// the complete roster; other parties may be live before their hire is recorded.
func forgetDownWorker(in DownInput, worker *staffingrex.DownWorker) error {
	dir, err := statefile.DefaultDir()
	if err != nil {
		return err
	}
	path := turnfile.Path(dir, worker.Instance.String())
	model, legacy, err := turnfile.ReadInstance(path)
	if err != nil {
		return err
	}
	at := operationTime(in.Now)
	if model != nil {
		if model.RemoveWorker(worker.Plan, at) {
			return turnfile.Write(path, worker.Instance.String(), model)
		}
		return nil
	}
	if legacy != nil && legacy.RemoveMember(worker.Short.String(), at) {
		return turnfile.WriteLegacy(path, legacy)
	}
	return nil
}
