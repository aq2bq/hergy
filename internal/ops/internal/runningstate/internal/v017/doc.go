// Package runningstate freezes the registration writer from commit 2d43673e
// for mixed-version tests. Remove it with legacy registration import once
// every active registration uses Staffing facts and downgrades to this writer
// are no longer needed.
package runningstate
