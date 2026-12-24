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
// The existing apply view groups an unrecognized live status with stopped.
// Delivery still checks that the process can accept input immediately before sending.
func MemberReadiness(status string) staffing.MemberReadiness {
	switch rexclient.ParseStatus(status) {
	case rexclient.StatusWorking:
		return staffing.MemberWorking
	case rexclient.StatusBlocked:
		return staffing.MemberWaitingForPermission
	default:
		return staffing.MemberStopped
	}
}
