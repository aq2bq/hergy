package ops

import (
	"time"

	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

func witnessedTurnExits(snapshot host.RexTurnSnapshot) []staffing.AgentExited {
	launch := snapshot.Run.Staffing()
	var exits []staffing.AgentExited
	for _, observation := range snapshot.Recovery {
		if observation.Presence != recovery.Exited {
			continue
		}
		if exit, ok := launch.ObserveAgentExit(observation.Agent); ok {
			exits = append(exits, exit)
		}
	}
	return exits
}

func (w *turnWatcher) observeTurnExits(exits []staffing.AgentExited) bool {
	changed := false
	for _, exit := range exits {
		changed = w.model.ObserveExit(exit) || changed
	}
	return changed
}

func (w *turnWatcher) settleTurnExits(run runningstate.State, at time.Time) bool {
	if w.recovery == nil {
		return false
	}
	// A previously witnessed exit survives loss of the pane reading and
	// watcher restart. Staffing still has to recognize the same invocation.
	launch := run.Staffing()
	changed := false
	for _, ref := range w.model.UnsettledExits() {
		exit, ok := launch.ObserveAgentExit(ref)
		if !ok {
			continue
		}
		if disposition, ok := w.recovery.watch.Record.ExitDisposition(exit); ok {
			changed = w.model.SettleExit(disposition, at) || changed
		}
	}
	return changed
}
