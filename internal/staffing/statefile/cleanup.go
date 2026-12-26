package statefile

import (
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// CompletePendingCleanup rechecks ownership and closes the old pane under the
// generation lock. Only a successful close settles the recorded replacement.
func (s Store) CompletePendingCleanup(teamInstance name.InstanceName, cleanup staffing.PendingCleanup, closeOld func() (staffing.PaneCloseResult, error)) (bool, error) {
	settled := false
	err := s.WithGeneration(teamInstance, cleanup.Current.Member.Launch, func(state Reading) error {
		launch := state.Staffing()
		if !launch.OwnsPendingCleanup(cleanup) {
			return nil
		}
		result, err := closeOld()
		if err != nil {
			return err
		}
		done, err := launch.SettlePendingCleanup(cleanup, result)
		if err != nil || !done {
			return err
		}
		if err := s.writeLaunch(teamInstance, launch); err != nil {
			return err
		}
		settled = true
		return nil
	})
	return settled, err
}
