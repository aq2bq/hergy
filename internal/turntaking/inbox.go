package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// TeamMessage is an accepted handoff between two registered participations.
type TeamMessage struct {
	Address           name.TeamAddress
	Sender, Recipient staffing.MemberRef
	At                time.Time
	Text              string
}

// InboxState is how much of an inbox item the recipient's model has recorded.
type InboxState uint8

const (
	InboxMissing InboxState = iota
	InboxPending
	InboxFinished
	InboxStale
)

func (t *Instance) inboxHandoff(input TeamMessage) *handoff {
	for _, h := range t.handoffs {
		m := h.message
		if m != nil && m.from.outside == OutsideAgent && m.from.outsideMember == input.Sender &&
			m.to.member != nil && m.to.member.ref == input.Recipient && m.at.Equal(input.At) {
			return h
		}
	}
	return nil
}

// TeamMessageState checks the receipt identity that older checkpoints retain.
func (t *Instance) TeamMessageState(input TeamMessage) InboxState {
	if t.Member(input.Recipient) == nil {
		return InboxStale
	}
	if h := t.inboxHandoff(input); h != nil {
		if h.message.state == Delivered || h.message.state == Undelivered {
			return InboxFinished
		}
		return InboxPending
	}
	return InboxMissing
}

// ReceiveTeamMessage merges one inbox item into the recipient's model.
func (t *Instance) ReceiveTeamMessage(input TeamMessage) bool {
	member := t.Member(input.Recipient)
	if member == nil {
		return false
	}
	from := OutsideMember(input.Address, input.Sender)
	if h := t.inboxHandoff(input); h != nil {
		// A rollback may have saved the participation without its address.
		if h.from.address != input.Address {
			h.from, h.message.from = from, from
			return true
		}
		return false
	}
	to := member.Party()
	h := t.newHandoff(from, to)
	h.message = &message{from: from, to: to, text: input.Text, at: input.At,
		delivery: DirectTell, state: Boxed, handoff: h}
	member.box = append(member.box, h.message)
	return true
}
