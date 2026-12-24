package turntaking

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// Checkpoint records relationships as IDs in the enclosing turns file. An ID
// belongs to this checkpoint only. Staffing's references identify participants
// and invocations independently of the writer's process.
type Checkpoint struct {
	Launch                  staffing.LaunchRef
	Roster                  []int
	HandoffOrder, EdgeOrder []int
	Members                 []savedMember
	Agents                  []savedAgent
	Turns                   []savedTurn
	Handoffs                []savedHandoff
	Questions               []savedQuestion
	Tells                   []savedTell
	Edges                   []savedEdge
	Log                     []savedLog
	Hooks                   []savedHook
}

type savedParty struct {
	Member        int
	Outside       Outside
	OutsideMember staffing.MemberRef
}

type savedMember struct {
	Name, AnswerName                string
	Ref                             staffing.MemberRef
	Agent, Hire, Question, LastTell int
	Box, WaitingQuestions           []int
	PreviousStart                   time.Time
	PreviousPane, PreviousReport    *ObservedStop
}

type savedAgent struct {
	Member, Current, Last, StopTurn                           int
	Ref                                                       staffing.AgentRef
	Turns                                                     []int
	Exited, ExitSettled                                       bool
	Readiness                                                 Readiness
	StoppedAt, LastStart, LegacyStartFromHook, LegacySignalAt time.Time
	Stop, CompletedPane, CompletedReport, LegacyHanded        *ObservedStop
}

type savedTurn struct {
	Agent, Tell, Answering  int
	Start                   TurnStart
	StartedAt               time.Time
	End                     *TurnEnd
	Reply                   string
	Handoffs                []int
	SeenStopped, LegacyRest bool
}

type savedHandoff struct {
	From, To                                           savedParty
	Edge, Turn, AcceptedDuring, UnseenEnd, CarriedFrom int
	State                                              HandoffState
	Inference                                          HandoffInference
	LegacyOpenedAt                                     *time.Time
	Message                                            *savedMessage
}

type savedMessage struct {
	From, To        savedParty
	Text            string
	At, LastAttempt time.Time
	Delivery        Delivery
	State           MessageState
}

type savedQuestion struct {
	Turn                 int
	Handoffs, Candidates []int
	AskedAt              time.Time
	State                QuestionState
}

type savedTell struct {
	From, To savedParty
	At       time.Time
	Handoff  int
}

type savedEdge struct {
	Kind     EdgeKind
	Hire     staffing.HireRef
	From, To savedParty
}

type savedLog struct {
	Kind                  TurnLogKind
	At                    time.Time
	Turn, Handoff, Member int
	Resolution            TurnResultKind
	Reason                OutsideReason
	Legacy                *savedDisplay
}

type savedDisplay struct {
	Holder, From           string
	HolderParty, FromParty savedParty
	Since                  time.Time
	Why                    OutsideReason
}

type savedHook struct {
	Key         hookKey
	Destination HookReplyDestination
}

type checkpointWriter struct {
	save      Checkpoint
	members   map[*Member]int
	agents    map[*Agent]int
	turns     map[*turn]int
	handoffs  map[*handoff]int
	questions map[*question]int
	tells     map[*tell]int
	edges     map[*Edge]int
}

// Checkpoint captures the facts and relationships owned by this team.
func (t *Team) Checkpoint() Checkpoint {
	w := checkpointWriter{
		save:    Checkpoint{Launch: t.launch},
		members: make(map[*Member]int), agents: make(map[*Agent]int), turns: make(map[*turn]int),
		handoffs: make(map[*handoff]int), questions: make(map[*question]int), tells: make(map[*tell]int),
		edges: make(map[*Edge]int),
	}
	for _, member := range t.members {
		w.save.Roster = append(w.save.Roster, w.member(member))
	}
	w.save.HandoffOrder = checkpointIDs(t.handoffs, w.handoff)
	w.save.EdgeOrder = checkpointIDs(t.edges, w.edge)
	for _, entry := range t.turnsLog {
		line := savedLog{Kind: entry.Kind, At: entry.At, Turn: w.turn(entry.Turn),
			Handoff: w.handoff(entry.Handoff), Member: w.member(entry.Member),
			Resolution: entry.Resolution, Reason: entry.Reason}
		if d := entry.Legacy; d != nil {
			line.Legacy = &savedDisplay{Holder: d.legacyHolder, From: d.legacyFrom,
				HolderParty: w.party(d.Holder), FromParty: w.party(d.From), Since: d.Since, Why: d.Why}
		}
		w.save.Log = append(w.save.Log, line)
	}
	for key, destination := range t.hookReplies {
		w.save.Hooks = append(w.save.Hooks, savedHook{Key: key, Destination: destination})
	}
	slices.SortFunc(w.save.Hooks, compareSavedHooks)
	return w.save
}

func compareSavedHooks(a, b savedHook) int {
	return cmp.Or(a.Key.Fact.At.Compare(b.Key.Fact.At), cmp.Compare(a.Key.Agent.Member.Name, b.Key.Agent.Member.Name),
		cmp.Compare(a.Key.Agent.ID, b.Key.Agent.ID), cmp.Compare(a.Key.Fact.Source, b.Key.Fact.Source),
		cmp.Compare(a.Key.Fact.Text, b.Key.Fact.Text))
}

func reserve[P comparable, V any](p P, ids map[P]int, table *[]V) (int, bool) {
	var zero P
	if p == zero {
		return 0, false
	}
	if i := ids[p]; i != 0 {
		return i, false
	}
	i := len(*table) + 1
	ids[p] = i
	var empty V
	*table = append(*table, empty)
	return i, true
}

func checkpointIDs[V any](entries []V, lookup func(V) int) []int {
	out := make([]int, 0, len(entries))
	for _, entry := range entries {
		out = append(out, lookup(entry))
	}
	return out
}

func (w *checkpointWriter) party(p Party) savedParty {
	return savedParty{Member: w.member(p.member), Outside: p.outside, OutsideMember: p.outsideMember}
}

func (w *checkpointWriter) member(m *Member) int {
	i, fresh := reserve(m, w.members, &w.save.Members)
	if fresh {
		value := savedMember{Name: m.Name, AnswerName: m.answerName, Ref: m.ref, Agent: w.agent(m.agent),
			Hire: w.edge(m.hire), Question: w.question(m.question), LastTell: w.tell(m.lastTell),
			WaitingQuestions: checkpointIDs(m.waitingQuestions, w.question),
			PreviousStart:    m.previousStart, PreviousPane: copyStop(m.previousPane), PreviousReport: copyStop(m.previousReport)}
		for _, msg := range m.box {
			value.Box = append(value.Box, w.handoff(msg.handoff))
		}
		w.save.Members[i-1] = value
	}
	return i
}

func (w *checkpointWriter) agent(a *Agent) int {
	i, fresh := reserve(a, w.agents, &w.save.Agents)
	if fresh {
		value := savedAgent{Member: w.member(a.member), Ref: a.ref, Current: w.turn(a.current), Last: w.turn(a.last),
			Turns: checkpointIDs(a.turns, w.turn), Exited: a.exited, ExitSettled: a.exitSettled, Readiness: a.readiness,
			StoppedAt: a.stoppedAt, LastStart: a.lastStart, LegacyStartFromHook: a.legacyStartFromHook, LegacySignalAt: a.legacySignalAt,
			Stop: copyStop(a.stop), CompletedPane: copyStop(a.completedPane), CompletedReport: copyStop(a.completedReport),
			LegacyHanded: copyStop(a.legacyHanded)}
		if a.stop != nil {
			value.StopTurn = w.turn(a.stop.turn)
		}
		w.save.Agents[i-1] = value
	}
	return i
}

func (w *checkpointWriter) turn(tr *turn) int {
	i, fresh := reserve(tr, w.turns, &w.save.Turns)
	if fresh {
		value := savedTurn{Agent: w.agent(tr.agent), Tell: w.tell(tr.tell), Answering: w.question(tr.answering),
			Start: tr.start, StartedAt: tr.startedAt, End: tr.view().End(), Reply: tr.reply,
			Handoffs: checkpointIDs(tr.handoffs, w.handoff), SeenStopped: tr.seenStopped, LegacyRest: tr.legacyRest}
		w.save.Turns[i-1] = value
	}
	return i
}

func (w *checkpointWriter) handoff(h *handoff) int {
	i, fresh := reserve(h, w.handoffs, &w.save.Handoffs)
	if fresh {
		value := savedHandoff{From: w.party(h.from), To: w.party(h.to), Edge: w.edge(h.edge), Turn: w.turn(h.turn),
			AcceptedDuring: w.turn(h.acceptedDuring), UnseenEnd: w.turn(h.unseenEnd), CarriedFrom: w.turn(h.carriedFrom),
			State: h.state, Inference: h.inference, LegacyOpenedAt: h.legacyOpenedAt}
		if m := h.message; m != nil {
			value.Message = &savedMessage{From: w.party(m.from), To: w.party(m.to), Text: m.text, At: m.at,
				LastAttempt: m.lastAttempt, Delivery: m.delivery, State: m.state}
		}
		w.save.Handoffs[i-1] = value
	}
	return i
}

func (w *checkpointWriter) question(q *question) int {
	i, fresh := reserve(q, w.questions, &w.save.Questions)
	if fresh {
		value := savedQuestion{Turn: w.turn(q.turn), Handoffs: checkpointIDs(q.handoffs, w.handoff),
			Candidates: checkpointIDs(q.candidates, w.member), AskedAt: q.askedAt, State: q.state}
		w.save.Questions[i-1] = value
	}
	return i
}

func (w *checkpointWriter) tell(t *tell) int {
	i, fresh := reserve(t, w.tells, &w.save.Tells)
	if fresh {
		value := savedTell{From: w.party(t.from), To: w.party(t.to), At: t.at, Handoff: w.handoff(t.handoff)}
		w.save.Tells[i-1] = value
	}
	return i
}

func (w *checkpointWriter) edge(e *Edge) int {
	i, fresh := reserve(e, w.edges, &w.save.Edges)
	if fresh {
		value := savedEdge{Kind: e.Kind, Hire: e.Hire, From: w.party(e.From), To: w.party(e.To)}
		w.save.Edges[i-1] = value
	}
	return i
}

type checkpointReader struct {
	valid     bool
	members   []*Member
	agents    []*Agent
	turns     []*turn
	handoffs  []*handoff
	questions []*question
	tells     []*tell
	edges     []*Edge
}

func restoredObjects[T any](n int) []*T {
	rows := make([]*T, n)
	for i := range rows {
		rows[i] = new(T)
	}
	return rows
}

func savedRef[T any](r *checkpointReader, rows []*T, i int) *T {
	if i < 0 || i > len(rows) {
		r.valid = false
		return nil
	}
	if i == 0 {
		return nil
	}
	return rows[i-1]
}

func savedRefs[T any](r *checkpointReader, rows []*T, ids []int) []*T {
	var result []*T
	for _, i := range ids {
		value := savedRef(r, rows, i)
		r.valid = r.valid && value != nil
		result = append(result, value)
	}
	return result
}

func (r *checkpointReader) party(p savedParty) Party {
	return Party{member: savedRef(r, r.members, p.Member), outside: p.Outside, outsideMember: p.OutsideMember}
}

// RestoreCheckpoint restores the model field in isolation. The caller must
// reconcile the saved launch and roster with the current Staffing reading.
func RestoreCheckpoint(c Checkpoint) (*Team, error) {
	t := NewTeam(c.Launch)
	r := checkpointReader{valid: c.Launch != "",
		members: restoredObjects[Member](len(c.Members)), agents: restoredObjects[Agent](len(c.Agents)),
		turns: restoredObjects[turn](len(c.Turns)), handoffs: restoredObjects[handoff](len(c.Handoffs)),
		questions: restoredObjects[question](len(c.Questions)), tells: restoredObjects[tell](len(c.Tells)),
		edges: restoredObjects[Edge](len(c.Edges))}
	r.restoreRelations(c, t)
	t.members = savedRefs(&r, r.members, c.Roster)
	t.handoffs, t.edges = savedRefs(&r, r.handoffs, c.HandoffOrder), savedRefs(&r, r.edges, c.EdgeOrder)
	for _, entry := range c.Log {
		line := turnLogEntry{Kind: entry.Kind, At: entry.At, Turn: savedRef(&r, r.turns, entry.Turn),
			Handoff: savedRef(&r, r.handoffs, entry.Handoff), Member: savedRef(&r, r.members, entry.Member),
			Resolution: entry.Resolution, Reason: entry.Reason}
		if d := entry.Legacy; d != nil {
			line.Legacy = &DisplayTurn{Holder: r.party(d.HolderParty), From: r.party(d.FromParty), Since: d.Since, Why: d.Why,
				legacyDisplay: true, legacyHolder: d.Holder, legacyFrom: d.From}
		}
		if !validLogEntry(line) {
			r.valid = false
		}
		t.turnsLog = append(t.turnsLog, line)
	}
	for _, reply := range c.Hooks {
		if t.hookReplies == nil {
			t.hookReplies = make(map[hookKey]HookReplyDestination)
		}
		t.hookReplies[reply.Key] = reply.Destination
	}
	if !r.valid {
		return nil, errors.New("invalid turn-taking checkpoint reference")
	}
	return t, nil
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
