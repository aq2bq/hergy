package staffing

import (
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

// ReplacementObservation carries the facts that Recovery compares before
// placing the new pane. Presence and State are Recovery's classifications.
//
//hergy:observation recovery/Record.ApproveReplacement recovery/ReplacementApproval.ConfirmPane for replacement authorization and final pane recheck
type ReplacementObservation struct {
	Pane      PaneRef
	Presence  uint8
	State     string
	PID       int
	LastInput time.Time
	Screen    string
	Started   time.Time
}

// RecoveryReplacement carries the policy for one claimed Recovery replacement.
type RecoveryReplacement struct {
	begin func(*Launch, Agent, ReplacementRequest, InvocationID, agentkind.Kind) (func(ReplacementObservation, time.Time) error, error)
}

// NewRecoveryReplacement transfers a Recovery decision to the placement boundary.
//
//hergy:reference internal/recovery
func NewRecoveryReplacement(begin func(*Launch, Agent, ReplacementRequest, InvocationID, agentkind.Kind) (func(ReplacementObservation, time.Time) error, error)) RecoveryReplacement {
	return RecoveryReplacement{begin: begin}
}

// Valid reports whether Recovery supplied a replacement policy.
func (r RecoveryReplacement) Valid() bool { return r.begin != nil }

// Begin consumes a request for the current registration and returns the
// confirmation tied to that reservation.
func (r RecoveryReplacement) Begin(l *Launch, current Agent, request ReplacementRequest, id InvocationID, kind agentkind.Kind) (ReplacementConfirmation, error) {
	if !r.Valid() {
		return ReplacementConfirmation{}, ErrRunChanged
	}
	confirm, err := r.begin(l, current, request, id, kind)
	return ReplacementConfirmation{confirm: confirm}, err
}

// ReplacementConfirmation checks the final observation of a reserved replacement.
type ReplacementConfirmation struct {
	confirm func(ReplacementObservation, time.Time) error
}

// ConfirmPane checks the observation immediately before physical placement.
func (c ReplacementConfirmation) ConfirmPane(pane ReplacementObservation, now time.Time) error {
	if c.confirm == nil {
		return ErrRunChanged
	}
	return c.confirm(pane, now)
}
