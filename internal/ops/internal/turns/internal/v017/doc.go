// Package turns freezes the turn watcher transition and file writer from
// commit 2d43673e for mixed-version tests. Note queues and watcher lifecycle
// helpers are omitted. Remove this copy with legacy turn import after all live
// watchers persist model facts and downgrade to v0.17 is no longer supported.
package turns
