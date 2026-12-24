// Package rexadapter translates terminal observations into turn-taking input.
package rexadapter

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func Readiness(status string) turntaking.Readiness {
	switch status {
	case "working":
		return turntaking.Working
	case "blocked":
		return turntaking.WaitingForPermission
	case "idle":
		return turntaking.Idle
	case "done":
		return turntaking.Done
	default:
		return turntaking.Unknown
	}
}

func ReadPane(ref staffing.AgentRef, status string, seq int, reportedAt time.Time, reportsDone bool) turntaking.PaneReading {
	return turntaking.PaneReading{Agent: ref, Readiness: Readiness(status), Sequence: seq, ReportedAt: reportedAt, ReportsDone: reportsDone}
}
