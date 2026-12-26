package display

import (
	"time"

	"github.com/aq2bq/hergy/internal/activity"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/turntaking"
	"github.com/aq2bq/hergy/internal/words"
)

// ActivityRow is one row of the list: the judgement of one team instance and what the wire
// needs beside it.
type ActivityRow struct {
	Instance activity.Instance
	Turn     *turntaking.DisplayReading

	Template    string
	Error       string
	Project     domainplace.Project
	ProjectName string
	Place       domainplace.Place
	Workspace   ActivitySpace
}

// ActivityItems sorts the rows the way the screen lists them (2.2: the team instances
// waiting for a human first, then the stopped ones, then the working ones) and
// turns them into the list's items, counting the band's two numbers on the way:
// the running team instances, and the members that are waiting for the human.
func ActivityItems(rows []ActivityRow) ([]ActivityItem, int, int) {
	judged := make([]activity.Instance, len(rows))
	byName := make(map[string]ActivityRow, len(rows))
	for i, row := range rows {
		judged[i] = row.Instance
		byName[row.Instance.Name.String()] = row
	}
	activity.Sort(judged)
	items := make([]ActivityItem, 0, len(judged))
	waiting := 0
	for _, judged := range judged {
		row := byName[judged.Name.String()]
		row.Instance = judged
		items = append(items, ActivityItemOf(row))
		waiting += len(judged.Responses.Waiting)
	}
	return items, len(items), waiting
}

// ActivityItemOf is one row of the list as the boundary writes it (spec-activity 3).
func ActivityItemOf(row ActivityRow) ActivityItem {
	t := row.Instance
	item := ActivityItem{
		Name: t.Name.String(),

		Summary: ActivitySummary{
			Template:  row.Template,
			State:     string(activity.InstanceTerm(t.State)),
			BoardRank: t.BoardRank,
			StallHint: t.Responses.Stall != nil,
		},
		Error:       row.Error,
		Project:     row.Project,
		ProjectName: row.ProjectName,
		Place:       row.Place.API(),
		Workspace:   row.Workspace,
	}
	// いつから is left out for a working team instance and for one with no live agent
	// (2.2): a working node has no moment to read, and there is no last turn.
	if since := sinceOf(t); since != nil {
		item.Summary.Since = since
	}
	item.Summary.Turn = ActivityTurnFrom(row.Turn)
	return item
}

// ActivityTurnFrom is the tile's turn: the holder hergy's watcher keeps for this team instance
// (r-bc26), or nil for a team instance the watcher has not seen.
func ActivityTurnFrom(st *turntaking.DisplayReading) *ActivityTurn {
	turn, ok := st.Meaning()
	if !ok {
		return nil
	}
	return &ActivityTurn{Holder: st.Holder, From: st.From, Why: TurnReasonCode(st.Why), Text: ActivityTurnText(turn)}
}

// sinceOf omits the time for a working team instance or when the start is unknown.
func sinceOf(t activity.Instance) *ActivitySince {
	if t.Last == "" || t.State == turntaking.TeamWorking || t.At.IsZero() {
		return nil
	}
	return &ActivitySince{Seconds: int64(t.Stalled.Seconds()), At: t.At.UnixMilli(), Lower: t.Lower}
}

// ActivityDetails projects the chosen question sources and captured screens.
func ActivityDetails(t activity.Instance, titles, from map[string]string, screens map[turntaking.ActivityPane]string) ActivityDoc {
	primary := t.Responses.Primary
	question := questionFromScreen(primary.Question, screens[primary.ActivityPane])
	if question == "" && primary.Question == turntaking.PermissionQuestion {
		question = i18n.T("web.activity.question_unread")
	}
	document := ActivityDoc{
		Nodes: docNodes(t, titles, screens), Hired: docHired(t, t.Name, titles, from), Question: question,
		ReplyTargets: ActivityReplyTargets(t.Responses, false),
	}
	for i, response := range t.Responses.Waiting {
		document.ReplyTargets[i].Question = memberQuestion(response, screens)
	}
	if t.Responses.Stall != nil {
		document.LastActivityAt = activityMillis(t.Responses.Stall.Latest)
	}
	return document
}

// ActivityReplyTargets writes the domain's ordered response targets. The HQ
// reading supplies only its startup caption because it does not capture screens.
func ActivityReplyTargets(responses turntaking.HumanResponses, starting bool) []ActivityReplyTarget {
	caption := ""
	if starting {
		caption = words.TermStart.Text("ja") + "の途中で、このフォルダを信頼するかを聞いています"
	}
	var rows []ActivityReplyTarget
	for _, response := range responses.Waiting {
		kind := "turn"
		if response.Question == turntaking.PermissionQuestion {
			kind = "permission"
		}
		rows = append(rows, ActivityReplyTarget{Name: response.Member, Agent: response.Agent,
			Pane: string(response.Pane), Kind: kind, Question: caption})
	}
	return rows
}

func docNodes(t activity.Instance, titles map[string]string, screens map[turntaking.ActivityPane]string) []ActivityNode {
	out := make([]ActivityNode, 0, len(t.Nodes))
	for _, node := range t.Nodes {
		row := ActivityNode{
			Name: node.Name, Agent: node.Agent, State: string(node.State.Term()),
			At: activityMillis(node.At), Lower: node.Lower,
			Doing: titles[node.Agent.String()],
		}
		if response, ok := t.Responses.WaitingFor(node.Name); ok {
			row.Question = memberQuestion(response, screens)
		}
		out = append(out, row)
	}
	return out
}

func memberQuestion(response turntaking.HumanResponse, screens map[turntaking.ActivityPane]string) string {
	if question := questionFromScreen(response.Question, screens[response.ActivityPane]); question != "" {
		return question
	}
	return i18n.T("web.activity.question_unread")
}

func questionFromScreen(kind turntaking.HumanQuestion, text string) string {
	switch kind {
	case turntaking.PermissionQuestion:
		return PermissionQuestion(text)
	case turntaking.TurnQuestion:
		return AskingLine(text)
	default:
		return ""
	}
}

// docHired is a team instance's workers as the opened part shows them: the name without
// the team instance's own prefix (X1, 2.5), the member that added it, and its title.
func docHired(t activity.Instance, teamName domainname.Seen, titles, from map[string]string) []ActivityNode {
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
