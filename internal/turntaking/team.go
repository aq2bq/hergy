// Package turntaking models a running team instance's handoffs without terminal I/O.
package turntaking

import (
	"cmp"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// Outside identifies the origin of input from outside this team instance.
type Outside uint8

// Outside parties include the human, a foreign member, and an unidentified sender.
const (
	// OutsideUnidentified preserves an outside sender without a known identity.
	OutsideUnidentified Outside = iota
	Human
	OutsideAgent
)

// Party identifies a participant or the choice to hand on to nobody.
type Party struct {
	member        *Member
	outside       Outside
	outsideMember staffing.MemberRef
	address       staffing.TeamAddress
	noOne         bool
}

// Party returns the member side of a handoff.
func (m *Member) Party() Party { return Party{member: m} }

// FromOutside returns a party outside the team instance.
func FromOutside(who Outside) Party { return Party{outside: who} }

// OutsideMember identifies a particular participant across the team instance boundary.
func OutsideMember(address staffing.TeamAddress, ref staffing.MemberRef) Party {
	return Party{outside: OutsideAgent, outsideMember: ref, address: address}
}

// NoOne is the choice to hand on to nobody.
func NoOne() Party { return Party{noOne: true} }

func (p Party) teamParty() bool { return p.address != (staffing.TeamAddress{}) }

func (p Party) waitsForReply() bool { return p.member != nil || p.teamParty() }

// Label names the party for display.
func (p Party) Label() string {
	if p.noOne {
		return "nobody"
	}
	if p.member != nil {
		return p.member.Name
	}
	if p.address != (staffing.TeamAddress{}) {
		return p.address.String()
	}
	if p.outsideMember.Name != "" {
		return p.outsideMember.Name
	}
	return "human"
}

// Readiness describes whether the agent can receive watcher input.
//
//hergy:observation Instance.ReadPanes for watcher decisions
//hergy:observation display/BandReadinessMark for watcher band marks
type Readiness uint8

// Readiness values are observations supplied by the watcher.
const (
	// Unknown and the remaining values are agent readings, not turn completions.
	Unknown Readiness = iota
	Working
	WaitingForPermission
	Idle
	Done
)

func (r Readiness) acceptsBox() bool { return r == Idle || r == Done }

// Agent is a single invocation of a team instance member.
type Agent struct {
	member                         *Member
	ref                            staffing.AgentRef
	exited                         bool
	exitSettled                    bool
	current                        *turn
	turns                          []*turn
	last                           *turn
	stop                           *ObservedStop
	readiness                      Readiness
	stoppedAt                      time.Time
	lastStart                      time.Time
	legacyStartFromHook            time.Time
	legacySignalAt                 time.Time
	legacyHanded                   *ObservedStop
	completedPane, completedReport *ObservedStop
}

// Ref returns Staffing’s identity for this invocation.
func (a *Agent) Ref() staffing.AgentRef { return a.ref }

// Member is one participation through agent replacements.
type Member struct {
	Name                         string
	team                         *Instance
	answerName                   string
	ref                          staffing.MemberRef
	previousStart                time.Time
	previousPane, previousReport *ObservedStop
	agent                        *Agent
	hire                         *Edge
	box                          []*message
	question                     *question
	waitingQuestions             []*question
	lastTell                     *tell
}

// SetAnswerName adds the known full spelling for question replies.
func (m *Member) SetAnswerName(name string) { m.answerName = name }

// Ref identifies the participation in Staffing.
func (m *Member) Ref() staffing.MemberRef { return m.ref }

// Agent returns the current invocation.
func (m *Member) Agent() *Agent { return m.agent }

// EdgeKind distinguishes a template edge from a hire.
type EdgeKind uint8

// Edge kinds identify the continuing source of a handoff route.
const (
	// DefinedEdge and HireEdge describe continuing routes for handoffs.
	DefinedEdge EdgeKind = iota
	HireEdge
)

// Edge is a continuing "hands the turn to" relation. Only a HireEdge
// supplies a default handoff at completion and a hirer as a candidate.
type Edge struct {
	Kind     EdgeKind
	Hire     staffing.HireRef
	From, To Party
}

// HandoffState describes what has happened to one handoff.
type HandoffState uint8

// Handoff states describe whether and how the handoff has ended.
const (
	// Awaiting and the remaining states record a handoff’s progress and outcomes.
	Awaiting HandoffState = iota
	Asked
	Passed
	ReturnedToOutside
	Rested
	Removed
)

// Handoff belongs to the recipient member. Turn binds one use of the handoff
// to an agent's turn. A flag on a member or a conversation is unnecessary.
type handoff struct {
	from           Party
	to             Party
	message        *message
	edge           *Edge
	turn           *turn
	state          HandoffState
	acceptedDuring *turn
	unseenEnd      *turn
	carriedFrom    *turn
	inference      HandoffInference
	legacyOpenedAt *time.Time
}

func (h *handoff) From() Party { return h.from }
func (h *handoff) To() Party   { return h.to }

// DisplayTurn is the compatibility projection for status and the watcher.
type DisplayTurn struct {
	Holder, From  Party
	Handoff       Handoff
	Since         time.Time
	Why           OutsideReason
	legacyFrom    string
	legacyHolder  string
	legacyDisplay bool
	teamPass      *turn
}

// Instance owns the turns and handoffs of one launch.
type Instance struct {
	launch         staffing.LaunchRef
	members        []*Member
	edges          []*Edge
	handoffs       []*handoff
	turnsLog       []turnLogEntry
	hookReplies    map[hookKey]HookReplyDestination
	teamCandidates map[staffing.MemberRef]TeamCandidates
	hasParent      bool
}

// NewInstance creates an empty turn-taking model for a launch.
func NewInstance(launch staffing.LaunchRef) *Instance { return &Instance{launch: launch} }

// Member looks up the exact participation, including its hire identity.
func (t *Instance) Member(ref staffing.MemberRef) *Member {
	for _, member := range t.members {
		if member.ref == ref {
			return member
		}
	}
	return nil
}

func (t *Instance) addMember(ref staffing.MemberRef, label string) *Member {
	if t.launch == "" || t.launch != ref.Launch || ref.Name == "" || label == "" || t.Member(ref) != nil || slices.ContainsFunc(t.turnsLog, func(entry turnLogEntry) bool {
		departed, ok := entry.Fact.(memberDepartedFact)
		return ok && departed.Member.ref == ref
	}) {
		return nil
	}
	member := &Member{Name: label, team: t, ref: ref}
	t.members = append(t.members, member)
	return member
}

// SetRegisteredTurnEdges applies Staffing's template edges to the current participants.
func (t *Instance) SetRegisteredTurnEdges(routes []staffing.TurnEdge) bool {
	var defined []Edge
	for _, route := range routes {
		from, to := t.Member(route.From), t.Member(route.To)
		if from != nil && to != nil {
			defined = append(defined, Edge{From: from.Party(), To: to.Party()})
		}
	}
	return t.SetDefinedEdges(defined)
}

// SetDefinedEdges updates the template routes for future handoff questions.
// Hire edges continue to follow the registered participation.
func (t *Instance) SetDefinedEdges(defined []Edge) bool {
	var edges []*Edge
	for _, edge := range t.edges {
		if edge.Kind == HireEdge {
			edges = append(edges, edge)
		}
	}
	for _, edge := range defined {
		edges = append(edges, &Edge{Kind: DefinedEdge, From: edge.From, To: edge.To})
	}
	if slices.EqualFunc(t.edges, edges, func(a, b *Edge) bool { return *a == *b }) {
		return false
	}
	t.edges = edges
	return true
}

func (t *Instance) hireEdge(hirerRef, workerRef staffing.MemberRef, hire staffing.HireRef) bool {
	hirer, worker := t.Member(hirerRef), t.Member(workerRef)
	if hirer == nil || worker == nil || hirer == worker || worker.hire != nil ||
		hire == (staffing.HireRef{}) || worker.ref.Hire != hire {
		return false
	}
	worker.hire = &Edge{Kind: HireEdge, Hire: hire, From: hirer.Party(), To: worker.Party()}
	t.edges = append(t.edges, worker.hire)
	return true
}

func (t *Instance) agent(ref staffing.AgentRef) *Agent {
	member := t.Member(ref.Member)
	if member != nil && member.agent != nil && member.agent.ref == ref {
		return member.agent
	}
	return nil
}

// placeAgent binds Staffing's invocation to the local turn state.
func (t *Instance) placeAgent(m *Member, ref staffing.AgentRef) *Agent {
	if m == nil || ref.Member != m.ref {
		return nil
	}
	for _, h := range t.handoffs {
		if h.to.member == m && h.state == Awaiting {
			h.turn = nil
		}
	}
	if prior := m.agent; prior != nil {
		if !prior.lastStart.IsZero() {
			m.previousStart = prior.lastStart
		}
		if prior.completedPane != nil {
			m.previousPane = prior.completedPane
		}
		if prior.completedReport != nil {
			m.previousReport = prior.completedReport
		}
		if stop := prior.legacyHanded; stop != nil {
			if stop.Kind == ReportedDone && (m.previousReport == nil || stop.ReportedAt.After(m.previousReport.ReportedAt)) {
				m.previousReport = stop
			} else if stop.Kind == PaneStop && prior.completedPane == nil {
				m.previousPane = stop
			}
		}
	}
	m.agent = &Agent{member: m, ref: ref}
	return m.agent
}

func (t *Instance) contains(m *Member) bool {
	return m != nil && t.Member(m.ref) == m
}

func (t *Instance) ownsAgent(a *Agent) bool {
	return a != nil && t.contains(a.member) && a.member.agent == a
}

// Awaiting lists handoffs whose input reached the recipient and whose
// question, if any, has yet to be heard.
func (t *Instance) Awaiting() []string {
	lines := make(map[*Member][]string)
	for _, h := range t.openings() {
		if h.from.waitsForReply() {
			line := h.from.Label() + " → " + h.to.member.Name
			if !slices.Contains(lines[h.to.member], line) {
				lines[h.to.member] = append(lines[h.to.member], line)
			}
		}
	}
	var out []string
	members := slices.Clone(t.members)
	slices.SortStableFunc(members, func(a, b *Member) int {
		return cmp.Compare(a.Name, b.Name)
	})
	for _, m := range members {
		out = append(out, lines[m]...)
	}
	return out
}

func (t *Instance) openings() []*handoff {
	queued := make(map[*handoff]bool)
	for _, member := range t.members {
		for _, question := range member.waitingQuestions {
			for _, h := range question.handoffs {
				queued[h] = true
			}
		}
	}
	var open []*handoff
	for _, h := range t.handoffs {
		if _, present := h.projectionOpeningAt(); present && (h.state == Awaiting || h.state == Asked && queued[h]) {
			open = append(open, h)
		}
	}
	return open
}

// retainParticipations keeps registered members even when no agent is visible.
func (t *Instance) retainParticipations(at time.Time, members ...*Member) bool {
	if len(t.members) == len(members) && slices.Equal(t.members, members) {
		return false
	}
	keep := func(p Party) bool { return p.member == nil || slices.Contains(members, p.member) }
	changed := false
	for _, m := range t.members {
		if !keep(m.Party()) {
			for _, msg := range m.box {
				msg.state = MessageRemoved
			}
			for _, q := range m.waitingQuestions {
				q.state = QuestionUnanswered
			}
			if m.agent != nil {
				t.turnsLog = append(t.turnsLog, turnLogEntry{At: at, Fact: memberDepartedFact{Member: m}})
			}
			m.agent, m.question, m.box, m.hire, m.waitingQuestions = nil, nil, nil, nil, nil
			changed = true
			continue
		}
		m.forgetDepartedParties(keep)

	}
	for _, h := range t.handoffs {
		if h.state != Removed && (!keep(h.from) || !keep(h.to)) {
			h.state = Removed
			if h.message != nil && (h.message.state == Submitted || h.message.state == Boxed) {
				h.message.state = MessageRemoved
			}
		}
	}
	t.edges = slices.DeleteFunc(t.edges, func(e *Edge) bool { return !keep(e.From) || !keep(e.To) })
	t.members = slices.DeleteFunc(t.members, func(m *Member) bool { return !keep(m.Party()) })
	return changed
}

func (m *Member) forgetDepartedParties(keep func(Party) bool) {

	if m.hire != nil && !keep(m.hire.From) {
		m.hire = nil
	}
	if m.lastTell != nil && !keep(m.lastTell.to) {
		m.lastTell = nil
	}
	if m.agent != nil {
		if turn := m.agent.current; turn != nil && turn.tell != nil && !keep(turn.tell.to) {
			turn.tell = nil
		}
	}
	m.box = slices.DeleteFunc(m.box, func(msg *message) bool {
		if keep(msg.from) {
			return false
		}
		msg.state = MessageRemoved
		return true
	})
	questions := slices.Clone(m.waitingQuestions)
	if m.question != nil {
		questions = append(questions, m.question)
	}
	for _, q := range questions {
		q.candidates = slices.DeleteFunc(q.candidates, func(c Party) bool { return !keep(c) })
		q.handoffs = slices.DeleteFunc(q.handoffs, func(h *handoff) bool { return !keep(h.from) })
	}
}

// TeamCandidates are the cross-team exits of a member with a human edge.
type TeamCandidates struct {
	Parent, Pair Party
}

// SetTeamCandidates supplies the allowed team choices and whether the launch has a parent.
func (t *Instance) SetTeamCandidates(choices map[staffing.MemberRef]TeamCandidates, hasParent bool) {
	t.teamCandidates, t.hasParent = choices, hasParent
}

// Candidates lists eligible destinations for a handoff question.
func (t *Instance) Candidates(member *Member, waiting []Party) []Party {
	out := slices.Clone(waiting)
	self := member.Party()
	add := func(candidate Party) {
		if candidate.member != nil && candidate != self && !slices.Contains(out, candidate) {
			out = append(out, candidate)
		}
	}
	for _, edge := range t.edges {
		if edge.Kind == DefinedEdge && edge.From == self {
			add(edge.To)
		}
	}
	if member.hire != nil {
		add(member.hire.From)
	}
	teams := t.teamCandidates[member.ref]
	for _, party := range [...]Party{teams.Parent, teams.Pair} {
		if party.teamParty() && !slices.ContainsFunc(out, func(current Party) bool { return current.address == party.address }) {
			out = append(out, party)
		}
	}
	return out
}
