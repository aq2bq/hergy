// Package recovery freezes the recovery writer and state transitions at
// 2d43673e for mixed-version tests. Only tests may import it.
//
// Remove this copy once every active recovery file has the recovery_model
// field and downgrades to a writer that drops it are no longer supported.
package recovery
