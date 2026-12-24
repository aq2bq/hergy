// Package rexadapter converts Rex observations into Staffing inputs.
package rexadapter

import (
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
)

// ObservedPane translates a Rex label and block ID into a Staffing input.
func ObservedPane(label, blockID string) staffing.PaneObservation {
	return staffing.PaneObservation{Label: label, Pane: staffing.PaneRef(blockID)}
}

// MemberReadiness maps a live Rex agent's status to a delivery observation.
func MemberReadiness(status rexclient.Status) staffing.MemberReadiness {
	switch status {
	case rexclient.StatusWorking:
		return staffing.MemberWorking
	case rexclient.StatusBlocked:
		return staffing.MemberWaitingForPermission
	case rexclient.StatusIdle, rexclient.StatusDone:
		return staffing.MemberStopped
	case rexclient.StatusAbsent, rexclient.StatusUnknown, rexclient.StatusError:
		return staffing.MemberUnobserved
	default:
		return staffing.MemberUnobserved
	}
}
