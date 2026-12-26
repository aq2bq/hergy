package turntaking

import (
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Handoff exposes one team instance's live handoff without exposing its storage.
type Handoff interface {
	From() Party
	To() Party
	handoffView()
}

type handoffReader struct{ *handoff }

func (handoffReader) handoffView() {}

func (h *handoff) view() Handoff {
	if h == nil {
		return nil
	}
	return handoffReader{h}
}

// Message is the read-only record of one attempt to deliver text.
type Message interface {
	From() Party
	To() Party
	Text() string
	InputText() string
	Delivery() Delivery
	messageView()
}

type messageReader struct{ *message }

func (messageReader) messageView()         {}
func (m messageReader) From() Party        { return m.from }
func (m messageReader) To() Party          { return m.to }
func (m messageReader) Text() string       { return m.text }
func (m messageReader) Delivery() Delivery { return m.delivery }

func (m *message) view() Message {
	if m == nil {
		return nil
	}
	return messageReader{m}
}

func messageViews(messages []*message) []Message {
	if len(messages) == 0 {
		return nil
	}
	out := make([]Message, 0, len(messages))
	for _, message := range messages {
		out = append(out, message.view())
	}
	return out
}

// Turn is a read-only view of one agent’s work.
type Turn interface {
	End() *TurnEnd
	turnView()
}

type turnReader struct{ *turn }

func (turnReader) turnView() {}

func (t turnReader) End() *TurnEnd {
	if t.end == nil {
		return nil
	}
	end := *t.end
	end.Stop = copyStop(end.Stop)
	if end.ObservedSequence != nil {
		seq := *end.ObservedSequence
		end.ObservedSequence = &seq
	}
	return &end
}

func copyStop(stop *ObservedStop) *ObservedStop {
	if stop == nil {
		return nil
	}
	saved := *stop
	return &saved
}

func (t *turn) view() Turn {
	if t == nil {
		return nil
	}
	return turnReader{t}
}

// Question is the read-only view of a question about a completed turn.
type Question interface {
	Candidates() []Party
	Input() QuestionInput
	Waiting() []Party
	questionView()
}

type questionReader struct{ *question }

func (questionReader) questionView() {}

func (q *question) view() Question {
	if q == nil {
		return nil
	}
	return questionReader{q}
}

// Tell is a detached receipt. Its references identify the live records.
type Tell struct {
	From, To Party
	At       time.Time
	Message  Message
	Handoff  Handoff
}

func (t *tell) view() *Tell {
	if t == nil {
		return nil
	}
	return &Tell{From: t.from, To: t.to, At: t.at, Message: t.message.view(), Handoff: t.handoff.view()}
}

// BoxDelivery is a batch submitted by this watcher tick.
type BoxDelivery interface {
	Recipient() staffing.AgentRef
	Input() BoxInput
	Messages() []Message
	boxDeliveryView()
}

type boxDeliveryReader struct{ *boxDelivery }

func (boxDeliveryReader) boxDeliveryView()               {}
func (d boxDeliveryReader) Recipient() staffing.AgentRef { return d.recipient }
func (d boxDeliveryReader) Messages() []Message          { return messageViews(d.messages) }

func (d *boxDelivery) view() BoxDelivery {
	if d == nil {
		return nil
	}
	return boxDeliveryReader{d}
}

// TurnResult describes the effect the watcher should perform.
type TurnResult struct {
	Turn      Turn
	Corrected bool
	Text      []string
	Outcome   TurnOutcome
}

// TurnOutcome describes what ended the turn or happened to its handoff.
//
//sumtype:decl
type TurnOutcome interface{ turnOutcome() }

type (
	// RestedOutcome means no party was waiting for this turn.
	RestedOutcome struct{}
	// PassedOutcome means the member handed on the turn directly.
	PassedOutcome struct{ Waiting []Party }
	// ReturnedToOutsideOutcome means the turn went back to the human.
	ReturnedToOutsideOutcome struct {
		Waiting []Party
		Why     OutsideReason
	}
	// AskedOutcome carries the question the watcher should ask now.
	AskedOutcome struct {
		Question Question
		Waiting  []Party
	}
	// AnswerBoxedOutcome carries the answer queued for later delivery.
	AnswerBoxedOutcome struct {
		Question Question
		Waiting  []Party
		Message  Message
	}
	// AnswerDeliveredOutcome carries the answer and batch offered for delivery now.
	AnswerDeliveredOutcome struct {
		Question Question
		Waiting  []Party
		Message  Message
		Delivery BoxDelivery
	}
	// TeamAnswerOutcome offers an answer for another instance's inbox.
	TeamAnswerOutcome struct {
		Reply     TeamReply
		question  *question
		recipient Party
	}
	// EndUnseenOutcome means the turn ended without a known completion.
	EndUnseenOutcome struct{}
	// QuestionBoxedOutcome carries a question queued for later asking.
	QuestionBoxedOutcome struct {
		Question Question
		Waiting  []Party
	}
	// QuestionUpdatedOutcome carries an already asked question with a corrected reply.
	QuestionUpdatedOutcome struct {
		Question Question
		Waiting  []Party
	}
)

func (RestedOutcome) turnOutcome()            {}
func (PassedOutcome) turnOutcome()            {}
func (ReturnedToOutsideOutcome) turnOutcome() {}
func (AskedOutcome) turnOutcome()             {}
func (AnswerBoxedOutcome) turnOutcome()       {}
func (AnswerDeliveredOutcome) turnOutcome()   {}
func (TeamAnswerOutcome) turnOutcome()        {}
func (EndUnseenOutcome) turnOutcome()         {}
func (QuestionBoxedOutcome) turnOutcome()     {}
func (QuestionUpdatedOutcome) turnOutcome()   {}

func (restedOutcome) outcomeView() TurnOutcome    { return RestedOutcome{} }
func (endUnseenOutcome) outcomeView() TurnOutcome { return EndUnseenOutcome{} }

func (o passedOutcome) outcomeView() TurnOutcome {
	return PassedOutcome{Waiting: slices.Clone(o.Waiting)}
}

func (o returnedToOutsideOutcome) outcomeView() TurnOutcome {
	return ReturnedToOutsideOutcome{Waiting: slices.Clone(o.Waiting), Why: o.Why}
}

func (o askedOutcome) outcomeView() TurnOutcome {
	return AskedOutcome{Question: o.Question.view(), Waiting: slices.Clone(o.Waiting)}
}

func (o answerBoxedOutcome) outcomeView() TurnOutcome {
	return AnswerBoxedOutcome{Question: o.Question.view(), Waiting: slices.Clone(o.Waiting), Message: o.Message.view()}
}

func (o answerDeliveredOutcome) outcomeView() TurnOutcome {
	return AnswerDeliveredOutcome{Question: o.Question.view(), Waiting: slices.Clone(o.Waiting), Message: o.Message.view(), Delivery: o.Delivery.view()}
}

func (o teamAnswerOutcome) outcomeView() TurnOutcome {
	return TeamAnswerOutcome{question: o.Question, recipient: o.Recipient, Reply: TeamReply{
		Address: o.Recipient.address, Sender: o.Question.turn.agent.member.ref, Recipient: o.Recipient.outsideMember,
		Text: o.Question.turn.reply, At: o.At,
	}}
}

func (o questionBoxedOutcome) outcomeView() TurnOutcome {
	return QuestionBoxedOutcome{Question: o.Question.view(), Waiting: slices.Clone(o.Waiting)}
}

func (o questionUpdatedOutcome) outcomeView() TurnOutcome {
	return QuestionUpdatedOutcome{Question: o.Question.view(), Waiting: slices.Clone(o.Waiting)}
}

func (result *turnResult) view() *TurnResult {
	if result == nil {
		return nil
	}
	return &TurnResult{Turn: result.Turn.view(), Corrected: result.Corrected, Text: slices.Clone(result.Text), Outcome: result.Outcome.outcomeView()}
}

// Question returns the question already presented to the member.
func (m *Member) Question() Question { return m.question.view() }

// Box returns the messages awaiting delivery in order.
func (m *Member) Box() []Message { return messageViews(m.box) }

// RecordTell accepts the outcome of the direct input attempt. A nil result
// rejects self-tells and parties that do not belong to this team instance.
func (t *Instance) RecordTell(origin staffing.AcceptedTellOrigin, to Party, text string, at time.Time, disposition recovery.RecipientDisposition) *Tell {
	from, ok := t.tellParty(origin)
	if !ok {
		return nil
	}
	return t.recordTell(from, to, text, at, disposition).view()
}

// QuestionFailed records that the watcher could not ask this question.
func (t *Instance) QuestionFailed(q Question, at time.Time) {
	failed, ok := q.(questionReader)
	if ok && failed.question != nil && t.contains(failed.turn.agent.member) {
		t.questionFailed(failed.question, at)
	}
}

// RequeueQuestion defers a question refused before any input was sent.
func (t *Instance) RequeueQuestion(q Question) {
	refused, ok := q.(questionReader)
	if ok && refused.question != nil && t.contains(refused.turn.agent.member) {
		t.requeueQuestion(refused.question)
	}
}

// DeliveryReceived confirms that a submitted batch landed.
func (t *Instance) DeliveryReceived(delivery BoxDelivery) {
	if batch, ok := delivery.(boxDeliveryReader); ok && batch.boxDelivery != nil && batch.team == t {
		t.deliveryReceived(batch.boxDelivery)
	}
}

// RequeueDelivery restores messages when input was rejected before delivery.
func (t *Instance) RequeueDelivery(delivery BoxDelivery) {
	if batch, ok := delivery.(boxDeliveryReader); ok && batch.boxDelivery != nil && batch.team == t {
		t.requeueDelivery(batch.boxDelivery)
	}
}

// DeliveryFailed closes handoffs whose submitted batch did not land.
func (t *Instance) DeliveryFailed(delivery BoxDelivery, at time.Time) {
	if batch, ok := delivery.(boxDeliveryReader); ok && batch.boxDelivery != nil && batch.team == t {
		t.deliveryFailed(batch.boxDelivery, at)
	}
}
