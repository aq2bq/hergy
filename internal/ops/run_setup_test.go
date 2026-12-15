package ops

import (
	"time"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
)

func beginRunningState(store runningstate.Store, env Environment, r *Resolved, workspace runningstate.Workspace, now func() time.Time) (runningstate.Generation, error) {
	return store.Begin(r.ModelTeamName(), launchFacts(env, r, workspace, now))
}
