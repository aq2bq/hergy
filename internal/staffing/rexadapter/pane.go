// Package rexadapter converts Rex observations into Staffing inputs.
package rexadapter

import "github.com/aq2bq/hergy/internal/staffing"

// ObservedPane translates a Rex label and block ID into a Staffing input.
func ObservedPane(label, blockID string) staffing.PaneObservation {
	return staffing.PaneObservation{Label: label, Pane: staffing.PaneRef(blockID)}
}
