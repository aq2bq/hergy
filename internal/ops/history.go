package ops

import (
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
)

// readLaunchRecords reads the machine's history, oldest first.
func readLaunchRecords() ([]launchlog.Record, error) {
	log, err := launchlog.Open()
	if err != nil {
		return nil, err
	}
	return log.Read()
}
