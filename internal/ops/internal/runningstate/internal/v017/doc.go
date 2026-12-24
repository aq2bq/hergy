// Package runningstate freezes the registration writer from commit 2d43673e
// for mixed-version tests. Imports follow package moves. The original writer
// source outside imports is preserved and checked by a test at the module root.
//
// Remove this copy and legacy registration import when every active team
// registration on every hergy machine contains the Staffing field and
// downgrades to the old format are no longer needed (review B1).
package runningstate
