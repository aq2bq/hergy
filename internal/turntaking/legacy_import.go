package turntaking

import (
	"errors"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// LegacyRoster supplies the current registrations for interpreting an old file.
type LegacyRoster struct {
	Launch  staffing.LaunchRef
	Name    string
	Members []Participation
	ReadAt  time.Time
}

// ImportLegacy is the one-time B1 reader: it hydrates the old state from the
// current Staffing roster. Association by name and time is an inference,
// because the old turns file does not identify invocation, hire or turn.
func ImportLegacy(old LegacyState) (*Team, error) {
	if old.Roster.Launch == "" || old.Team == "" || old.Team != old.Roster.Name {
		return nil, errors.New("legacy turns team does not match a Staffing launch")
	}
	t := NewTeam(old.Roster.Launch)
	members := make(map[string]*Member, len(old.Roster.Members))
	for _, reg := range old.Roster.Members {
		m := t.addMember(reg.Member, reg.Label)
		if m == nil || members[reg.Label] != nil || t.placeAgent(m, reg.Agent) == nil {
			return nil, errors.New("legacy turns roster contains an invalid or ambiguous member")
		}
		members[m.Name] = m
	}
	for _, reg := range old.Roster.Members {
		t.hireEdge(reg.Hirer, reg.Member, reg.Member.Hire)
	}
	if old.Holder != "" && old.Holder != "human" && members[old.Holder] == nil {
		old.Holder, old.From, old.Why, old.Since = "human", old.Holder, string(Unanswered), old.Roster.ReadAt
	}
	if old.Holder != "" || old.From != "" || !old.Since.IsZero() || old.Why != "" {
		holder, _ := legacyParty(members, old.Holder)
		from, _ := legacyParty(members, old.From)
		display := DisplayTurn{Holder: holder, From: from, Since: old.Since, Why: OutsideReason(old.Why),
			legacyHolder: old.Holder, legacyFrom: old.From, legacyDisplay: true}
		t.turnsLog = append(t.turnsLog, turnLogEntry{Kind: LegacyDisplayRead, At: old.Since, Legacy: &display})
	}

	for _, m := range t.members {
		name := m.Name
		if a := m.agent; a != nil {
			importLegacyAgent(a, old)
			if a.current != nil {
				a.turns = append(a.turns, a.current)
			}
		}
		t.importLegacyHandoffs(old, m, members)

		if saved, ok := old.Asked[name]; ok && m.agent != nil {
			t.importLegacyQuestion(members, m.agent, saved)
		}
		if saved, ok := old.Told[name]; ok {
			if recipient, known := legacyParty(members, saved.To); known {
				m.lastTell = &tell{from: m.Party(), to: recipient, at: saved.At}
			}
		}
	}
	return t, nil
}

func (t *Team) importLegacyHandoffs(old LegacyState, m *Member, members map[string]*Member) {
	name := m.Name
	for _, opening := range old.Opened[name] {
		h := t.inferLegacyHandoff(members, m, opening.By)
		if h == nil {
			continue
		}
		// An opening survived delivery; the original text is absent.
		h.legacyOpenedAt = &opening.At
		if a := m.agent; a != nil && a.current != nil && !opening.At.After(a.lastStart) {
			h.turn = a.current
			a.current.handoffs = append(a.current.handoffs, h)
		} else if a != nil && a.last != nil && a.last.legacyRest && !a.lastStart.IsZero() &&
			opening.At.After(a.lastStart) && !opening.At.After(a.last.end.At) {
			h.acceptedDuring = a.last
		}
	}
	for _, pending := range old.Pending[name] {
		h := t.inferLegacyHandoff(members, m, pending.From)
		if h == nil {
			continue
		}
		kind := QuestionDelivery
		if pending.Direct {
			kind = DirectTell
		}
		msg := &message{from: h.from, to: h.to, text: pending.Text, at: pending.At, delivery: kind, state: Boxed, handoff: h}
		h.message, m.box = msg, append(m.box, msg)
	}
}

func legacyParty(members map[string]*Member, name string) (Party, bool) {
	if name == "human" {
		return FromOutside(OutsideUnidentified), true
	}
	if m := members[name]; m != nil {
		return m.Party(), true
	}
	return Party{}, false
}

func (t *Team) inferLegacyHandoff(roster map[string]*Member, to *Member, by string) *handoff {
	from, ok := legacyParty(roster, by)
	if !ok {
		return nil
	}
	// Unlike a new tell, the saved relationship has no authenticated sender.
	h := &handoff{from: from, to: to.Party(), state: Awaiting, inference: LegacyHandoffInference}
	t.handoffs = append(t.handoffs, h)
	return h
}

func importLegacyAgent(a *Agent, old LegacyState) {
	name := a.member.Name
	a.lastStart = old.Started[name]
	if seq, ok := old.Handed[name]; ok {
		a.completedPane = &ObservedStop{Kind: PaneStop, Seq: seq}
	}
	if reported, ok := old.HandedReports[name]; ok {
		a.completedReport = &ObservedStop{Kind: ReportedDone, ReportedAt: reported}
	}
	a.legacySignalAt = old.Signaled[name]
	if !a.legacySignalAt.IsZero() {
		// Signaled records that the legacy watcher already acted on a hook.
		// It does not identify the turn or when the hook was written.
		a.last = &turn{agent: a, start: LegacyStartInference, end: &TurnEnd{Route: LegacyEndInference}}
	}
	if rest, ok := old.Rested[name]; ok {
		if a.last == nil {
			a.last = &turn{agent: a, start: LegacyStartInference, end: &TurnEnd{Route: LegacyEndInference}}
		}
		a.last.end.At = rest.At
		a.last.end.Stop = &ObservedStop{Kind: PaneStop, Seq: rest.Seq}
		a.last.reply, a.last.legacyRest = rest.Text, true
	}
	if wait, ok := old.Waiting[name]; ok {
		a.current = &turn{agent: a, start: LegacyStartInference, startedAt: a.lastStart}
		a.stop = &ObservedStop{Kind: PaneStop, Seq: wait.Seq, SeenAt: wait.At, ReportedAt: wait.ReportedAt, turn: a.current}
		if !wait.ReportedAt.IsZero() {
			a.stop.Kind = ReportedDone
		}
		return
	}
	startAfterHook := !a.legacySignalAt.IsZero() && a.lastStart.After(a.legacySignalAt)
	question, asked := old.Asked[name]
	startAfterQuestion := asked && a.lastStart.After(question.At)
	onlyStart := !asked && !a.lastStart.IsZero() && a.last == nil && a.completedPane == nil && a.completedReport == nil
	if startAfterHook || startAfterQuestion || onlyStart {
		a.current = &turn{agent: a, start: LegacyStartInference, startedAt: a.lastStart}
	}
}

func (t *Team) importLegacyQuestion(roster map[string]*Member, a *Agent, saved LegacyQuestion) {
	finished := &turn{agent: a, start: LegacyStartInference, reply: saved.Text,
		end: &TurnEnd{Route: LegacyEndInference, At: saved.At}}
	if saved.Seq != 0 {
		finished.end.Stop = &ObservedStop{Kind: PaneStop, Seq: saved.Seq}
	}
	q := &question{turn: finished, askedAt: saved.At, state: QuestionAsked}
	for _, name := range saved.Candidates {
		if m := roster[name]; m != nil && !slices.Contains(q.candidates, m) {
			q.candidates = append(q.candidates, m)
		}
	}
	for _, name := range saved.Waiting {
		if h := t.inferLegacyHandoff(roster, a.member, name); h != nil {
			h.state, h.turn = Asked, finished
			q.handoffs = append(q.handoffs, h)
		}
	}
	if a.last == nil {
		a.last = finished
	}
	a.member.question = q
	if a.current != nil {
		a.current.answering = q
	}
}

// legacyMessageTime retains an actual wire timestamp, without assigning a
// delivery time to an old opening whose text is unknown.
func (h *handoff) legacyMessageTime() (time.Time, bool) {
	if h.legacyOpenedAt != nil {
		return *h.legacyOpenedAt, true
	}
	if h.message == nil {
		return time.Time{}, false
	}
	return h.message.at, true
}
