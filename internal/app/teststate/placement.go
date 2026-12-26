package teststate

import (
	"fmt"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

// PlaceRex records a block placement for an existing fixture run.
func PlaceRex(teamInstance, label string, kind agentkind.Kind, windowID, blockID string) error {
	if err := requireStateHome(); err != nil {
		return err
	}
	teamName, err := name.ParseInstanceName(teamInstance)
	if err != nil {
		return err
	}
	window, err := rexid.ParseWindow(windowID)
	if err != nil {
		return err
	}
	block, err := rexid.ParseBlock(blockID)
	if err != nil {
		return err
	}
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	run, exists, err := store.Read(teamName)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("test run %s does not exist", teamInstance)
	}
	attempt, err := store.NewRexAttempt(teamName, run.Generation(), label, kind)
	if err != nil {
		return err
	}
	return store.PlaceRexAttempt(teamName, run.Generation(), attempt, window, block)
}
