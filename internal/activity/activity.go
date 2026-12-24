// Package activity renders the Turn-taking judgement and the observed roster.
package activity

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/settings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
)

// NodeState is one node's live state, for the figure's overlay.
type NodeState int

const (
	// Absent is a node no agent is live for.
	Absent NodeState = iota
	// Idle is an agent stopped (idle, done, or a state Rex does not know).
	Idle
	// Active is an agent working.
	Active
	// Blocked is an agent waiting for the human (a permission or an input).
	Blocked
	// HandedOver is the node that handed the turn to the human, with the team
	// waiting for it.
	HandedOver
)

// WaitsForHuman reports whether a human needs to respond to this node.
func (s NodeState) WaitsForHuman() bool {
	return s == Blocked || s == HandedOver
}

// Agent is one live agent of the team, as the caller read it from Rex.
type Agent struct {
	// Agent is the name Rex knows the agent by: "<team>-<member>".
	Agent domainname.Seen
	// Node is the graph node the agent is, by its name: a member's short name.
	// Empty means the agent is no node of this graph (a hired worker).
	Node domainname.Seen
	// Status is Rex's agent_status: working, idle, blocked, done, or unknown.
	Status string
	// Seq is Rex's state_change_seq: the greater it is, the more recently the
	// agent changed state.
	Seq  int
	Pane staffing.PaneRef
}

// Watch is when the caller first saw an agent's current state.
type Watch struct {
	At time.Time
	// Lower says that time is when the caller began watching: the agent was
	// already in that state, so the real length may be longer.
	Lower bool
}

// Input is everything the judgement reads (設計 5.2).
type Input struct {
	// Team is the team's name.
	Team domainname.Seen
	// Graph supplies the definition's nodes for the figure.
	Graph *settings.Graph
	// Agents are the live agents of the team. An agent whose Node is empty (a
	// hired worker) counts for whether the team works or waits, and stands in
	// the line by its agent name.
	Agents []Agent
	// Seen is when each agent's current state was first seen, by agent name.
	Seen map[string]Watch
	// Now is when the judgement is made.
	Now      time.Time
	Turn     *turntaking.DisplayReading
	Watching bool
}

// Node is one node of the team, with its live state.
type Node struct {
	Name string
	// Human says the node hands the turn to the human.
	Human bool
	State NodeState
	// Agent is the live agent's name, empty when none.
	Agent domainname.Seen
	Seq   int
	// At is when this state began, as the caller first saw it (6 A2), for the
	// states the screen shows a moment for: a node that is stopped or waiting
	// for the human. It is zero for a working node and for one with no agent.
	At time.Time
	// Lower says At is when the watching began: the state was already there, so
	// the real moment is somewhere before it (6 A2, A4).
	Lower bool
}

// Team is one team's activity (設計 5.2).
type Team struct {
	Name      domainname.Seen
	State     turntaking.TeamActivity
	Responses turntaking.HumanResponses
	// Line is the one line the section shows.
	Line string
	// Last is the blocked node, the turn's sender for a human turn, or the
	// last stopped node for a stalled team. It may be empty.
	Last string
	// Stalled is how long the node the line is about has been where it is.
	Stalled time.Duration
	// Lower says Stalled is a lower bound: the state was already there when the
	// caller began watching.
	Lower bool
	// At is when that state began, as the caller first saw it (6 A2), for the
	// row's "13:34 から"/"13:34 より前". It is zero when no agent is live.
	At time.Time
	// Nodes is the graph's nodes: the ones waiting for the human first, then the
	// working ones, then the stopped ones, then the ones with no agent.
	Nodes []Node
	// Hired is the live agents that are no node of the graph, by the agent name
	// Rex knows them by: the workers a member hired (3.2). The screen lists
	// each under the workers: node of the member that hired it.
	Hired []Node
}

// Of renders the judgement for a team from its observed roster.
func Of(in Input) Team {
	lives := livesOf(in)
	members := make([]turntaking.ActivityObservation, len(lives))
	for i, member := range lives {
		watch, seen := in.Seen[member.agent.String()]
		members[i] = turntaking.ActivityObservation{
			Label: member.name, Short: domainname.ShortIn(member.agent, in.Team).String(), Sequence: member.seq,
			Crew: !member.hired, Pane: turntaking.ActivityPane{Member: member.name, Agent: member.agent.String(), Pane: member.pane},
			Working: member.state == Active, Blocked: member.state == Blocked, Stopped: member.state == Idle,
			SeenAt: watch.At, Seen: seen, Lower: watch.Lower,
		}
	}
	judgement := turntaking.JudgeActivity(in.Turn, in.Watching, members, in.Now)
	panes := make([]turntaking.ActivityPane, 0, len(in.Agents))
	for _, agent := range in.Agents {
		panes = append(panes, turntaking.ActivityPane{Member: agent.Node.String(), Agent: agent.Agent.String(), Pane: agent.Pane})
	}
	timing := judgement.Timing()
	label, selected := judgement.Member()
	team := Team{Name: in.Team, State: judgement.State(), Last: label, At: timing.At, Stalled: timing.Elapsed, Lower: timing.Lower, Responses: judgement.Responses(members, panes, in.Graph != nil)}
	length := durationWords(timing)
	switch team.State {
	case turntaking.WaitingAnswer:
		team.Line = i18n.Tf("activity.line_stuck", label, length)
	case turntaking.WaitingTurn:
		team.Line = TeamText(team.State)
		if selected {
			team.Line = i18n.Tf("activity.line_waiting_human", label, length)
		}
	case turntaking.TeamWorking:
		team.Line = workingLine(lives)
	case turntaking.Stalled:
		team.Line = i18n.Tf("activity.line_no_agent", in.Team)
		if selected {
			team.Line = i18n.Tf("activity.line_team_stuck", length) + i18n.Tf("activity.line_last_turn", label)
		}
	}
	for i, member := range members {
		if judgement.HandedOver(member) {
			lives[i].state = HandedOver
		}
	}
	team.Nodes = nodesOf(in, lives)
	team.Hired = hiredOf(lives)
	return team
}

// Sort puts teams in the order of 5.2: the teams waiting for a human first, the
// one waiting longest first; then the stopped ones, the one stopped longest
// first; then the working ones. Teams of the same state and length are ordered
// by name, so the list holds still between one draw and the next.
func Sort(teams []Team) {
	slices.SortFunc(teams, func(a, b Team) int {
		if d := cmp.Compare(group(a.State), group(b.State)); d != 0 {
			return d
		}
		if d := cmp.Compare(b.Stalled, a.Stalled); d != 0 {
			return d
		}
		if d := cmp.Compare(waitOrder(a.State), waitOrder(b.State)); d != 0 {
			return d
		}
		return cmp.Compare(a.Name.String(), b.Name.String())
	})
}

// group is where a state stands in the list: the two waits for the human are
// one group (5.2).
func group(state turntaking.TeamActivity) int {
	switch state {
	case turntaking.WaitingAnswer, turntaking.WaitingTurn:
		return 0
	case turntaking.Stalled:
		return 1
	default:
		return 2
	}
}

// waitOrder puts permission waits first when duration cannot break the tie.
func waitOrder(state turntaking.TeamActivity) int {
	if state == turntaking.WaitingAnswer {
		return 0
	}
	return 1
}

// live is one agent of the team, with the node it is and its state.
type live struct {
	name  string // the node's name, or the agent name when it is no node
	agent domainname.Seen
	pane  staffing.PaneRef
	seq   int
	state NodeState
	human bool      // the node hands the turn to the human
	hired bool      // the agent is no node of the graph: a worker a member hired
	at    time.Time // when this state began, for the states the screen dates
	lower bool      // at is when the watching began: the real moment is before it
}

// livesOf is the live agents, the graph's members first (in the graph's order,
// the way the figure reads), then the agents with no node.
func livesOf(in Input) []live {
	members := memberNames(in)
	byNode := map[string]Agent{}
	var others []Agent
	for _, agent := range in.Agents {
		if slices.Contains(members, agent.Node) {
			byNode[agent.Node.String()] = agent
			continue
		}
		others = append(others, agent)
	}
	lives := make([]live, 0, len(members)+len(others))
	for _, member := range members {
		human := false
		if in.Graph != nil {
			human = handsToHuman(in.Graph, member.String())
		}
		l := live{name: member.String(), state: Absent, human: human}
		if agent, ok := byNode[member.String()]; ok {
			l.agent, l.pane, l.seq, l.state = agent.Agent, agent.Pane, agent.Seq, stateOf(rexclient.ParseStatus(agent.Status))
			l.at, l.lower = atOf(l.state, in.Seen, agent.Agent)
		}
		lives = append(lives, l)
	}
	for _, agent := range others {
		state := stateOf(rexclient.ParseStatus(agent.Status))
		at, lower := atOf(state, in.Seen, agent.Agent)
		lives = append(lives, live{
			name: agent.Agent.String(), agent: agent.Agent, pane: agent.Pane, seq: agent.Seq, state: state,
			hired: true, at: at, lower: lower,
		})
	}
	return lives
}

// atOf is when a node's state began, for the states the screen shows a moment
// for: a node that is stopped or waiting for the human. A working node and one
// with no agent have no such moment (2.5), and a caller that handed no watch for
// the agent knows none (6 A2).
func atOf(state NodeState, seen map[string]Watch, agent domainname.Seen) (time.Time, bool) {
	if state != Idle && state != Blocked {
		return time.Time{}, false
	}
	watch := seen[agent.String()]
	return watch.At, watch.Lower
}

// hiredOf is the live agents that are no node of the graph, by their Rex
// names: the workers a member hired, which the team screen lists under the
// member that hired them (3.2). The order is the nodes' own (6 A3): waiting for
// the human first, then working, then stopped, and the last one to stop first.
func hiredOf(lives []live) []Node {
	var out []Node
	for _, l := range lives {
		if !l.hired {
			continue
		}
		out = append(out, Node{Name: l.name, State: l.state, Agent: l.agent, Seq: l.seq, At: l.at, Lower: l.lower})
	}
	slices.SortStableFunc(out, stopOrder)
	return out
}

// nodesOf is the graph's members as nodes, with their states, in the order 5.2
// lists them: waiting for the human first, then working, then stopped, then the
// ones with no agent. Within one state the one that stopped last comes first (6
// A3), so a person reads the freshest stop at the top.
func nodesOf(in Input, lives []live) []Node {
	state := map[string]live{}
	for _, l := range lives {
		state[l.name] = l
	}
	members := memberNames(in)
	nodes := make([]Node, 0, len(members))
	for _, member := range members {
		l := state[member.String()]
		nodes = append(nodes, Node{
			Name: member.String(), Human: l.human, State: l.state, Agent: l.agent, Seq: l.seq, At: l.at, Lower: l.lower,
		})
	}
	slices.SortStableFunc(nodes, stopOrder)
	return nodes
}

// stopOrder is the order of one state's nodes and workers (6 A3): waiting for
// the human first, then working, then stopped, then the ones with no agent, and
// within one state the one whose state_change_seq is greatest first — it stopped
// last. The name settles two that share a seq, so the list holds still between
// one read and the next.
func stopOrder(a, b Node) int {
	if d := cmp.Compare(nodeRank(a.State), nodeRank(b.State)); d != 0 {
		return d
	}
	if d := cmp.Compare(b.Seq, a.Seq); d != 0 {
		return d
	}
	return cmp.Compare(a.Name, b.Name)
}

// nodeRank is where a node stands in a team's node list (5.2: the nodes waiting
// for the human first).
func nodeRank(state NodeState) int {
	if state.WaitsForHuman() {
		return 0
	}
	switch state {
	case Active:
		return 1
	case Idle:
		return 2
	default:
		return 3
	}
}

// workingLine is the one line of a working team: each live node with what it is
// doing, the working ones first ("lead が仕事中・spec が止まっています").
func workingLine(lives []live) string {
	parts := make([]string, 0, len(lives))
	for _, rank := range []NodeState{Active, Idle} {
		for _, l := range lives {
			if l.state == rank {
				parts = append(parts, i18n.Tf("activity.node_state", l.name, stateWord(rank)))
			}
		}
	}
	return strings.Join(parts, i18n.T("activity.node_separator"))
}

// stateWord is what a node is doing, as the line reads it.
func stateWord(state NodeState) string {
	if state == Active {
		return i18n.T("activity.working")
	}
	return i18n.T("activity.stopped")
}

// stateOf projects the Rex report to the Activity node state. A live agent
// without a working or permission observation appears stopped, including a
// done, error, absent, or unrecognized report.
func stateOf(status rexclient.Status) NodeState {
	switch turnrex.ActivityState(status) {
	case turntaking.ActivityWorking:
		return Active
	case turntaking.ActivityBlocked:
		return Blocked
	case turntaking.ActivityStopped:
		return Idle
	}
	return Absent
}

// handsToHuman is whether the graph holds a turn from this member to the human.
func handsToHuman(g *settings.Graph, name string) bool {
	for _, edge := range g.Out(settings.NodeID{Kind: settings.KindMember, Name: name}) {
		if edge.To == (settings.Human{}).ID() {
			return true
		}
	}
	return false
}

// durationWords renders a known wait, including lower bounds.
func durationWords(timing turntaking.ActivityTiming) string {
	if !timing.Known {
		return i18n.T("activity.unknown_length")
	}
	return durationText(timing.Elapsed, timing.Lower)
}

// durationText is how long a state has lasted, as a person reads it ("25 分",
// "1 時間 5 分", "30 秒"), with "以上" saying it is a lower bound: the state was
// already there when the watching began, so the real length may be longer (5.2).
func durationText(d time.Duration, lower bool) string {
	switch {
	case d >= time.Hour:
		hours, minutes := int(d/time.Hour), int(d%time.Hour/time.Minute)
		if minutes == 0 {
			return markLower(count(hours, "activity.hour", "activity.hours"), lower)
		}
		return markLower(i18n.Tf("activity.hours_minutes",
			count(hours, "activity.hour", "activity.hours"),
			count(minutes, "activity.minute", "activity.minutes")), lower)
	case d >= time.Minute:
		return markLower(count(int(d/time.Minute), "activity.minute", "activity.minutes"), lower)
	default:
		// The seconds of a length under a minute are shown rather than rounded,
		// so a node that just stopped does not read as "0 分".
		return markLower(count(max(int(d/time.Second), 1), "activity.second", "activity.seconds"), lower)
	}
}

// count is one number with the word for it: the singular word when it is one.
// The singular words carry the number themselves ("1 minute"), so nothing is
// formatted into them.
func count(n int, singular, plural string) string {
	if n == 1 {
		return i18n.T(singular)
	}
	return i18n.Tf(plural, n)
}

// markLower says a length is a lower bound.
func markLower(text string, lower bool) string {
	if !lower {
		return text
	}
	return i18n.Tf("activity.or_more", text)
}

// memberNames keeps unreadable definitions as observations rather than inventing
// MemberNodes. A nil graph means the only known rows are the observed agents.
func memberNames(in Input) []domainname.Seen {
	var out []domainname.Seen
	if in.Graph == nil {
		for _, agent := range in.Agents {
			if agent.Node.String() != "" {
				out = append(out, agent.Node)
			}
		}
		return out
	}
	for _, member := range in.Graph.Members {
		out = append(out, member.Name.Observation())
	}
	return out
}
