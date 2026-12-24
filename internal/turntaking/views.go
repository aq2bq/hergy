package turntaking

import (
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// Handoff exposes one team's live handoff without exposing its storage.
type Handoff interface {
	From() Party
	To() Party
	Message() Message
	Edge() *Edge
	Turn() Turn
	CarriedFrom() Turn
	State() HandoffState
	Inference() HandoffInference
	handoffView()
}

type handoffReader struct{ *handoff }

func (handoffReader) handoffView()          {}
func (h handoffReader) Message() Message    { return h.message.view() }
func (h handoffReader) Turn() Turn          { return h.turn.view() }
func (h handoffReader) CarriedFrom() Turn   { return h.carriedFrom.view() }
func (h handoffReader) State() HandoffState { return h.state }

func (h handoffReader) Inference() HandoffInference { return h.inference }

func (h handoffReader) Edge() *Edge {
	if h.edge == nil {
		return nil
	}
	edge := *h.edge
	return &edge
}

func (h *handoff) view() Handoff {
	if h == nil {
		return nil
	}
	return handoffReader{h}
}

func handoffViews(handoffs []*handoff) []Handoff {
	if len(handoffs) == 0 {
		return nil
	}
	out := make([]Handoff, 0, len(handoffs))
	for _, h := range handoffs {
		out = append(out, h.view())
	}
	return out
}

// Message is the read-only record of one attempt to deliver text.
type Message interface {
	From() Party
	To() Party
	Text() string
	At() time.Time
	Delivery() Delivery
	State() MessageState
	Handoff() Handoff
	messageView()
}

type messageReader struct{ *message }

func (messageReader) messageView()          {}
func (m messageReader) From() Party         { return m.from }
func (m messageReader) To() Party           { return m.to }
func (m messageReader) Text() string        { return m.text }
func (m messageReader) At() time.Time       { return m.at }
func (m messageReader) Delivery() Delivery  { return m.delivery }
func (m messageReader) State() MessageState { return m.state }
func (m messageReader) Handoff() Handoff    { return m.handoff.view() }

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
	Agent() *Agent
	Start() TurnStart
	StartedAt() time.Time
	End() *TurnEnd
	Reply() string
	Tell() *Tell
	Answering() Question
	Handoffs() []Handoff
	State() TurnState
	turnView()
}

type turnReader struct{ *turn }

func (turnReader) turnView()              {}
func (t turnReader) Agent() *Agent        { return t.agent }
func (t turnReader) Start() TurnStart     { return t.start }
func (t turnReader) StartedAt() time.Time { return t.startedAt }
func (t turnReader) Reply() string        { return t.reply }
func (t turnReader) Tell() *Tell          { return t.tell.view() }
func (t turnReader) Answering() Question  { return t.answering.view() }
func (t turnReader) Handoffs() []Handoff  { return handoffViews(t.handoffs) }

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
	Turn() Turn
	Handoffs() []Handoff
	Candidates() []*Member
	State() QuestionState
	Waiting() []*Member
	questionView()
}

type questionReader struct{ *question }

func (questionReader) questionView()           {}
func (q questionReader) Turn() Turn            { return q.turn.view() }
func (q questionReader) Handoffs() []Handoff   { return handoffViews(q.handoffs) }
func (q questionReader) Candidates() []*Member { return slices.Clone(q.candidates) }
func (q questionReader) State() QuestionState  { return q.state }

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
	Messages() []Message
	Handoffs() []Handoff
	boxDeliveryView()
}

type boxDeliveryReader struct{ *boxDelivery }

func (boxDeliveryReader) boxDeliveryView()      {}
func (d boxDeliveryReader) Messages() []Message { return messageViews(d.messages) }
func (d boxDeliveryReader) Handoffs() []Handoff { return handoffViews(d.handoffs) }

func (d *boxDelivery) view() BoxDelivery {
	if d == nil {
		return nil
	}
	return boxDeliveryReader{d}
}

// TurnResult describes the effect the watcher should perform.
type TurnResult struct {
	Kind      TurnResultKind
	Corrected bool
	Turn      Turn
	Question  Question
	Waiting   []*Member
	Why       OutsideReason
	Text      []string
	Delivery  BoxDelivery
	Message   Message
}

func (result *turnResult) view() *TurnResult {
	if result == nil {
		return nil
	}
	return &TurnResult{
		Kind: result.Kind, Corrected: result.Corrected, Turn: result.Turn.view(), Question: result.Question.view(),
		Waiting: slices.Clone(result.Waiting), Why: result.Why, Text: slices.Clone(result.Text),
		Delivery: result.Delivery.view(), Message: result.Message.view(),
	}
}

// TurnLogEntry is a record in the team’s ordered turn log.
type TurnLogEntry struct {
	Kind       TurnLogKind
	At         time.Time
	Turn       Turn
	Resolution TurnResultKind
	Handoff    Handoff
	Reason     OutsideReason
	Member     *Member
}

// TurnsLog returns the team’s turn records in order.
func (t *Team) TurnsLog() []TurnLogEntry {
	var out []TurnLogEntry
	for _, entry := range t.turnsLog {
		out = append(out, TurnLogEntry{
			Kind: entry.Kind, At: entry.At, Turn: entry.Turn.view(), Resolution: entry.Resolution,
			Handoff: entry.Handoff.view(), Reason: entry.Reason, Member: entry.Member,
		})
	}
	return out
}

// CurrentTurn returns the turn still associated with this invocation.
func (a *Agent) CurrentTurn() Turn { return a.current.view() }

// Question returns the question already presented to the member.
func (m *Member) Question() Question { return m.question.view() }

// BoxedQuestions lists questions waiting for the member to finish working.
func (m *Member) BoxedQuestions() []Question {
	var questions []Question
	for _, q := range m.waitingQuestions {
		questions = append(questions, q.view())
	}
	return questions
}

// Box returns the messages awaiting delivery in order.
func (m *Member) Box() []Message { return messageViews(m.box) }

// Handoffs returns the recorded handoffs in acceptance order.
func (t *Team) Handoffs() []Handoff { return handoffViews(t.handoffs) }

// RecordTell accepts the outcome of the direct input attempt. A nil result
// rejects self-tells and parties that do not belong to this team.
func (t *Team) RecordTell(origin staffing.AcceptedTellOrigin, to Party, text string, at time.Time, recovering bool) *Tell {
	from, ok := t.tellParty(origin)
	if !ok {
		return nil
	}
	return t.recordTell(from, to, text, at, recovering).view()
}

// WorkingStarted takes a transition or a first working reading.
func (t *Team) WorkingStarted(a *Agent, at time.Time, firstReading bool) (Turn, bool) {
	turn, shown := t.workingStarted(a, at, firstReading)
	return turn.view(), shown
}

// SettleHandoffs applies any elapsed delivery and turn deadlines.
func (t *Team) SettleHandoffs(a *Agent, at time.Time) *TurnResult {
	return t.settleHandoffs(a, at).view()
}

// TurnDoneReceived consumes only an acceptance issued by Staffing.
func (t *Team) TurnDoneReceived(notice staffing.AcceptedTurnDone, stop *ObservedStop, matchObservedStop bool) (*TurnResult, bool) {
	result, dropped := t.turnDoneReceived(notice, stop, matchObservedStop)
	return result.view(), dropped
}

// QuestionFailed records that the watcher could not ask this question.
func (t *Team) QuestionFailed(q Question, at time.Time) {
	failed, ok := q.(questionReader)
	if ok && failed.question != nil && t.contains(failed.turn.agent.member) {
		t.questionFailed(failed.question, at)
	}
}

// DrainBox submits the messages a stopped member can now receive.
func (t *Team) DrainBox(m *Member, at time.Time) BoxDelivery {
	return t.drainBox(m, at).view()
}

// DeliveryReceived confirms that a submitted batch landed.
func (t *Team) DeliveryReceived(delivery BoxDelivery) {
	if batch, ok := delivery.(boxDeliveryReader); ok && batch.boxDelivery != nil && batch.team == t {
		t.deliveryReceived(batch.boxDelivery)
	}
}

// RequeueDelivery restores messages when input was rejected before delivery.
func (t *Team) RequeueDelivery(delivery BoxDelivery) {
	if batch, ok := delivery.(boxDeliveryReader); ok && batch.boxDelivery != nil && batch.team == t {
		t.requeueDelivery(batch.boxDelivery)
	}
}

// DeliveryFailed closes handoffs whose submitted batch did not land.
func (t *Team) DeliveryFailed(delivery BoxDelivery, at time.Time) {
	if batch, ok := delivery.(boxDeliveryReader); ok && batch.boxDelivery != nil && batch.team == t {
		t.deliveryFailed(batch.boxDelivery, at)
	}
}
