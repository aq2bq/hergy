package turntaking

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// InstanceRecord is a detached copy of the team instance's facts. Its references point to
// records in this copy, independently of any storage format.
type InstanceRecord struct {
	Launch         staffing.LaunchRef
	Participations []*MemberRecord
	Handoffs       []*HandoffRecord
	Openings       []*HandoffRecord
	Edges          []*EdgeRecord
	Log            []TurnLogRecord
	Hooks          []HookRecord
}

// MemberRecord retains a participation and its obligations.
type MemberRecord struct {
	Name, AnswerName             string
	Ref                          staffing.MemberRef
	Agent                        *AgentRecord
	Hire                         *EdgeRecord
	Question                     *QuestionRecord
	LastTell                     *TellRecord
	Box                          []*HandoffRecord
	WaitingQuestions             []*QuestionRecord
	PreviousStart                time.Time
	PreviousPane, PreviousReport *ObservedStop
}

// AgentRecord retains the evidence observed for a single invocation.
type AgentRecord struct {
	Member                                                    *MemberRecord
	Ref                                                       staffing.AgentRef
	Current, Last, StopTurn                                   *TurnRecord
	Turns                                                     []*TurnRecord
	Exited, ExitSettled                                       bool
	Readiness                                                 Readiness
	StoppedAt, LastStart, LegacyStartFromHook, LegacySignalAt time.Time
	Stop, CompletedPane, CompletedReport, LegacyHanded        *ObservedStop
}

// TurnRecord retains the evidence and handoffs of one turn.
type TurnRecord struct {
	Agent                   *AgentRecord
	Tell                    *TellRecord
	Answering               *QuestionRecord
	Start                   TurnStart
	StartedAt               time.Time
	End                     *TurnEnd
	Reply                   string
	Handoffs                []*HandoffRecord
	SeenStopped, LegacyRest bool
}

// PartyRecord locates a member in the record or describes an outside party.
type PartyRecord struct {
	Member        *MemberRecord
	Outside       Outside
	OutsideMember staffing.MemberRef
}

// HandoffRecord retains ownership, associations and any submitted message.
type HandoffRecord struct {
	From, To                                     PartyRecord
	Edge                                         *EdgeRecord
	Turn, AcceptedDuring, UnseenEnd, CarriedFrom *TurnRecord
	State                                        HandoffState
	Inference                                    HandoffInference
	LegacyOpenedAt                               *time.Time
	Message                                      *MessageRecord
}

// MessageRecord retains the text and delivery state of a handoff.
type MessageRecord struct {
	From, To        PartyRecord
	Text            string
	At, LastAttempt time.Time
	Delivery        Delivery
	State           MessageState
}

// QuestionRecord preserves a question and the handoffs it can resolve.
type QuestionRecord struct {
	Turn       *TurnRecord
	Handoffs   []*HandoffRecord
	Candidates []*MemberRecord
	AskedAt    time.Time
	State      QuestionState
}

// TellRecord preserves the participation and time of a tell.
type TellRecord struct {
	From, To PartyRecord
	At       time.Time
	Handoff  *HandoffRecord
}

// EdgeRecord preserves a template or hire edge's parties.
type EdgeRecord struct {
	Kind     EdgeKind
	Hire     staffing.HireRef
	From, To PartyRecord
}

// TurnLogRecord preserves an ordered fact for projecting the turn display.
type TurnLogRecord struct {
	Kind       TurnLogKind
	At         time.Time
	Turn       *TurnRecord
	Handoff    *HandoffRecord
	Member     *MemberRecord
	Resolution TurnResultKind
	Reason     OutsideReason
	Legacy     *LegacyDisplayRecord
}

// LegacyDisplayRecord is the display observed in an imported file.
type LegacyDisplayRecord struct {
	Holder, From           string
	HolderParty, FromParty PartyRecord
	Since                  time.Time
	Why                    OutsideReason
}

// HookRecord preserves how the model accounted for an accepted reply.
type HookRecord struct {
	Agent       staffing.AgentRef
	Signal      staffing.TurnDoneSignal
	Destination HookReplyDestination
}

type recordWriter struct {
	members   map[*Member]*MemberRecord
	agents    map[*Agent]*AgentRecord
	turns     map[*turn]*TurnRecord
	handoffs  map[*handoff]*HandoffRecord
	questions map[*question]*QuestionRecord
	tells     map[*tell]*TellRecord
	edges     map[*Edge]*EdgeRecord
}

// Record copies the team instance and its references without exposing mutable turns.
func (t *Instance) Record() InstanceRecord {
	w := recordWriter{
		members: map[*Member]*MemberRecord{}, agents: map[*Agent]*AgentRecord{}, turns: map[*turn]*TurnRecord{},
		handoffs: map[*handoff]*HandoffRecord{}, questions: map[*question]*QuestionRecord{},
		tells: map[*tell]*TellRecord{}, edges: map[*Edge]*EdgeRecord{},
	}
	record := InstanceRecord{Launch: t.launch, Participations: related(t.members, w.member),
		Handoffs: related(t.handoffs, w.handoff), Edges: related(t.edges, w.edge), Openings: related(t.openings(), w.handoff)}
	for _, entry := range t.turnsLog {
		line := TurnLogRecord{Kind: entry.Kind, At: entry.At, Turn: w.turn(entry.Turn), Handoff: w.handoff(entry.Handoff),
			Member: w.member(entry.Member), Resolution: entry.Resolution, Reason: entry.Reason}
		if d := entry.Legacy; d != nil {
			line.Legacy = &LegacyDisplayRecord{Holder: d.legacyHolder, From: d.legacyFrom, HolderParty: w.party(d.Holder),
				FromParty: w.party(d.From), Since: d.Since, Why: d.Why}
		}
		record.Log = append(record.Log, line)
	}
	for key, destination := range t.hookReplies {
		record.Hooks = append(record.Hooks, HookRecord{Agent: key.Agent, Signal: key.Fact, Destination: destination})
	}
	slices.SortFunc(record.Hooks, func(a, b HookRecord) int {
		return cmp.Or(a.Signal.At.Compare(b.Signal.At), cmp.Compare(a.Agent.Member.Name, b.Agent.Member.Name),
			cmp.Compare(a.Agent.ID, b.Agent.ID), cmp.Compare(a.Signal.Source, b.Signal.Source), cmp.Compare(a.Signal.Text, b.Signal.Text))
	})
	return record
}

// Register before traversing a relation because its other side can point back here.
func recordObject[P, V any](source *P, seen map[*P]*V) (*V, bool) {
	if source == nil {
		return nil, false
	}
	if existing := seen[source]; existing != nil {
		return existing, false
	}
	value := new(V)
	seen[source] = value
	return value, true
}

func related[P, V any](sources []*P, visit func(*P) *V) []*V {
	var out []*V
	for _, source := range sources {
		out = append(out, visit(source))
	}
	return out
}

func timestamp(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	value := *at
	return &value
}

func (w *recordWriter) party(p Party) PartyRecord {
	return PartyRecord{Member: w.member(p.member), Outside: p.outside, OutsideMember: p.outsideMember}
}

func (w *recordWriter) member(m *Member) *MemberRecord {
	value, fresh := recordObject(m, w.members)
	if fresh {
		*value = MemberRecord{Name: m.Name, AnswerName: m.answerName, Ref: m.ref, Agent: w.agent(m.agent),
			Hire: w.edge(m.hire), Question: w.question(m.question), LastTell: w.tell(m.lastTell),
			WaitingQuestions: related(m.waitingQuestions, w.question), PreviousStart: m.previousStart,
			PreviousPane: copyStop(m.previousPane), PreviousReport: copyStop(m.previousReport)}
		for _, message := range m.box {
			value.Box = append(value.Box, w.handoff(message.handoff))
		}
	}
	return value
}

func (w *recordWriter) agent(a *Agent) *AgentRecord {
	value, fresh := recordObject(a, w.agents)
	if fresh {
		*value = AgentRecord{Member: w.member(a.member), Ref: a.ref, Current: w.turn(a.current), Last: w.turn(a.last),
			Turns: related(a.turns, w.turn), Exited: a.exited, ExitSettled: a.exitSettled, Readiness: a.readiness,
			StoppedAt: a.stoppedAt, LastStart: a.lastStart, LegacyStartFromHook: a.legacyStartFromHook, LegacySignalAt: a.legacySignalAt,
			Stop: copyStop(a.stop), CompletedPane: copyStop(a.completedPane), CompletedReport: copyStop(a.completedReport),
			LegacyHanded: copyStop(a.legacyHanded)}
		if a.stop != nil {
			value.StopTurn = w.turn(a.stop.turn)
		}
	}
	return value
}

func (w *recordWriter) turn(t *turn) *TurnRecord {
	value, fresh := recordObject(t, w.turns)
	if fresh {
		*value = TurnRecord{Agent: w.agent(t.agent), Tell: w.tell(t.tell), Answering: w.question(t.answering),
			Start: t.start, StartedAt: t.startedAt, End: t.view().End(), Reply: t.reply,
			Handoffs: related(t.handoffs, w.handoff), SeenStopped: t.seenStopped, LegacyRest: t.legacyRest}
	}
	return value
}

func (w *recordWriter) handoff(h *handoff) *HandoffRecord {
	value, fresh := recordObject(h, w.handoffs)
	if fresh {
		*value = HandoffRecord{From: w.party(h.from), To: w.party(h.to), Edge: w.edge(h.edge), Turn: w.turn(h.turn),
			AcceptedDuring: w.turn(h.acceptedDuring), UnseenEnd: w.turn(h.unseenEnd), CarriedFrom: w.turn(h.carriedFrom),
			State: h.state, Inference: h.inference, LegacyOpenedAt: timestamp(h.legacyOpenedAt)}
		if m := h.message; m != nil {
			value.Message = &MessageRecord{From: w.party(m.from), To: w.party(m.to), Text: m.text, At: m.at,
				LastAttempt: m.lastAttempt, Delivery: m.delivery, State: m.state}
		}
	}
	return value
}

func (w *recordWriter) question(q *question) *QuestionRecord {
	value, fresh := recordObject(q, w.questions)
	if fresh {
		*value = QuestionRecord{Turn: w.turn(q.turn), Handoffs: related(q.handoffs, w.handoff),
			Candidates: related(q.candidates, w.member), AskedAt: q.askedAt, State: q.state}
	}
	return value
}

func (w *recordWriter) tell(t *tell) *TellRecord {
	value, fresh := recordObject(t, w.tells)
	if fresh {
		*value = TellRecord{From: w.party(t.from), To: w.party(t.to), At: t.at, Handoff: w.handoff(t.handoff)}
	}
	return value
}

func (w *recordWriter) edge(e *Edge) *EdgeRecord {
	value, fresh := recordObject(e, w.edges)
	if fresh {
		*value = EdgeRecord{Kind: e.Kind, Hire: e.Hire, From: w.party(e.From), To: w.party(e.To)}
	}
	return value
}

type recordReader struct {
	team      *Instance
	valid     bool
	members   map[*MemberRecord]*Member
	agents    map[*AgentRecord]*Agent
	turns     map[*TurnRecord]*turn
	handoffs  map[*HandoffRecord]*handoff
	questions map[*QuestionRecord]*question
	tells     map[*TellRecord]*tell
	edges     map[*EdgeRecord]*Edge
}

// Restore rebuilds a team instance from observed facts and references in a detached record.
func Restore(record InstanceRecord) (*Instance, error) {
	t := NewInstance(record.Launch)
	r := recordReader{team: t, valid: record.Launch != "",
		members: map[*MemberRecord]*Member{}, agents: map[*AgentRecord]*Agent{}, turns: map[*TurnRecord]*turn{},
		handoffs: map[*HandoffRecord]*handoff{}, questions: map[*QuestionRecord]*question{},
		tells: map[*TellRecord]*tell{}, edges: map[*EdgeRecord]*Edge{},
	}
	t.members, t.handoffs, t.edges = related(record.Participations, r.member), related(record.Handoffs, r.handoff), related(record.Edges, r.edge)
	for _, entry := range record.Log {
		line := turnLogEntry{Kind: entry.Kind, At: entry.At, Turn: r.turn(entry.Turn),
			Handoff: r.handoff(entry.Handoff), Member: r.member(entry.Member), Resolution: entry.Resolution, Reason: entry.Reason}
		if d := entry.Legacy; d != nil {
			line.Legacy = &DisplayTurn{Holder: r.party(d.HolderParty), From: r.party(d.FromParty), Since: d.Since, Why: d.Why,
				legacyDisplay: true, legacyHolder: d.Holder, legacyFrom: d.From}
		}
		r.valid = r.valid && validLogEntry(line)
		t.turnsLog = append(t.turnsLog, line)
	}
	if len(record.Hooks) != 0 {
		t.hookReplies = make(map[hookKey]HookReplyDestination, len(record.Hooks))
		for _, reply := range record.Hooks {
			t.hookReplies[hookKey{Agent: reply.Agent, Fact: reply.Signal}] = reply.Destination
		}
	}
	r.linkMessages()
	if !r.valid {
		return nil, errors.New("invalid turn-taking record reference")
	}
	return t, nil
}

func (r *recordReader) party(p PartyRecord) Party {
	return Party{member: r.member(p.Member), outside: p.Outside, outsideMember: p.OutsideMember}
}

func (r *recordReader) member(m *MemberRecord) *Member {
	value, fresh := recordObject(m, r.members)
	if fresh {
		*value = Member{Name: m.Name, answerName: m.AnswerName, ref: m.Ref, team: r.team, agent: r.agent(m.Agent),
			hire: r.edge(m.Hire), question: r.question(m.Question), lastTell: r.tell(m.LastTell),
			waitingQuestions: related(m.WaitingQuestions, r.question), previousStart: m.PreviousStart,
			previousPane: copyStop(m.PreviousPane), previousReport: copyStop(m.PreviousReport)}
		for _, h := range m.Box {
			r.handoff(h)
		}
	}
	return value
}

func (r *recordReader) agent(a *AgentRecord) *Agent {
	value, fresh := recordObject(a, r.agents)
	if fresh {
		*value = Agent{member: r.member(a.Member), ref: a.Ref, current: r.turn(a.Current), last: r.turn(a.Last),
			turns: related(a.Turns, r.turn), exited: a.Exited, exitSettled: a.ExitSettled, readiness: a.Readiness,
			stoppedAt: a.StoppedAt, lastStart: a.LastStart, legacyStartFromHook: a.LegacyStartFromHook, legacySignalAt: a.LegacySignalAt,
			stop: copyStop(a.Stop), completedPane: copyStop(a.CompletedPane), completedReport: copyStop(a.CompletedReport),
			legacyHanded: copyStop(a.LegacyHanded)}
		r.valid = r.valid && value.member != nil
		if value.stop != nil {
			value.stop.turn = r.turn(a.StopTurn)
			r.valid = r.valid && value.stop.turn != nil
		}
	}
	return value
}

func (r *recordReader) turn(t *TurnRecord) *turn {
	value, fresh := recordObject(t, r.turns)
	if fresh {
		end := (&turn{end: t.End}).view().End()
		*value = turn{agent: r.agent(t.Agent), tell: r.tell(t.Tell), answering: r.question(t.Answering),
			start: t.Start, startedAt: t.StartedAt, end: end, reply: t.Reply,
			handoffs: related(t.Handoffs, r.handoff), seenStopped: t.SeenStopped, legacyRest: t.LegacyRest}
		r.valid = r.valid && value.agent != nil
	}
	return value
}

func (r *recordReader) handoff(h *HandoffRecord) *handoff {
	value, fresh := recordObject(h, r.handoffs)
	if fresh {
		*value = handoff{from: r.party(h.From), to: r.party(h.To), edge: r.edge(h.Edge), turn: r.turn(h.Turn),
			acceptedDuring: r.turn(h.AcceptedDuring), unseenEnd: r.turn(h.UnseenEnd), carriedFrom: r.turn(h.CarriedFrom),
			state: h.State, inference: h.Inference, legacyOpenedAt: timestamp(h.LegacyOpenedAt)}
		if m := h.Message; m != nil {
			value.message = &message{from: r.party(m.From), to: r.party(m.To), text: m.Text, at: m.At,
				lastAttempt: m.LastAttempt, state: m.State, delivery: m.Delivery, handoff: value}
		}
	}
	return value
}

func (r *recordReader) question(q *QuestionRecord) *question {
	value, fresh := recordObject(q, r.questions)
	if fresh {
		*value = question{turn: r.turn(q.Turn), handoffs: related(q.Handoffs, r.handoff),
			candidates: related(q.Candidates, r.member), state: q.State, askedAt: q.AskedAt}
		r.valid = r.valid && value.turn != nil
	}
	return value
}

func (r *recordReader) tell(t *TellRecord) *tell {
	value, fresh := recordObject(t, r.tells)
	if fresh {
		*value = tell{from: r.party(t.From), to: r.party(t.To), at: t.At, handoff: r.handoff(t.Handoff)}
	}
	return value
}

func (r *recordReader) edge(e *EdgeRecord) *Edge {
	value, fresh := recordObject(e, r.edges)
	if fresh {
		*value = Edge{Kind: e.Kind, Hire: e.Hire, From: r.party(e.From), To: r.party(e.To)}
	}
	return value
}

func (r *recordReader) linkMessages() {
	for record, member := range r.members {
		for _, h := range record.Box {
			handoff := r.handoff(h)
			if handoff == nil || handoff.message == nil {
				r.valid = false
			} else {
				member.box = append(member.box, handoff.message)
			}
		}
	}
	for _, tell := range r.tells {
		if tell.handoff != nil {
			tell.message = tell.handoff.message
		}
	}
}

func validLogEntry(line turnLogEntry) bool {
	switch line.Kind {
	case OutsideTurnStarted, TurnResolved, QuestionFailed:
		return line.Turn != nil
	case DeliveryAttempted, HandoffReturned:
		return line.Handoff != nil
	case MemberDeparted, HolderExited:
		return line.Member != nil
	case LegacyDisplayRead:
		return line.Legacy != nil
	default:
		return false
	}
}
