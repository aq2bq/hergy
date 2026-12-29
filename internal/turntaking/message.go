package turntaking

import (
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Delivery distinguishes a direct tell from a reply to a question.
type Delivery uint8

// Delivery kinds separate direct tells and replies to handoff questions.
const (
	// DirectTell and QuestionDelivery identify why a message is being sent.
	DirectTell Delivery = iota
	QuestionDelivery
)

// MessageState records the outcome of terminal input separately from the handoff.
type MessageState uint8

// Message states report whether terminal input has landed.
const (
	// Submitted and the remaining states record the delivery progress.
	Submitted MessageState = iota
	Boxed
	Delivered
	Undelivered
	MessageRemoved
)

type message struct {
	from, to Party
	text     string
	at       time.Time
	delivery Delivery
	state    MessageState

	handoff     *handoff
	lastAttempt time.Time
	boxDelivery *boxDelivery
}

type tell struct {
	from, to Party
	at       time.Time
	message  *message
	handoff  *handoff
}

func (t *Instance) recordTell(from, to Party, text string, at time.Time, disposition recovery.RecipientDisposition) *tell {
	h := t.newHandoff(from, to)
	if h == nil {
		return nil
	}
	tell := &tell{from: from, to: to, at: at, handoff: h}
	if m := to.member; m != nil {
		msg := &message{from: from, to: to, text: text, at: at, delivery: DirectTell, state: Delivered, handoff: h}
		tell.message, h.message = msg, msg
		if disposition.ReplacementPending() {
			msg.state = Boxed
		}
		switch {
		case m.agent != nil && m.agent.exitSettled:
			t.returnAfterExit(h, at)
		case disposition.ReplacementPending():
			m.box = append(m.box, msg)
		default:
			if m.agent != nil && (m.agent.readiness == Working || m.agent.readiness == WaitingForPermission) {
				h.acceptedDuring = m.agent.current
			}
			t.recordDeliveryAttempt(h, at)
		}
	} else {
		// tell human is the recorded act of passing outside. There is no input.
		h.state = ReturnedToOutside
	}
	if m := from.member; m != nil {
		m.lastTell = tell
		if m.agent != nil && m.agent.current != nil {
			m.agent.current.tell = tell
		}
	}
	return tell
}

// CanTell checks both parties before the boundary attempts terminal input.
func (t *Instance) CanTell(origin staffing.AcceptedTellOrigin, to Party) bool {
	from, ok := t.tellParty(origin)
	return ok && t.canHandOn(from, to) && (to.member == nil || to.member.agent == nil || !to.member.agent.exitSettled)
}

func (t *Instance) canHandOn(from, to Party) bool {
	return from.member != to.member &&
		(from.member == nil || t.contains(from.member)) &&
		(to.member == nil || t.contains(to.member))
}

func (t *Instance) newHandoff(from, to Party) *handoff {
	if !t.canHandOn(from, to) {
		return nil
	}
	h := &handoff{from: from, to: to, state: Awaiting}
	t.handoffs = append(t.handoffs, h)
	return h
}

// BoxDelivery is one submission from the watcher. Every message has its own
// handoff. The submission's legacy display points to the last sender.
type boxDelivery struct {
	recipient staffing.AgentRef
	team      *Instance
	messages  []*message
	handoffs  []*handoff
}

func (t *Instance) drainBox(m *Member, at time.Time) *boxDelivery {
	if t.boxWait(m) != boxReady || len(m.box) == 0 {
		return nil
	}
	return t.deliverBox(m, at)
}

func (t *Instance) boxWait(m *Member) DeliveryWait {
	if !t.contains(m) || m.agent == nil || m.agent.exited {
		return DeliveryRecipientMissing
	}
	agent := m.agent
	switch {
	case agent.readiness == Working:
		return DeliveryWorking
	case agent.readiness == WaitingForPermission:
		return DeliveryPermission
	case !agent.readiness.acceptsBox():
		return DeliveryStatusUnknown
	case m.question != nil:
		return DeliveryUnansweredQuestion
	case agent.stop != nil && agent.stop.Kind == ReportedDone:
		return DeliveryTurnEnd
	default:
		return boxReady
	}
}

func (t *Instance) deliverBox(m *Member, at time.Time) *boxDelivery {
	batch := &boxDelivery{recipient: m.agent.ref, team: t, messages: m.box}
	m.box = nil
	for _, msg := range batch.messages {
		msg.state = Submitted
		msg.boxDelivery = batch
		batch.handoffs = append(batch.handoffs, msg.handoff)
		t.recordDeliveryAttempt(msg.handoff, at)
	}
	return batch
}

func (t *Instance) recordDeliveryAttempt(h *handoff, at time.Time) {
	h.message.lastAttempt = at
	t.turnsLog = append(t.turnsLog, turnLogEntry{At: at, Fact: deliveryAttemptedFact{Handoff: h}})
}

func (t *Instance) deliveryReceived(d *boxDelivery) {
	for _, msg := range d.messages {
		if msg.boxDelivery == d && msg.state == Submitted {
			msg.state = Delivered
		}
	}
}

func (t *Instance) requeueDelivery(d *boxDelivery) {
	var retry []*message
	for _, msg := range d.messages {
		if msg.boxDelivery == d && msg.state == Submitted && msg.handoff.state == Awaiting {
			msg.state = Boxed
			msg.handoff.turn = nil
			retry = append(retry, msg)
		}
	}
	if len(retry) != 0 {
		m := retry[0].to.member
		m.box = append(retry, m.box...)
	}
}

func (t *Instance) deliveryFailed(d *boxDelivery, at time.Time) {
	var failed []*handoff
	for _, msg := range d.messages {
		if msg.boxDelivery == d && msg.state == Submitted && msg.handoff.state == Awaiting {
			msg.state = Undelivered
			failed = append(failed, msg.handoff)
		}
	}
	t.resolveAwaiting(failed, nil, at)
}

func (t *Instance) deliverAnswer(q *question, to *Member, at time.Time) *message {
	from := q.turn.agent.member.Party()
	h := t.newHandoff(from, to.Party())
	if h == nil {
		return nil
	}
	setHandoffs(q.handoffs, Passed)
	msg := &message{from: from, to: to.Party(), text: q.turn.reply, at: at, delivery: QuestionDelivery, state: Boxed, handoff: h}
	h.message = msg
	to.box = append(to.box, msg)
	if to.agent != nil && !to.agent.exited && to.agent.readiness != Working && to.agent.readiness != WaitingForPermission &&
		!slices.ContainsFunc(to.box, fromTeam) {
		t.deliverBox(to, at)
	}
	return msg
}

func fromTeam(m *message) bool {
	return m.from.outside == OutsideAgent && m.from.outsideMember != (staffing.MemberRef{})
}

// legacyMessageTime retains an actual wire timestamp, without assigning a
// delivery time to an old opening whose text is unknown.
func (h *handoff) legacyMessageTime() (time.Time, bool) {
	if h.legacyOpenedAt != nil {
		return *h.legacyOpenedAt, true
	}
	if h.message == nil {
		return time.Time{}, false
	}
	return h.message.at, true
}

func (h *handoff) projectionOpeningAt() (time.Time, bool) {
	if h.legacyOpenedAt != nil {
		return *h.legacyOpenedAt, true
	}
	if h.message == nil || h.message.state == Boxed || h.message.state == Undelivered {
		return time.Time{}, false
	}
	// The old opening marks input, not when a boxed message was written.
	return h.message.lastAttempt, true
}
