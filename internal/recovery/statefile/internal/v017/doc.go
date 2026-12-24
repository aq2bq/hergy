// Package recovery freezes the recovery writer and state transitions at
// 2d43673e for mixed-version tests. Only tests may import it. Imports may
// follow package moves, and a module test checks the source outside imports.
//
// Remove this copy and legacy recovery import when every active recovery file
// on every hergy machine contains the recovery_model field and downgrades to
// the old format are no longer needed (review B1).
package recovery
