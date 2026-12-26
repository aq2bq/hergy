// Package display formats context readings for people and API projections.
package display

import (
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// Field is a display label and value.
type Field struct{ Label, Value string }

// TurnReasonCode is the existing Activity API value for an outside turn.
func TurnReasonCode(reason turntaking.OutsideReason) string {
	code, _ := turnReasonValues(reason)
	return code
}

func turnReasonValues(reason turntaking.OutsideReason) (code, key string) {
	switch reason {
	case turntaking.Silent:
		return "silent", "status.turn_why_silent"
	case turntaking.Nobody:
		return "nobody", "status.turn_why_nobody"
	case turntaking.Unclear:
		return "unclear", "status.turn_why_unclear"
	case turntaking.Unanswered:
		return "unanswered", "status.turn_why_unanswered"
	case turntaking.DeliveryUndelivered:
		return "undelivered", "status.turn_why_undelivered"
	case turntaking.RecipientExited:
		return "recipient-exited", "status.turn_why_recipient-exited"
	case turntaking.EndUnconfirmed:
		return "end-unconfirmed", "status.turn_why_end-unconfirmed"
	default:
		// Preserve the value and lookup for an unrecognized saved reason.
		if reason == "" {
			return "", ""
		}
		return string(reason), "status.turn_why_" + string(reason)
	}
}

// turnReasonText is the explanation Activity and Status append when the human holds the turn.
func turnReasonText(reason turntaking.OutsideReason) string {
	_, key := turnReasonValues(reason)
	if key == "" {
		return ""
	}
	return i18n.T(key)
}

func turnWaitsText(waits []string) string {
	return strings.Join(waits, i18n.T("list.separator"))
}

// ActivityTurnText renders the Activity line for a known turn.
func ActivityTurnText(turn turntaking.Meaning) string {
	from := turn.From
	if turn.FromHuman() {
		from = i18n.T("activity.turn_the_human")
	}
	var text string
	switch holder := turn.Holder.(type) {
	case turntaking.OutsideHolding:
		text = i18n.Tf("activity.turn_human", from, turnReasonText(holder.Why))
	case turntaking.TeamHolding:
		text = i18n.Tf("activity.turn_team", holder.Address, from)
	case turntaking.AskedMemberHolding:
		text = i18n.Tf("activity.turn_holder_asked", holder.Name, from)
	case turntaking.MemberHolding:
		text = i18n.Tf("activity.turn_holder", holder.Name, from)
	}
	if waits := turnWaitsText(turn.Waits); waits != "" {
		text += i18n.T("list.separator") + i18n.Tf("activity.turn_waits", waits)
	}
	return text
}

// StatusTurn renders the current turn and watcher notice.
func StatusTurn(name domainname.Seen, st *turntaking.DisplayReading, watching bool) ([]Field, string) {
	var fields []Field
	if turn, ok := st.Meaning(); ok {
		var text string
		switch holder := turn.Holder.(type) {
		case turntaking.OutsideHolding:
			text = i18n.Tf("status.turn_human", turn.From, turnReasonText(holder.Why))
		case turntaking.TeamHolding:
			text = i18n.Tf("status.turn_team", holder.Address, turn.From)
		case turntaking.AskedMemberHolding:
			text = i18n.Tf("status.turn_holder_asked", holder.Name, turn.From)
		case turntaking.MemberHolding:
			text = i18n.Tf("status.turn_holder", holder.Name, turn.From)
		}
		fields = append(fields, Field{Label: i18n.T("status.turn"), Value: text})
		if waits := turnWaitsText(turn.Waits); waits != "" {
			fields = append(fields, Field{Label: i18n.T("status.turn_waits"), Value: waits})
		}
	}
	if watching {
		return fields, ""
	}
	return fields, i18n.Tf("status.no_watcher", name)
}

// BandReadinessMark renders a readiness observation for the watcher band.
//
//hergy:observation-projection Renders a watcher band mark from readiness.
func BandReadinessMark(status turntaking.Readiness) string {
	switch status {
	case turntaking.Working:
		return "●"
	case turntaking.WaitingForPermission:
		return "◐"
	case turntaking.Idle, turntaking.Done:
		return "○"
	case turntaking.Unknown:
		return "·"
	}
	return "·"
}
