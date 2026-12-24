package statefile

import (
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// CompletePendingCleanup rechecks ownership and closes the old pane under the
// generation lock. Only a successful close settles the recorded replacement.
func (s Store) CompletePendingCleanup(team name.TeamName, cleanup staffing.PendingCleanup, closeOld func() (bool, error)) (bool, error) {
	settled := false
	err := s.WithGeneration(team, cleanup.Current.Member.Launch, func(state Reading) error {
		launch := state.Staffing()
		if !launch.OwnsPendingCleanup(cleanup) {
			return nil
		}
		closed, err := closeOld()
		if err != nil || !closed {
			return err
		}
		if _, err := launch.ReplacementClosed(cleanup.Current, staffing.Closed); err != nil {
			return err
		}
		if err := s.writeLaunch(team, launch); err != nil {
			return err
		}
		settled = true
		return nil
	})
	return settled, err
}
