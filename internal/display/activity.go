package display

import (
	"time"

	"github.com/aq2bq/hergy/internal/activity"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// ActivityRow is one row of the list: the judgement of one team and what the wire
// needs beside it.
type ActivityRow struct {
	Team activity.Team
	Turn *turntaking.DisplayReading

	Definition  string
	Error       string
	Project     domainplace.Project
	ProjectName string
	Place       domainplace.Place
	Workspace   ActivitySpace
}

// ActivityItems sorts the rows the way the screen lists them (2.2: the teams
// waiting for a human first, then the stopped ones, then the working ones) and
// turns them into the list's items, counting the band's two numbers on the way:
// the running teams, and the members that are waiting for the human.
func ActivityItems(rows []ActivityRow) ([]ActivityItem, int, int) {
	judged := make([]activity.Team, len(rows))
	byName := make(map[string]ActivityRow, len(rows))
	for i, row := range rows {
		judged[i] = row.Team
		byName[row.Team.Name.String()] = row
	}
	activity.Sort(judged)
	items := make([]ActivityItem, 0, len(judged))
	waiting := 0
	for _, judged := range judged {
		row := byName[judged.Name.String()]
		items = append(items, ActivityItemOf(row))
		waiting += WaitingMembers(judged)
	}
	return items, len(items), waiting
}

// WaitingMembers is how many of a team's members are waiting for the human: the
// ones Rex reports blocked, and the member that handed the turn over (2.1).
// Workers are not members: a worker that is blocked is not counted.
func WaitingMembers(t activity.Team) int {
	count := 0
	for _, node := range t.Nodes {
		if node.State.WaitsForHuman() {
			count++
		}
	}
	return count
}

// ActivityItemOf is one row of the list as the boundary writes it (spec-activity 3).
func ActivityItemOf(row ActivityRow) ActivityItem {
	t := row.Team
	item := ActivityItem{
		Name: t.Name.String(),

		Summary: ActivitySummary{
			Definition: row.Definition,
			State:      string(activity.TeamTerm(t.State)),
		},
		Error:       row.Error,
		Project:     row.Project,
		ProjectName: row.ProjectName,
		Place:       row.Place.API(),
		Workspace:   row.Workspace,
	}
	// いつから is left out for a working team and for one with no live agent
	// (2.2): a working node has no moment to read, and there is no last turn.
	if since := sinceOf(t); since != nil {
		item.Summary.Since = since
	}
	item.Summary.Turn = ActivityTurnFrom(row.Turn)
	return item
}

// ActivityTurnFrom is the tile's turn: the holder hergy's watcher keeps for this team
// (r-bc26), or nil for a team the watcher has not seen.
func ActivityTurnFrom(st *turntaking.DisplayReading) *ActivityTurn {
	turn, ok := st.Meaning()
	if !ok {
		return nil
	}
	return &ActivityTurn{Holder: st.Holder, From: st.From, Why: TurnReasonCode(st.Why), Text: ActivityTurnText(turn)}
}

// sinceOf omits the time for a working team or when the start is unknown.
func sinceOf(t activity.Team) *ActivitySince {
	if t.Last == "" || t.State == turntaking.TeamWorking || t.At.IsZero() {
		return nil
	}
	return &ActivitySince{Seconds: int64(t.Stalled.Seconds()), At: t.At.UnixMilli(), Lower: t.Lower}
}

// ActivityDetails shapes the focused team with the questions shown for its waiting members.
func ActivityDetails(t activity.Team, agents []activity.Agent, titles, from map[string]string, pane func(domainname.Seen) (string, error)) ActivityDoc {
	// Keep the one line the waiting row already shows, without returning the
	// pane's tail to the screen. The opened tile itself needs no pane content.
	main := mainAgent(t, agents)
	question := ""
	if main.String() != "" && (t.State == turntaking.WaitingAnswer || t.State == turntaking.WaitingTurn) {
		if text, err := pane(main); err == nil {
			question = AskingLine(text)
			if t.State == turntaking.WaitingAnswer {
				question = PermissionQuestion(text)
			}
		}
	}
	// A member waiting for an answer whose screen Rex cannot read, or whose
	// screen holds no line, still has a question: the row says the answer is not
	// on this screen rather than leaving the field empty (r-1db7 L5). The screen
	// writes no sentence of its own (spec-activity 3).
	if question == "" && t.State == turntaking.WaitingAnswer {
		question = i18n.T("web.activity.question_unread")
	}

	return ActivityDoc{
		Nodes: docNodes(t, titles, pane), Hired: docHired(t, t.Name, titles, from), Question: question,
	}
}

// mainAgent is the agent name of the member the line is about: the one the
// judgement named last, as Rex knows it. Empty when the team has no such
// member (a working team, or no live agent at all).
func mainAgent(t activity.Team, agents []activity.Agent) domainname.Seen {
	if t.Last == "" {
		return domainname.Seen{}
	}
	for _, agent := range agents {
		if agent.Node.String() == t.Last && agent.Agent.String() != "" {
			return agent.Agent
		}
	}
	return domainname.Seen{}
}

// docNodes shapes the members for the opened tile, reading questions only for nodes waiting for the human.
func docNodes(t activity.Team, titles map[string]string, pane func(domainname.Seen) (string, error)) []ActivityNode {
	out := make([]ActivityNode, 0, len(t.Nodes))
	for _, node := range t.Nodes {
		row := ActivityNode{
			Name: node.Name, Agent: node.Agent, State: string(node.State.Term()),
			At: activityMillis(node.At), Lower: node.Lower,
			Doing: titles[node.Agent.String()],
		}
		if node.State.WaitsForHuman() {
			row.Question = memberQuestion(node, pane)
		}
		out = append(out, row)
	}
	return out
}

func memberQuestion(node activity.Node, pane func(domainname.Seen) (string, error)) string {
	if text, err := pane(node.Agent); err == nil {
		question := AskingLine(text)
		if node.State == activity.Blocked {
			question = PermissionQuestion(text)
		}
		if question != "" {
			return question
		}
	}
	return i18n.T("web.activity.question_unread")
}

// docHired is a team's workers as the opened part shows them: the name without
// the team's own prefix (X1, 2.5), the member that added it, and its title.
func docHired(t activity.Team, teamName domainname.Seen, titles, from map[string]string) []ActivityNode {
	out := make([]ActivityNode, 0, len(t.Hired))
	for _, hired := range t.Hired {
		out = append(out, ActivityNode{
			Name:  domainname.ShortIn(hired.Agent, teamName).String(),
			Agent: hired.Agent,
			State: string(hired.State.Term()),
			At:    activityMillis(hired.At),
			Lower: hired.Lower,
			Doing: titles[hired.Agent.String()],
			From:  from[hired.Agent.String()],
		})
	}
	return out
}

func activityMillis(at time.Time) *int64 {
	if at.IsZero() {
		return nil
	}
	ms := at.UnixMilli()
	return &ms
}
