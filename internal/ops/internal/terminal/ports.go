// Package terminal keeps the operations projections during the boundary split.
package terminal

import "github.com/aq2bq/hergy/internal/staffing/rexadapter"

// Sessions is the lookup required for recording an invocation.
type Sessions = rexadapter.Sessions

// WatchStrip holds one watcher block's placement inputs.
type WatchStrip = rexadapter.WatchStrip

// Failure reports a native terminal operation's outcome.
type Failure = rexadapter.Failure

// FailureKind classifies the outcome for the caller.
type FailureKind = rexadapter.FailureKind

// Terminal operation outcomes that lead to distinct next actions.
const (
	Gone            = rexadapter.Gone
	StartupQuestion = rexadapter.StartupQuestion
	Unconfirmed     = rexadapter.Unconfirmed
	NotReady        = rexadapter.NotReady
	NoStatus        = rexadapter.NoStatus
)

// Is compares a terminal error with the classified outcome.
func Is(err error, kind FailureKind) bool { return rexadapter.Is(err, kind) }

// Optional turns an authoritative absence into an optional result.
func Optional[T any](value T, err error) (T, bool, error) { return rexadapter.Optional(value, err) }
