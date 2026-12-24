// Package runningstate freezes the registration writer from commit 2d43673e
// for mixed-version tests. Imports and the Doc qualifier in topology.go follow
// package moves. The module-root test checks the original remaining source.
//
// Remove this copy and legacy registration import when every active team
// registration on every hergy machine contains the Staffing field and
// downgrades to the old format are no longer needed (review B1).
package runningstate
