package rexadapter

import (
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
)

// PaneObservations reads a single settled Rex feed for downstream adapters.
type PaneObservations interface {
	CachedProcess(workspace string, agent staffing.AgentRef) (rexclient.Process, bool)
	ResolveBlockSession(block rexid.Block) (rexid.Session, error)
	ReadBlock(workspace, block, method string, out any) error
}
