// Package rexadapter translates terminal observations into turn-taking input.
package rexadapter

import (
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func readiness(status rexclient.Status) turntaking.Readiness {
	switch status {
	case rexclient.StatusWorking:
		return turntaking.Working
	case rexclient.StatusBlocked:
		return turntaking.WaitingForPermission
	case rexclient.StatusIdle:
		return turntaking.Idle
	case rexclient.StatusDone:
		return turntaking.Done
	case rexclient.StatusAbsent, rexclient.StatusUnknown, rexclient.StatusError:
		// None establishes a watcher stop or allows boxed input.
		return turntaking.Unknown
	}
	return turntaking.Unknown
}

// ReadPane combines an invocation identity with the status reported by Rex.
func ReadPane(ref staffing.AgentRef, status rexclient.Status, seq int, reportedAt time.Time, reportsDone bool) turntaking.PaneReading {
	return turntaking.PaneReading{Agent: ref, Readiness: readiness(status), Sequence: seq, ReportedAt: reportedAt, ReportsDone: reportsDone}
}

// ScreenObservation supplies the Readiness used by the status screen clock.
func ScreenObservation(status rexclient.Status, prior turntaking.ScreenReading, hash string, live bool, at time.Time) (turntaking.ScreenReading, *int) {
	return prior.ObserveScreen(hash, live, readiness(status), at)
}

// ActivityState adapts a live Rex status to the Activity judgement.
func ActivityState(status rexclient.Status) turntaking.ActivityState {
	return readiness(status).ActivityState()
}
