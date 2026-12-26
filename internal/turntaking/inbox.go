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

// TeamMessageState checks the receipt identity that older checkpoints retain.
func (t *Instance) TeamMessageState(input TeamMessage) InboxState {
	if t.Member(input.Recipient) == nil {
		return InboxStale
	}
	for _, h := range t.handoffs {
		m := h.message
		if m == nil || m.from.outside != OutsideAgent || m.from.outsideMember != input.Sender ||
			m.to.member == nil || m.to.member.ref != input.Recipient || !m.at.Equal(input.At) {
			continue
		}
		if m.state == Delivered || m.state == Undelivered {
			return InboxFinished
		}
		return InboxPending
	}
	return InboxMissing
}

// ReceiveTeamMessage adds a new inbox item to the recipient's box.
func (t *Instance) ReceiveTeamMessage(input TeamMessage) InboxState {
	state := t.TeamMessageState(input)
	if state != InboxMissing {
		return state
	}
	from := OutsideMember(input.Address, input.Sender)
	member := t.Member(input.Recipient)
	to := member.Party()
	h := t.newHandoff(from, to)
	h.message = &message{from: from, to: to, text: input.Text, at: input.At,
		delivery: DirectTell, state: Boxed, handoff: h}
	member.box = append(member.box, h.message)
	return InboxMissing
}
