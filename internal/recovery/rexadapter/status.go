package rexadapter

import (
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient"
)

// ReadinessReport interprets a Rex status for Recovery. A silent live process
// can be inspected in detail. An error or an unfamiliar status keeps waiting
// for a ready report.
func ReadinessReport(status rexclient.Status) recovery.Report {
	switch status {
	case rexclient.StatusAbsent:
		return recovery.NoReport
	case rexclient.StatusWorking, rexclient.StatusIdle, rexclient.StatusDone:
		return recovery.ReadyReport
	case rexclient.StatusBlocked:
		return recovery.PermissionReport
	case rexclient.StatusError, rexclient.StatusUnknown:
		return recovery.UnreadyReport
	default:
		return recovery.UnreadyReport
	}
}
