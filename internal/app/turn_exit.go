package app

import (
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

func witnessedTurnExits(snapshot turnObservation) []staffing.AgentExited {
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
		changed = w.watch.Team().ObserveExit(exit) || changed
	}
	return changed
}

func (w *turnWatcher) settleTurnExits(launch *staffing.Launch, at time.Time) bool {
	if w.recovery == nil {
		return false
	}
	// A previously witnessed exit survives loss of the pane reading and
	// watcher restart. Staffing still has to recognize the same invocation.
	changed := false
	for _, ref := range w.watch.Team().UnsettledExits() {
		exit, ok := launch.ObserveAgentExit(ref)
		if !ok {
			continue
		}
		if disposition, ok := w.recovery.watch.Record.ExitDisposition(exit); ok {
			changed = w.watch.Team().SettleExit(disposition, at) || changed
		}
	}
	return changed
}
