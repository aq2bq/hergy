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
		// None establishes that the agent stopped or can receive boxed input.
		return turntaking.Unknown
	}
	return turntaking.Unknown
}

// ReadPane combines an invocation identity with the status reported by Rex.
func ReadPane(ref staffing.AgentRef, status rexclient.Status, seq int, reportedAt time.Time, reportsDone bool) turntaking.PaneReading {
	return turntaking.PaneReading{Agent: ref, Readiness: readiness(status), Sequence: seq, ReportedAt: reportedAt, ReportsDone: reportsDone}
}
