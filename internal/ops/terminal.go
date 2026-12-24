package ops

import (
	"context"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"

	"github.com/aq2bq/hergy/internal/words"
)

func terminalForUp(ctx context.Context, in StartInput) (rexdriver.Start, error) {
	if destination, ok := in.Destination.(place.ExistingRexSession); ok {
		return rexdriver.InSession(ctx, string(destination))
	}
	if start, err := rexdriver.AttachedStart(ctx); err == nil {
		return start, nil
	}
	return rexdriver.Start{}, words.Errorf("runtime.managed-pane", i18n.English)
}

// CurrentPane is the block ID inherited from Rex.
func CurrentPane() name.PaneID { return staffingrex.CallerPane() }
