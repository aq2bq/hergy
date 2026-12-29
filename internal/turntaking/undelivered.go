package turntaking

import (
	"maps"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// DeliveryWait identifies what the oldest undelivered message is waiting for.
type DeliveryWait string

const boxReady = ""

// Delivery reasons describe the box check or why the watcher has yet to reach it.
const (
	DeliveryWorking            DeliveryWait = "working"
	DeliveryPermission         DeliveryWait = "waiting_for_permission"
	DeliveryStatusUnknown      DeliveryWait = "status_unknown"
	DeliveryUnansweredQuestion DeliveryWait = "unanswered_question"
	DeliveryTurnEnd            DeliveryWait = "waiting_for_turn_end"
	DeliveryRecipientMissing   DeliveryWait = "recipient_missing"
	DeliveryNoWatcher          DeliveryWait = "no_watcher"
	DeliveryInboxUnread        DeliveryWait = "inbox_unread"
	DeliveryPending            DeliveryWait = "pending_delivery"
)

// UndeliveredMessages summarizes one recipient's messages from the box and inbox.
type UndeliveredMessages struct {
	Member   string
	Count    int
	OldestAt time.Time
	Reason   DeliveryWait
}

// Undelivered reads the saved box and inbox without advancing the model.
// A nil checkpoint means the watcher has recorded no messages for this launch.
func (t *Instance) Undelivered(inbox []TeamMessage, roster []staffing.Participation, watching bool) []UndeliveredMessages {
	pending := make(map[string]UndeliveredMessages)
	add := func(member string, at time.Time, reason DeliveryWait) {
		row := pending[member]
		if row.Count == 0 || at.Before(row.OldestAt) {
			row.Member, row.OldestAt, row.Reason = member, at, reason
			if !watching {
				row.Reason = DeliveryNoWatcher
			}
		}
		row.Count++
		pending[member] = row
	}
	if t != nil {
		for _, member := range t.members {
			if len(member.box) == 0 {
				continue
			}
			reason := t.boxWait(member)
			if reason == boxReady {
				reason = DeliveryPending
			}
			for _, msg := range member.box {
				add(member.ref.Name, msg.at, reason)
			}
		}
	}
	for _, input := range inbox {
		if t != nil {
			switch t.TeamMessageState(input) {
			case InboxPending, InboxFinished:
				continue
			case InboxMissing, InboxStale:
			}
		}
		reason := DeliveryInboxUnread
		if !slices.ContainsFunc(roster, func(member staffing.Participation) bool {
			return member.Member == input.Recipient
		}) {
			reason = DeliveryRecipientMissing
		}
		add(input.Recipient.Name, input.At, reason)
	}
	rows := make([]UndeliveredMessages, 0, len(pending))
	for _, member := range slices.Sorted(maps.Keys(pending)) {
		rows = append(rows, pending[member])
	}
	return rows
}
