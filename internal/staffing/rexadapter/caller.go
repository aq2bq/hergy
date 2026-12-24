package rexadapter

import (
	"os"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

// CallerPane reads the block ID inherited from Rex.
func CallerPane() name.PaneID {
	block, err := rexid.ParseBlock(os.Getenv("REX_BLOCK"))
	if err != nil {
		return ""
	}
	return name.PaneID(block.String())
}
