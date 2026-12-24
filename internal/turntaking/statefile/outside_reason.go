package statefile

import "github.com/aq2bq/hergy/internal/turntaking"

func outsideReasonCode(reason turntaking.OutsideReason) string {
	switch reason {
	case "":
		return ""
	case turntaking.Silent:
		return "silent"
	case turntaking.Nobody:
		return "nobody"
	case turntaking.Unclear:
		return "unclear"
	case turntaking.Unanswered:
		return "unanswered"
	case turntaking.DeliveryUndelivered:
		return "undelivered"
	case turntaking.RecipientExited:
		return "recipient-exited"
	case turntaking.EndUnconfirmed:
		return "end-unconfirmed"
	default:
		// An unrecognized reason imported from an older file still round-trips.
		return string(reason)
	}
}

func readOutsideReason(code string) turntaking.OutsideReason {
	switch code {
	case "":
		return ""
	case "silent":
		return turntaking.Silent
	case "nobody":
		return turntaking.Nobody
	case "unclear":
		return turntaking.Unclear
	case "unanswered":
		return turntaking.Unanswered
	case "undelivered":
		return turntaking.DeliveryUndelivered
	case "recipient-exited":
		return turntaking.RecipientExited
	case "end-unconfirmed":
		return turntaking.EndUnconfirmed
	default:
		// Keep the recorded value even when this version has no rule for it.
		return turntaking.OutsideReason(code)
	}
}
