package ops

import (
	"context"
	"os"

	"golang.org/x/sys/unix"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/aq2bq/hergy/internal/words"
)

func terminalForUp(ctx context.Context, in StartInput) (host.Start, error) {
	if destination, ok := in.Destination.(place.ExistingRexSession); ok {
		return host.InSession(ctx, string(destination))
	}
	if leader, err := unix.Getsid(0); err == nil && leader > 0 {
		if start, err := host.OnRex(ctx, os.Getenv("REX_BLOCK"), leader); err == nil {
			return start, nil
		}
	}
	return host.Start{}, words.Errorf("runtime.managed-pane", i18n.English)
}

// CurrentPane is the block ID inherited from Rex.
func CurrentPane() name.PaneID {
	block, err := rexid.ParseBlock(os.Getenv("REX_BLOCK"))
	if err != nil {
		return ""
	}
	return name.PaneID(block.String())
}
