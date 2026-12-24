// Package turns freezes the turn watcher transition and file writer from
// commit 2d43673e for mixed-version tests. The original copy omits note queues,
// watcher lifecycle helpers, and the standalone outside-name check. Imports
// follow package moves. A module test checks the retained source outside imports.
//
// Remove this copy and legacy turn import when every active turns file on
// every hergy machine contains the model field and downgrades to the old
// format are no longer needed (review B1).
package turns
