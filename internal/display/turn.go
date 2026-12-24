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

// turnReasonText is the explanation Activity and Status append when the human holds the turn.
func turnReasonText(reason string) string {
	if reason == "" {
		return ""
	}
	return i18n.T("status.turn_why_" + reason)
}

func turnWaitsText(waits []string) string {
	return strings.Join(waits, i18n.T("list.separator"))
}

// ActivityTurnText renders the Activity line for a known turn.
func ActivityTurnText(turn turntaking.Meaning) string {
	from := turn.From
	if turn.FromOutside {
		from = i18n.T("activity.turn_the_human")
	}
	var text string
	switch turn.Kind {
	case turntaking.OutsideHolding:
		text = i18n.Tf("activity.turn_human", from, turnReasonText(turn.Why))
	case turntaking.AskedMemberHolding:
		text = i18n.Tf("activity.turn_holder_asked", turn.Holder, from)
	default:
		text = i18n.Tf("activity.turn_holder", turn.Holder, from)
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
		switch turn.Kind {
		case turntaking.OutsideHolding:
			text = i18n.Tf("status.turn_human", turn.From, turnReasonText(turn.Why))
		case turntaking.AskedMemberHolding:
			text = i18n.Tf("status.turn_holder_asked", turn.Holder, turn.From)
		default:
			text = i18n.Tf("status.turn_holder", turn.Holder, turn.From)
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
