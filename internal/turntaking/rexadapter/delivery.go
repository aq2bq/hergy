package rexadapter

import (
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// DeliveryObservation classifies the terminal receipt for Turn-taking.
func DeliveryObservation(err error) turntaking.DeliveryObservation {
	switch {
	case err == nil:
		return turntaking.InputConfirmed
	case staffingrex.Is(err, staffingrex.NoStatus):
		return turntaking.InputWithoutStatus
	case staffingrex.Is(err, staffingrex.NotReady):
		return turntaking.InputNotReady
	case staffingrex.Is(err, staffingrex.Gone):
		return turntaking.InputRecipientGone
	case staffingrex.Is(err, staffingrex.Unconfirmed):
		return turntaking.InputUnconfirmed
	default:
		return turntaking.InputFailed
	}
}
