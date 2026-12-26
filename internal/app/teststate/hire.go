package teststate

import (
	"fmt"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// Worker is a hire in a registered test run.
type Worker staffingfile.Worker

// Hire adds a worker with the current generation, including for CLI tests that
// cannot import ops/internal/runningstate directly. It never creates a run.
func Hire(teamInstance string, worker Worker) error {
	if err := requireStateHome(); err != nil {
		return err
	}
	name, err := domainname.ParseInstanceName(teamInstance)
	if err != nil {
		return err
	}
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	state, exists, err := store.Read(name)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("test run %s does not exist", teamInstance)
	}
	return store.Hire(name, state.Generation(), staffingfile.Worker(worker))
}
