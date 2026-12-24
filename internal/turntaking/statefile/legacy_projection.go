package statefile

import (
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/turntaking"
)

// ProjectLegacy supplies the keys a v0.17 watcher reads. New displays read the
// model rather than interpreting this compatibility projection.
func ProjectLegacy(team *turntaking.Team, name string) LegacyState {
	return projectLegacy(team.DisplayReading(), team.Record(), name)
}

func projectLegacy(display turntaking.DisplayReading, record turntaking.TeamRecord, name string) LegacyState {
	view := LegacyState{
		Team: name, Holder: display.Holder, From: display.From, Why: display.Why, Since: display.Since,
		Opened: make(map[string][]LegacyOpening), Started: make(map[string]time.Time), Told: make(map[string]LegacyTell),
		Asked: make(map[string]LegacyQuestion), Rested: make(map[string]LegacyRest), Pending: make(map[string][]LegacyMessage),
		Handed: make(map[string]int), HandedReports: make(map[string]time.Time), Waiting: make(map[string]LegacyStop),
		Signaled: make(map[string]time.Time),
	}
	for _, h := range record.Openings {
		var openedAt time.Time
		if h.LegacyOpenedAt != nil {
			openedAt = *h.LegacyOpenedAt
		} else {
			openedAt = h.Message.LastAttempt
		}
		name := partyLabel(h.To)
		view.Opened[name] = append(view.Opened[name], LegacyOpening{By: partyLabel(h.From), At: openedAt})
	}
	for _, member := range record.Roster {
		projectLegacyMember(&view, member, record.Handoffs)
	}
	return view
}

func partyLabel(p turntaking.PartyRecord) string {
	if p.Member == nil {
		return "human"
	}
	return p.Member.Name
}

func projectLegacyMember(view *LegacyState, member *turntaking.MemberRecord, handoffs []*turntaking.HandoffRecord) {
	name := member.Name
	if member.LastTell != nil {
		view.Told[name] = LegacyTell{At: member.LastTell.At, To: partyLabel(member.LastTell.To)}
	}
	for _, h := range member.Box {
		msg := h.Message
		view.Pending[name] = append(view.Pending[name], LegacyMessage{From: partyLabel(msg.From), At: msg.At,
			Text: msg.Text, Direct: msg.Delivery == turntaking.DirectTell})
	}
	if q := member.Question; q != nil {
		saved := LegacyQuestion{At: q.AskedAt, Seq: legacySeq(q.Turn), Text: q.Turn.Reply}
		for _, candidate := range q.Candidates {
			saved.Candidates = append(saved.Candidates, candidate.Name)
		}
		for _, h := range q.Handoffs {
			if m := h.From.Member; m != nil && !slices.Contains(saved.Waiting, m.Name) {
				saved.Waiting = append(saved.Waiting, m.Name)
			}
		}
		view.Asked[name] = saved
	}
	if !member.PreviousStart.IsZero() {
		view.Started[name] = member.PreviousStart
	}
	if member.PreviousPane != nil {
		view.Handed[name] = member.PreviousPane.Seq
	}
	if member.PreviousReport != nil {
		view.HandedReports[name] = member.PreviousReport.ReportedAt
	}
	if a := member.Agent; a != nil {
		projectLegacyAgent(view, a, handoffs)
	}
}

func projectLegacyAgent(view *LegacyState, agent *turntaking.AgentRecord, handoffs []*turntaking.HandoffRecord) {
	name := agent.Member.Name
	// In the old file a hook read during working could overwrite started.
	at := agent.LastStart
	if !agent.LegacyStartFromHook.IsZero() {
		at = agent.LegacyStartFromHook
	}
	if !at.IsZero() {
		view.Started[name] = at
	}
	if agent.CompletedPane != nil {
		view.Handed[name] = agent.CompletedPane.Seq
	}
	if agent.CompletedReport != nil {
		view.HandedReports[name] = agent.CompletedReport.ReportedAt
	}
	if stop := agent.LegacyHanded; stop != nil {
		if stop.Kind == turntaking.ReportedDone {
			if stop.ReportedAt.After(view.HandedReports[name]) {
				view.HandedReports[name] = stop.ReportedAt
			}
		} else if agent.CompletedPane == nil || stop.SeenAt.After(agent.CompletedPane.SeenAt) {
			view.Handed[name] = stop.Seq
		}
	}
	if stop := agent.Stop; stop != nil && !sameWireStop(agent.LegacyHanded, stop) {
		view.Waiting[name] = LegacyStop{Seq: stop.Seq, At: stop.SeenAt, ReportedAt: stop.ReportedAt}
	}
	if !agent.LegacySignalAt.IsZero() {
		view.Signaled[name] = agent.LegacySignalAt
	}
	if last := agent.Last; last != nil && (last.LegacyRest || awaitingFold(agent, handoffs)) {
		view.Rested[name] = LegacyRest{Seq: legacySeq(last), At: last.End.At, Text: last.Reply}
	}
}

func legacySeq(turn *turntaking.TurnRecord) int {
	if turn.End != nil {
		if turn.End.ObservedSequence != nil {
			return *turn.End.ObservedSequence
		}
		if turn.End.Stop != nil {
			return turn.End.Stop.Seq
		}
	}
	return 0
}

func sameWireStop(old, current *turntaking.ObservedStop) bool {
	if old == nil || old.Kind != current.Kind {
		return false
	}
	if current.Kind == turntaking.ReportedDone {
		return !current.ReportedAt.After(old.ReportedAt)
	}
	return current.Seq == old.Seq
}

func awaitingFold(agent *turntaking.AgentRecord, handoffs []*turntaking.HandoffRecord) bool {
	last := agent.Last
	if agent.Member.Question != nil || last.Tell != nil || last.End.Route == turntaking.UnseenEndInference {
		return false
	}
	return slices.ContainsFunc(handoffs, func(h *turntaking.HandoffRecord) bool {
		return h.State == turntaking.Awaiting && h.Turn == nil && h.AcceptedDuring == last
	})
}
