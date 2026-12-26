package rexadapter

import (
	"errors"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Sessions is all that recording a start or a close requires. A watcher
// already has a batch of Agent observations and needs no second lookup.
type Sessions interface {
	Lookup(name.Target) (Agent, error)
	RetainedSession(name.Target) (Agent, error)
}

// WatchStrip gives direct-exec terminals the command at block creation.
type WatchStrip struct {
	Name    name.PaneName
	Command []string
	Cwd     string
	Env     map[string]string
	Share   float64 // share kept by the members
}

// Failure classifies only outcomes that change the caller's next action.
// Keep the original diagnostic and cause, including context cancellation.
type Failure struct {
	Kind  FailureKind
	Cause error
}

// FailureKind identifies outcomes that change the operation’s next action.
type FailureKind uint8

// Failures with distinct recovery paths.
const (
	Gone FailureKind = iota + 1 // authoritative absence, never a read failure
	StartupQuestion
	Unconfirmed
	NotReady // input was refused before submission
	NoStatus // the intended process had no status before submission
	Busy     // the intended process was working before submission
)

func (e *Failure) Error() string { return e.Cause.Error() }
func (e *Failure) Unwrap() error { return e.Cause }

// Is reports whether the driver classified an error as kind.
func Is(err error, kind FailureKind) bool {
	f, ok := errors.AsType[*Failure](err)
	return ok && (f.Kind == kind || kind == NotReady && (f.Kind == NoStatus || f.Kind == Busy))
}

// Optional reports whether an observation exists. Only authoritative absence
// becomes a missing value; a failed read still returns its error.
func Optional[T any](value T, err error) (T, bool, error) {
	if Is(err, Gone) {
		var absent T
		return absent, false, nil
	}
	return value, err == nil, err
}

// PromptSubmission separates what the terminal reported from a local save failure.
type PromptSubmission struct {
	Result  staffing.ReceiptResult
	SaveErr error
}
