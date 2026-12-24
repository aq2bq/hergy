package turntaking

import "time"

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

// HoldsTellDuringRecovery reports whether a direct tell may be boxed while
// its recipient is recovering.
func (observation DeliveryObservation) HoldsTellDuringRecovery() bool {
	return observation == InputWithoutStatus || observation == InputRecipientGone
}

// ObserveDelivery resolves a box delivery from the input outcome and the
// recipient's recovery reading.
func (t *Team) ObserveDelivery(batch BoxDelivery, observation DeliveryObservation, recovering bool, at time.Time) MessageState {
	switch {
	case observation == InputConfirmed:
		t.DeliveryReceived(batch)
		return Delivered
	case observation == InputWithoutStatus || observation == InputNotReady ||
		observation == InputRecipientGone && recovering:
		t.RequeueDelivery(batch)
		return Boxed
	default:
		t.DeliveryFailed(batch, at)
		return Undelivered
	}
}
