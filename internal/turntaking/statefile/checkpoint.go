package statefile

import (
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// Checkpoint records relationships as IDs in the enclosing turns file. An ID
// belongs to this checkpoint only. Staffing's references identify participants
// and invocations independently of the writer's process.
type Checkpoint struct {
	Launch       staffing.LaunchRef `json:"Launch"`
	Roster       []int              `json:"Roster"`
	HandoffOrder []int              `json:"HandoffOrder"`
	EdgeOrder    []int              `json:"EdgeOrder"`
	Members      []savedMember      `json:"Members"`
	Agents       []savedAgent       `json:"Agents"`
	Turns        []savedTurn        `json:"Turns"`
	Handoffs     []savedHandoff     `json:"Handoffs"`
	Questions    []savedQuestion    `json:"Questions"`
	Tells        []savedTell        `json:"Tells"`
	Edges        []savedEdge        `json:"Edges"`
	Log          []savedLog         `json:"Log"`
	Hooks        []savedHook        `json:"Hooks"`
}

type savedParty struct {
	Member        int                  `json:"Member"`
	Outside       turntaking.Outside   `json:"Outside"`
	OutsideMember savedMemberRef       `json:"OutsideMember"`
	Address       staffing.TeamAddress `json:"Address,omitzero"`
}

type savedMember struct {
	Name             string             `json:"Name"`
	AnswerName       string             `json:"AnswerName"`
	Ref              savedMemberRef     `json:"Ref"`
	Agent            int                `json:"Agent"`
	Hire             int                `json:"Hire"`
	Question         int                `json:"Question"`
	LastTell         int                `json:"LastTell"`
	Box              []int              `json:"Box"`
	WaitingQuestions []int              `json:"WaitingQuestions"`
	PreviousStart    time.Time          `json:"PreviousStart"`
	PreviousPane     *savedObservedStop `json:"PreviousPane"`
	PreviousReport   *savedObservedStop `json:"PreviousReport"`
}

type savedAgent struct {
	Member              int                  `json:"Member"`
	Current             int                  `json:"Current"`
	Last                int                  `json:"Last"`
	StopTurn            int                  `json:"StopTurn"`
	Ref                 savedAgentRef        `json:"Ref"`
	Turns               []int                `json:"Turns"`
	Exited              bool                 `json:"Exited"`
	ExitSettled         bool                 `json:"ExitSettled"`
	Readiness           turntaking.Readiness `json:"Readiness"`
	StoppedAt           time.Time            `json:"StoppedAt"`
	LastStart           time.Time            `json:"LastStart"`
	LegacyStartFromHook time.Time            `json:"LegacyStartFromHook"`
	LegacySignalAt      time.Time            `json:"LegacySignalAt"`
	Stop                *savedObservedStop   `json:"Stop"`
	CompletedPane       *savedObservedStop   `json:"CompletedPane"`
	CompletedReport     *savedObservedStop   `json:"CompletedReport"`
	LegacyHanded        *savedObservedStop   `json:"LegacyHanded"`
}

type savedTurn struct {
	Agent       int                  `json:"Agent"`
	Tell        int                  `json:"Tell"`
	Answering   int                  `json:"Answering"`
	Start       turntaking.TurnStart `json:"Start"`
	StartedAt   time.Time            `json:"StartedAt"`
	End         *savedTurnEnd        `json:"End"`
	Reply       string               `json:"Reply"`
	Handoffs    []int                `json:"Handoffs"`
	SeenStopped bool                 `json:"SeenStopped"`
	LegacyRest  bool                 `json:"LegacyRest"`
}

type savedHandoff struct {
	From           savedParty                  `json:"From"`
	To             savedParty                  `json:"To"`
	Edge           int                         `json:"Edge"`
	Turn           int                         `json:"Turn"`
	AcceptedDuring int                         `json:"AcceptedDuring"`
	UnseenEnd      int                         `json:"UnseenEnd"`
	CarriedFrom    int                         `json:"CarriedFrom"`
	State          turntaking.HandoffState     `json:"State"`
	Inference      turntaking.HandoffInference `json:"Inference"`
	LegacyOpenedAt *time.Time                  `json:"LegacyOpenedAt"`
	Message        *savedMessage               `json:"Message"`
}

type savedMessage struct {
	From        savedParty              `json:"From"`
	To          savedParty              `json:"To"`
	Text        string                  `json:"Text"`
	At          time.Time               `json:"At"`
	LastAttempt time.Time               `json:"LastAttempt"`
	Delivery    turntaking.Delivery     `json:"Delivery"`
	State       turntaking.MessageState `json:"State"`
}

type savedQuestion struct {
	Turn            int                      `json:"Turn"`
	Handoffs        []int                    `json:"Handoffs"`
	Candidates      []int                    `json:"Candidates"`
	PartyCandidates []savedParty             `json:"PartyCandidates,omitempty"`
	AskedAt         time.Time                `json:"AskedAt"`
	State           turntaking.QuestionState `json:"State"`
}

type savedTell struct {
	From    savedParty `json:"From"`
	To      savedParty `json:"To"`
	At      time.Time  `json:"At"`
	Handoff int        `json:"Handoff"`
}

type savedEdge struct {
	Kind turntaking.EdgeKind `json:"Kind"`
	Hire savedHireRef        `json:"Hire"`
	From savedParty          `json:"From"`
	To   savedParty          `json:"To"`
}

type savedLog struct {
	Kind           turntaking.TurnLogKind     `json:"Kind"`
	At             time.Time                  `json:"At"`
	Turn           int                        `json:"Turn"`
	Handoff        int                        `json:"Handoff"`
	Member         int                        `json:"Member"`
	Resolution     turntaking.TurnResultKind  `json:"Resolution"`
	TeamResolution *turntaking.TurnResultKind `json:"TeamResolution,omitempty"`
	Reason         string                     `json:"Reason"`
	Legacy         *savedDisplay              `json:"Legacy"`
}

type savedDisplay struct {
	Holder      string     `json:"Holder"`
	From        string     `json:"From"`
	HolderParty savedParty `json:"HolderParty"`
	FromParty   savedParty `json:"FromParty"`
	Since       time.Time  `json:"Since"`
	Why         string     `json:"Why"`
}

type savedHook struct {
	Key         savedHookKey                    `json:"Key"`
	Destination turntaking.HookReplyDestination `json:"Destination"`
}

type savedHookKey struct {
	Agent savedAgentRef       `json:"Agent"`
	Fact  savedTurnDoneSignal `json:"Fact"`
}

type savedTurnDoneSignal struct {
	Launch       staffing.LaunchRef         `json:"Launch"`
	Label        string                     `json:"Label"`
	ID           staffing.InvocationID      `json:"ID"`
	Pane         staffing.PaneRef           `json:"Pane"`
	At           time.Time                  `json:"At"`
	Text         string                     `json:"Text"`
	Source       string                     `json:"Source"`
	Conversation staffing.ConversationCheck `json:"Conversation"`
}

type savedObservedStop struct {
	Kind       turntaking.StopKind `json:"Kind"`
	Seq        int                 `json:"Seq"`
	ReportedAt time.Time           `json:"ReportedAt"`
	SeenAt     time.Time           `json:"SeenAt"`
}

func saveObservedStop(stop *turntaking.ObservedStop) *savedObservedStop {
	if stop == nil {
		return nil
	}
	return &savedObservedStop{Kind: stop.Kind, Seq: stop.Seq, ReportedAt: stop.ReportedAt, SeenAt: stop.SeenAt}
}

func (stop *savedObservedStop) restore() *turntaking.ObservedStop {
	if stop == nil {
		return nil
	}
	return &turntaking.ObservedStop{Kind: stop.Kind, Seq: stop.Seq, ReportedAt: stop.ReportedAt, SeenAt: stop.SeenAt}
}

type savedTurnEnd struct {
	Route            turntaking.EndRoute `json:"Route"`
	At               time.Time           `json:"At"`
	Source           string              `json:"Source"`
	Stop             *savedObservedStop  `json:"Stop"`
	ObservedSequence *int                `json:"ObservedSequence"`
}

func saveTurnEnd(end *turntaking.TurnEnd) *savedTurnEnd {
	if end == nil {
		return nil
	}
	return &savedTurnEnd{
		Route: end.Route, At: end.At, Source: end.Source, Stop: saveObservedStop(end.Stop),
		ObservedSequence: end.ObservedSequence,
	}
}

func (end *savedTurnEnd) restore() *turntaking.TurnEnd {
	if end == nil {
		return nil
	}
	return &turntaking.TurnEnd{
		Route: end.Route, At: end.At, Source: end.Source, Stop: end.Stop.restore(),
		ObservedSequence: end.ObservedSequence,
	}
}

type checkpointWriter struct {
	save      Checkpoint
	members   map[*turntaking.MemberRecord]int
	agents    map[*turntaking.AgentRecord]int
	turns     map[*turntaking.TurnRecord]int
	handoffs  map[*turntaking.HandoffRecord]int
	questions map[*turntaking.QuestionRecord]int
	tells     map[*turntaking.TellRecord]int
	edges     map[*turntaking.EdgeRecord]int
}

// Checkpoint captures the facts and relationships owned by this team instance.
func captureCheckpoint(t turntaking.InstanceRecord) Checkpoint {
	w := checkpointWriter{
		save:    Checkpoint{Launch: t.Launch},
		members: make(map[*turntaking.MemberRecord]int), agents: make(map[*turntaking.AgentRecord]int), turns: make(map[*turntaking.TurnRecord]int),
		handoffs: make(map[*turntaking.HandoffRecord]int), questions: make(map[*turntaking.QuestionRecord]int), tells: make(map[*turntaking.TellRecord]int),
		edges: make(map[*turntaking.EdgeRecord]int),
	}
	for _, member := range t.Participations {
		w.save.Roster = append(w.save.Roster, w.member(member))
	}
	w.save.HandoffOrder = checkpointIDs(t.Handoffs, w.handoff)
	w.save.EdgeOrder = checkpointIDs(t.Edges, w.edge)
	for _, entry := range t.Log {
		line := savedLog{Kind: entry.Kind, At: entry.At, Turn: w.turn(entry.Turn),
			Handoff: w.handoff(entry.Handoff), Member: w.member(entry.Member),
			Resolution: entry.LegacyResolution(), Reason: outsideReasonCode(entry.Reason)}
		if line.Resolution != entry.Resolution {
			line.TeamResolution = &entry.Resolution
		}
		if d := entry.Legacy; d != nil {
			line.Legacy = &savedDisplay{Holder: d.Holder, From: d.From,
				HolderParty: w.party(d.HolderParty), FromParty: w.party(d.FromParty), Since: d.Since, Why: outsideReasonCode(d.Why)}
		}
		w.save.Log = append(w.save.Log, line)
	}
	for _, reply := range t.Hooks {
		w.save.Hooks = append(w.save.Hooks, savedHook{Key: savedHookKey{Agent: saveAgentRef(reply.Agent), Fact: savedTurnDoneSignal(reply.Signal)}, Destination: reply.Destination})
	}
	return w.save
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

func (w *checkpointWriter) party(p turntaking.PartyRecord) savedParty {
	return savedParty{Member: w.member(p.Member), Outside: p.Outside, OutsideMember: saveMemberRef(p.OutsideMember), Address: p.Address}
}

func (w *checkpointWriter) member(m *turntaking.MemberRecord) int {
	i, fresh := reserve(m, w.members, &w.save.Members)
	if fresh {
		value := savedMember{Name: m.Name, AnswerName: m.AnswerName, Ref: saveMemberRef(m.Ref), Agent: w.agent(m.Agent),
			Hire: w.edge(m.Hire), Question: w.question(m.Question), LastTell: w.tell(m.LastTell),
			WaitingQuestions: checkpointIDs(m.WaitingQuestions, w.question),
			PreviousStart:    m.PreviousStart, PreviousPane: saveObservedStop(m.PreviousPane), PreviousReport: saveObservedStop(m.PreviousReport)}
		for _, msg := range m.Box {
			value.Box = append(value.Box, w.handoff(msg))
		}
		w.save.Members[i-1] = value
	}
	return i
}

func (w *checkpointWriter) agent(a *turntaking.AgentRecord) int {
	i, fresh := reserve(a, w.agents, &w.save.Agents)
	if fresh {
		value := savedAgent{Member: w.member(a.Member), Ref: saveAgentRef(a.Ref), Current: w.turn(a.Current), Last: w.turn(a.Last),
			Turns: checkpointIDs(a.Turns, w.turn), Exited: a.Exited, ExitSettled: a.ExitSettled, Readiness: a.Readiness,
			StoppedAt: a.StoppedAt, LastStart: a.LastStart, LegacyStartFromHook: a.LegacyStartFromHook, LegacySignalAt: a.LegacySignalAt,
			Stop: saveObservedStop(a.Stop), CompletedPane: saveObservedStop(a.CompletedPane), CompletedReport: saveObservedStop(a.CompletedReport),
			LegacyHanded: saveObservedStop(a.LegacyHanded)}
		if a.Stop != nil {
			value.StopTurn = w.turn(a.StopTurn)
		}
		w.save.Agents[i-1] = value
	}
	return i
}

func (w *checkpointWriter) turn(tr *turntaking.TurnRecord) int {
	i, fresh := reserve(tr, w.turns, &w.save.Turns)
	if fresh {
		value := savedTurn{Agent: w.agent(tr.Agent), Tell: w.tell(tr.Tell), Answering: w.question(tr.Answering),
			Start: tr.Start, StartedAt: tr.StartedAt, End: saveTurnEnd(tr.End), Reply: tr.Reply,
			Handoffs: checkpointIDs(tr.Handoffs, w.handoff), SeenStopped: tr.SeenStopped, LegacyRest: tr.LegacyRest}
		w.save.Turns[i-1] = value
	}
	return i
}

func (w *checkpointWriter) handoff(h *turntaking.HandoffRecord) int {
	i, fresh := reserve(h, w.handoffs, &w.save.Handoffs)
	if fresh {
		value := savedHandoff{From: w.party(h.From), To: w.party(h.To), Edge: w.edge(h.Edge), Turn: w.turn(h.Turn),
			AcceptedDuring: w.turn(h.AcceptedDuring), UnseenEnd: w.turn(h.UnseenEnd), CarriedFrom: w.turn(h.CarriedFrom),
			State: h.State, Inference: h.Inference, LegacyOpenedAt: h.LegacyOpenedAt}
		if m := h.Message; m != nil {
			value.Message = &savedMessage{From: w.party(m.From), To: w.party(m.To), Text: m.Text, At: m.At,
				LastAttempt: m.LastAttempt, Delivery: m.Delivery, State: m.State}
		}
		w.save.Handoffs[i-1] = value
	}
	return i
}

func (w *checkpointWriter) question(q *turntaking.QuestionRecord) int {
	i, fresh := reserve(q, w.questions, &w.save.Questions)
	if fresh {
		value := savedQuestion{Turn: w.turn(q.Turn), Handoffs: checkpointIDs(q.Handoffs, w.handoff),
			Candidates: checkpointIDs(q.Candidates, w.member), AskedAt: q.AskedAt, State: q.State}
		for _, party := range q.PartyCandidates {
			value.PartyCandidates = append(value.PartyCandidates, w.party(party))
		}
		w.save.Questions[i-1] = value
	}
	return i
}

func (w *checkpointWriter) tell(t *turntaking.TellRecord) int {
	i, fresh := reserve(t, w.tells, &w.save.Tells)
	if fresh {
		value := savedTell{From: w.party(t.From), To: w.party(t.To), At: t.At, Handoff: w.handoff(t.Handoff)}
		w.save.Tells[i-1] = value
	}
	return i
}

func (w *checkpointWriter) edge(e *turntaking.EdgeRecord) int {
	i, fresh := reserve(e, w.edges, &w.save.Edges)
	if fresh {
		value := savedEdge{Kind: e.Kind, Hire: savedHireRef(e.Hire), From: w.party(e.From), To: w.party(e.To)}
		w.save.Edges[i-1] = value
	}
	return i
}

type checkpointReader struct {
	valid     bool
	members   []*turntaking.MemberRecord
	agents    []*turntaking.AgentRecord
	turns     []*turntaking.TurnRecord
	handoffs  []*turntaking.HandoffRecord
	questions []*turntaking.QuestionRecord
	tells     []*turntaking.TellRecord
	edges     []*turntaking.EdgeRecord
}

func restoredObjects[T any](n int) []*T {
	values := make([]T, n)
	rows := make([]*T, n)
	for i := range rows {
		rows[i] = &values[i]
	}
	return rows
}

func savedRef[T any](r *checkpointReader, rows []*T, id int) *T {
	if id < 0 || id > len(rows) {
		r.valid = false
		return nil
	}
	if id == 0 {
		return nil
	}
	return rows[id-1]
}

func savedRefs[T any](r *checkpointReader, rows []*T, ids []int) []*T {
	var result []*T
	for _, id := range ids {
		value := savedRef(r, rows, id)
		r.valid = r.valid && value != nil
		result = append(result, value)
	}
	return result
}

func (r *checkpointReader) party(p savedParty) turntaking.PartyRecord {
	return turntaking.PartyRecord{Member: savedRef(r, r.members, p.Member), Outside: p.Outside, OutsideMember: p.OutsideMember.restore(), Address: p.Address}
}

func restoreCheckpoint(c Checkpoint) (*turntaking.Instance, error) {
	r := checkpointReader{valid: c.Launch != "",
		members: restoredObjects[turntaking.MemberRecord](len(c.Members)), agents: restoredObjects[turntaking.AgentRecord](len(c.Agents)),
		turns: restoredObjects[turntaking.TurnRecord](len(c.Turns)), handoffs: restoredObjects[turntaking.HandoffRecord](len(c.Handoffs)),
		questions: restoredObjects[turntaking.QuestionRecord](len(c.Questions)), tells: restoredObjects[turntaking.TellRecord](len(c.Tells)),
		edges: restoredObjects[turntaking.EdgeRecord](len(c.Edges))}
	r.restoreRelations(c)
	record := turntaking.InstanceRecord{Launch: c.Launch, Participations: savedRefs(&r, r.members, c.Roster),
		Handoffs: savedRefs(&r, r.handoffs, c.HandoffOrder), Edges: savedRefs(&r, r.edges, c.EdgeOrder)}
	for _, entry := range c.Log {
		line := turntaking.TurnLogRecord{Kind: entry.Kind, At: entry.At, Turn: savedRef(&r, r.turns, entry.Turn),
			Handoff: savedRef(&r, r.handoffs, entry.Handoff), Member: savedRef(&r, r.members, entry.Member),
			Resolution: entry.Resolution, Reason: readOutsideReason(entry.Reason)}
		if entry.TeamResolution != nil {
			line.Resolution = *entry.TeamResolution
		}
		if d := entry.Legacy; d != nil {
			line.Legacy = &turntaking.LegacyDisplayRecord{Holder: d.Holder, From: d.From, HolderParty: r.party(d.HolderParty),
				FromParty: r.party(d.FromParty), Since: d.Since, Why: readOutsideReason(d.Why)}
		}
		record.Log = append(record.Log, line)
	}
	for _, reply := range c.Hooks {
		record.Hooks = append(record.Hooks, turntaking.HookRecord{Agent: reply.Key.Agent.restore(), Signal: staffing.TurnDoneSignal(reply.Key.Fact), Destination: reply.Destination})
	}
	if !r.valid {
		return nil, errors.New("invalid turn-taking checkpoint reference")
	}
	return turntaking.Restore(record)
}

func (r *checkpointReader) restoreRelations(c Checkpoint) {
	for i, row := range c.Handoffs {
		h := r.handoffs[i]
		*h = turntaking.HandoffRecord{From: r.party(row.From), To: r.party(row.To), Edge: savedRef(r, r.edges, row.Edge),
			Turn: savedRef(r, r.turns, row.Turn), AcceptedDuring: savedRef(r, r.turns, row.AcceptedDuring),
			UnseenEnd: savedRef(r, r.turns, row.UnseenEnd), CarriedFrom: savedRef(r, r.turns, row.CarriedFrom),
			State: row.State, Inference: row.Inference, LegacyOpenedAt: row.LegacyOpenedAt}
		if m := row.Message; m != nil {
			h.Message = &turntaking.MessageRecord{From: r.party(m.From), To: r.party(m.To), Text: m.Text, At: m.At,
				LastAttempt: m.LastAttempt, State: m.State, Delivery: m.Delivery}
		}
	}
	for i, row := range c.Members {
		*r.members[i] = turntaking.MemberRecord{Name: row.Name, AnswerName: row.AnswerName, Ref: row.Ref.restore(), Agent: savedRef(r, r.agents, row.Agent),
			Hire: savedRef(r, r.edges, row.Hire), Question: savedRef(r, r.questions, row.Question), LastTell: savedRef(r, r.tells, row.LastTell),
			Box: savedRefs(r, r.handoffs, row.Box), WaitingQuestions: savedRefs(r, r.questions, row.WaitingQuestions),
			PreviousStart: row.PreviousStart, PreviousPane: row.PreviousPane.restore(), PreviousReport: row.PreviousReport.restore()}
	}
	for i, row := range c.Agents {
		*r.agents[i] = turntaking.AgentRecord{Ref: row.Ref.restore(), Member: savedRef(r, r.members, row.Member), Current: savedRef(r, r.turns, row.Current),
			Last: savedRef(r, r.turns, row.Last), StopTurn: savedRef(r, r.turns, row.StopTurn), Turns: savedRefs(r, r.turns, row.Turns),
			Exited: row.Exited, ExitSettled: row.ExitSettled, Readiness: row.Readiness, StoppedAt: row.StoppedAt, LastStart: row.LastStart,
			LegacyStartFromHook: row.LegacyStartFromHook, LegacySignalAt: row.LegacySignalAt, LegacyHanded: row.LegacyHanded.restore(),
			Stop: row.Stop.restore(), CompletedPane: row.CompletedPane.restore(), CompletedReport: row.CompletedReport.restore()}
	}
	for i, row := range c.Turns {
		*r.turns[i] = turntaking.TurnRecord{Agent: savedRef(r, r.agents, row.Agent), Start: row.Start, StartedAt: row.StartedAt,
			End: row.End.restore(), Reply: row.Reply, Tell: savedRef(r, r.tells, row.Tell), Answering: savedRef(r, r.questions, row.Answering),
			Handoffs: savedRefs(r, r.handoffs, row.Handoffs), SeenStopped: row.SeenStopped, LegacyRest: row.LegacyRest}
	}
	for i, row := range c.Questions {
		*r.questions[i] = turntaking.QuestionRecord{Turn: savedRef(r, r.turns, row.Turn), Handoffs: savedRefs(r, r.handoffs, row.Handoffs),
			Candidates: savedRefs(r, r.members, row.Candidates), State: row.State, AskedAt: row.AskedAt}
		for _, party := range row.PartyCandidates {
			r.questions[i].PartyCandidates = append(r.questions[i].PartyCandidates, r.party(party))
		}
	}
	for i, row := range c.Tells {
		*r.tells[i] = turntaking.TellRecord{From: r.party(row.From), To: r.party(row.To), At: row.At, Handoff: savedRef(r, r.handoffs, row.Handoff)}
	}
	for i, row := range c.Edges {
		*r.edges[i] = turntaking.EdgeRecord{Kind: row.Kind, Hire: staffing.HireRef(row.Hire), From: r.party(row.From), To: r.party(row.To)}
	}
}
