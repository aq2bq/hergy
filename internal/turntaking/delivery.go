package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
)

// DeliveryObservation reports what the input boundary knows after trying a prompt.
type DeliveryObservation uint8

// Input outcomes distinguish receipt, refusal and lack of confirmation.
const (
	// InputConfirmed is a receipt for the attempted input.
	InputConfirmed DeliveryObservation = iota
	InputWithoutStatus
	InputNotReady
	InputRecipientGone
	InputUnconfirmed
	InputFailed
)

// NeedsRecipientDisposition reports which refusals can use a Recovery decision.
func (observation DeliveryObservation) NeedsRecipientDisposition() bool {
	return observation == InputWithoutStatus || observation == InputNotReady || observation == InputRecipientGone
}

// HoldsTellDuringRecovery decides whether to defer a tell refused by the pane.
func (observation DeliveryObservation) HoldsTellDuringRecovery(disposition recovery.RecipientDisposition) bool {
	return disposition.ReplacementPending() && (observation == InputWithoutStatus || observation == InputRecipientGone ||
		observation == InputNotReady && disposition.WaitingForPerson())
}

// ObserveDelivery resolves a box delivery from the input outcome and the
// recipient's recovery reading.
func (t *Instance) ObserveDelivery(batch BoxDelivery, observation DeliveryObservation, disposition recovery.RecipientDisposition, at time.Time) MessageState {
	switch {
	case observation == InputConfirmed:
		t.DeliveryReceived(batch)
		return Delivered
	case observation == InputWithoutStatus || observation == InputNotReady ||
		observation == InputRecipientGone && disposition.ReplacementPending():
		t.RequeueDelivery(batch)
		return Boxed
	default:
		t.DeliveryFailed(batch, at)
		return Undelivered
	}
}
