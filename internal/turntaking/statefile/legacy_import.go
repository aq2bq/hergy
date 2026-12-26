package statefile

import (
	"errors"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// LegacyRoster supplies the current registrations for interpreting an old file.
type LegacyRoster struct {
	Launch  staffing.LaunchRef
	Name    string
	Members []staffing.Participation
	ReadAt  time.Time
}

// ImportLegacy reads a v0.17 turns file under the current Staffing roster.
// Names and timestamps establish inferences, because the old file records no
// identity for the invocation, hire, or turn.
func ImportLegacy(old LegacyState) (*turntaking.Instance, error) {
	if old.Roster.Launch == "" || old.Instance == "" || old.Instance != old.Roster.Name {
		return nil, errors.New("legacy turns team does not match a Staffing launch")
	}
	record := turntaking.InstanceRecord{Launch: old.Roster.Launch}
	members := make(map[string]*turntaking.MemberRecord, len(old.Roster.Members))
	byRef := make(map[staffing.MemberRef]*turntaking.MemberRecord, len(old.Roster.Members))
	for _, reg := range old.Roster.Members {
		if reg.Label == "" || reg.Member.Name == "" || reg.Member.Launch != record.Launch || reg.Agent != (staffing.AgentRef{}) && reg.Member != reg.Agent.Member ||
			members[reg.Label] != nil || byRef[reg.Member] != nil {
			return nil, errors.New("legacy turns roster contains an invalid or ambiguous member")
		}
		member := &turntaking.MemberRecord{Name: reg.Label, Ref: reg.Member}
		if reg.Agent != (staffing.AgentRef{}) {
			member.Agent = &turntaking.AgentRecord{Ref: reg.Agent, Member: member}
		}
		members[reg.Label], byRef[reg.Member] = member, member
		record.Participations = append(record.Participations, member)
	}
	for _, reg := range old.Roster.Members {
		hirer, worker := byRef[reg.Hirer], byRef[reg.Member]
		if hirer != nil && hirer != worker && worker.Ref.Hire != (staffing.HireRef{}) {
			worker.Hire = &turntaking.EdgeRecord{Kind: turntaking.HireEdge, Hire: worker.Ref.Hire,
				From: turntaking.PartyRecord{Member: hirer}, To: turntaking.PartyRecord{Member: worker}}
			record.Edges = append(record.Edges, worker.Hire)
		}
	}
	importLegacyDisplay(&record, old, members)
	for _, member := range record.Participations {
		if member.Agent != nil {
			importLegacyAgent(member.Agent, old)
			if current := member.Agent.Current; current != nil {
				member.Agent.Turns = append(member.Agent.Turns, current)
			}
		}
		importLegacyHandoffs(&record, old, member, members)
		if saved, ok := old.Asked[member.Name]; ok && member.Agent != nil {
			importLegacyQuestion(&record, members, member.Agent, saved)
		}
		if saved, ok := old.Told[member.Name]; ok {
			if recipient, known := legacyParty(members, saved.To); known {
				member.LastTell = &turntaking.TellRecord{From: turntaking.PartyRecord{Member: member}, To: recipient, At: saved.At}
			}
		}
	}
	return turntaking.Restore(record)
}

func importLegacyDisplay(record *turntaking.InstanceRecord, old LegacyState, members map[string]*turntaking.MemberRecord) {
	if old.Holder != "" && old.Holder != "human" && members[old.Holder] == nil {
		old.Holder, old.From, old.Why, old.Since = "human", old.Holder, outsideReasonCode(turntaking.Unanswered), old.Roster.ReadAt
	}
	if old.Holder == "" && old.From == "" && old.Since.IsZero() && old.Why == "" {
		return
	}
	holder, _ := legacyParty(members, old.Holder)
	from, _ := legacyParty(members, old.From)
	display := &turntaking.LegacyDisplayRecord{Holder: old.Holder, From: old.From, HolderParty: holder, FromParty: from,
		Since: old.Since, Why: readOutsideReason(old.Why)}
	record.Log = append(record.Log, turntaking.TurnLogRecord{Kind: turntaking.LegacyDisplayRead, At: old.Since, Legacy: display})
}

func importLegacyHandoffs(record *turntaking.InstanceRecord, old LegacyState, m *turntaking.MemberRecord, members map[string]*turntaking.MemberRecord) {
	for _, opening := range old.Opened[m.Name] {
		h := inferLegacyHandoff(record, members, m, opening.By)
		if h == nil {
			continue
		}
		// The old opening survived delivery. Its original text is absent.
		h.LegacyOpenedAt = &opening.At
		a := m.Agent
		if a == nil {
			continue
		}
		if a.Current != nil && !opening.At.After(a.LastStart) {
			h.Turn = a.Current
			a.Current.Handoffs = append(a.Current.Handoffs, h)
		} else if a.Last != nil && a.Last.LegacyRest && !a.LastStart.IsZero() &&
			opening.At.After(a.LastStart) && !opening.At.After(a.Last.End.At) {
			h.AcceptedDuring = a.Last
		}
	}
	for _, pending := range old.Pending[m.Name] {
		h := inferLegacyHandoff(record, members, m, pending.From)
		if h == nil {
			continue
		}
		kind := turntaking.QuestionDelivery
		if pending.Direct {
			kind = turntaking.DirectTell
		}
		h.Message = &turntaking.MessageRecord{From: h.From, To: h.To, Text: pending.Text, At: pending.At, Delivery: kind, State: turntaking.Boxed}
		m.Box = append(m.Box, h)
	}
}

func legacyParty(members map[string]*turntaking.MemberRecord, name string) (turntaking.PartyRecord, bool) {
	if name == "human" {
		return turntaking.PartyRecord{Outside: turntaking.OutsideUnidentified}, true
	}
	if m := members[name]; m != nil {
		return turntaking.PartyRecord{Member: m}, true
	}
	return turntaking.PartyRecord{}, false
}

func inferLegacyHandoff(record *turntaking.InstanceRecord, roster map[string]*turntaking.MemberRecord, to *turntaking.MemberRecord, by string) *turntaking.HandoffRecord {
	from, ok := legacyParty(roster, by)
	if !ok {
		return nil
	}
	h := &turntaking.HandoffRecord{From: from, To: turntaking.PartyRecord{Member: to},
		State: turntaking.Awaiting, Inference: turntaking.LegacyHandoffInference}
	record.Handoffs = append(record.Handoffs, h)
	return h
}

func importLegacyAgent(a *turntaking.AgentRecord, old LegacyState) {
	name := a.Member.Name
	a.LastStart = old.Started[name]
	if seq, ok := old.Handed[name]; ok {
		a.CompletedPane = &turntaking.ObservedStop{Kind: turntaking.PaneStop, Seq: seq}
	}
	if reported, ok := old.HandedReports[name]; ok {
		a.CompletedReport = &turntaking.ObservedStop{Kind: turntaking.ReportedDone, ReportedAt: reported}
	}
	a.LegacySignalAt = old.Signaled[name]
	if !a.LegacySignalAt.IsZero() {
		// Signaled records a hook read by the old watcher, but no turn ID or written time.
		a.Last = &turntaking.TurnRecord{Agent: a, Start: turntaking.LegacyStartInference,
			End: &turntaking.TurnEnd{Route: turntaking.LegacyEndInference}}
	}
	if rest, ok := old.Rested[name]; ok {
		if a.Last == nil {
			a.Last = &turntaking.TurnRecord{Agent: a, Start: turntaking.LegacyStartInference,
				End: &turntaking.TurnEnd{Route: turntaking.LegacyEndInference}}
		}
		a.Last.End.At = rest.At
		a.Last.End.Stop = &turntaking.ObservedStop{Kind: turntaking.PaneStop, Seq: rest.Seq}
		a.Last.Reply, a.Last.LegacyRest = rest.Text, true
	}
	if wait, ok := old.Waiting[name]; ok {
		a.Current = &turntaking.TurnRecord{Agent: a, Start: turntaking.LegacyStartInference, StartedAt: a.LastStart}
		a.Stop = &turntaking.ObservedStop{Kind: turntaking.PaneStop, Seq: wait.Seq, SeenAt: wait.At, ReportedAt: wait.ReportedAt}
		a.StopTurn = a.Current
		if !wait.ReportedAt.IsZero() {
			a.Stop.Kind = turntaking.ReportedDone
		}
		return
	}
	startAfterHook := !a.LegacySignalAt.IsZero() && a.LastStart.After(a.LegacySignalAt)
	question, asked := old.Asked[name]
	startAfterQuestion := asked && a.LastStart.After(question.At)
	onlyStart := !asked && !a.LastStart.IsZero() && a.Last == nil && a.CompletedPane == nil && a.CompletedReport == nil
	if startAfterHook || startAfterQuestion || onlyStart {
		a.Current = &turntaking.TurnRecord{Agent: a, Start: turntaking.LegacyStartInference, StartedAt: a.LastStart}
	}
}

func importLegacyQuestion(record *turntaking.InstanceRecord, roster map[string]*turntaking.MemberRecord, a *turntaking.AgentRecord, saved LegacyQuestion) {
	finished := &turntaking.TurnRecord{Agent: a, Start: turntaking.LegacyStartInference, Reply: saved.Text,
		End: &turntaking.TurnEnd{Route: turntaking.LegacyEndInference, At: saved.At}}
	if saved.Seq != 0 {
		finished.End.Stop = &turntaking.ObservedStop{Kind: turntaking.PaneStop, Seq: saved.Seq}
	}
	q := &turntaking.QuestionRecord{Turn: finished, AskedAt: saved.At, State: turntaking.QuestionAsked}
	for _, name := range saved.Candidates {
		if m := roster[name]; m != nil && !slices.Contains(q.Candidates, m) {
			q.Candidates = append(q.Candidates, m)
		}
	}
	for _, name := range saved.Waiting {
		if h := inferLegacyHandoff(record, roster, a.Member, name); h != nil {
			h.State, h.Turn = turntaking.Asked, finished
			q.Handoffs = append(q.Handoffs, h)
		}
	}
	if a.Last == nil {
		a.Last = finished
	}
	a.Member.Question = q
	if a.Current != nil {
		a.Current.Answering = q
	}
}
