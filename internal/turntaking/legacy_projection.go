package turntaking

import "time"

// LegacyProjection writes only the old keys, for a reader that does not yet
// know the model format. It does not feed the result back into the live Team.
func (t *Team) LegacyProjection(name string) LegacyState {
	p := LegacyState{
		Team: name, Holder: "human", Opened: make(map[string][]LegacyOpening),
		Started: make(map[string]time.Time), Told: make(map[string]LegacyTell),
		Asked: make(map[string]LegacyQuestion), Rested: make(map[string]LegacyRest),
		Pending: make(map[string][]LegacyMessage), Handed: make(map[string]int),
		HandedReports: make(map[string]time.Time), Waiting: make(map[string]LegacyStop),
		Signaled: make(map[string]time.Time),
	}
	display := t.DisplayTurn()
	if display.legacyDisplay {
		p.Holder, p.From = display.legacyHolder, display.legacyFrom
	} else if !display.Since.IsZero() {
		p.Holder, p.From = display.Holder.Label(), display.From.Label()
	}
	p.Since, p.Why = display.Since, string(display.Why)
	// A question that has not been sent has no legacy Asked entry. Keep
	// its original delivered openings so the old watcher can still see them.
	queued := make(map[*handoff]bool)
	for _, member := range t.members {
		for _, question := range member.waitingQuestions {
			for _, h := range question.handoffs {
				queued[h] = true
			}
		}
	}
	for _, h := range t.handoffs {
		if h.state != Awaiting && (h.state != Asked || !queued[h]) {
			continue
		}
		if at, present := h.projectionOpeningAt(); present {
			name := h.to.Label()
			p.Opened[name] = append(p.Opened[name], LegacyOpening{By: h.from.Label(), At: at})
		}
	}
	for _, m := range t.members {
		t.projectLegacyMember(&p, m)
	}
	return p
}

func (t *Team) projectLegacyMember(p *LegacyState, m *Member) {
	name := m.Name
	if m.lastTell != nil {
		p.Told[name] = LegacyTell{At: m.lastTell.at, To: m.lastTell.to.Label()}
	}
	for _, msg := range m.box {
		p.Pending[name] = append(p.Pending[name], LegacyMessage{From: msg.from.Label(), At: msg.at,
			Text: msg.text, Direct: msg.delivery == DirectTell})
	}
	if q := m.question; q != nil {
		save := LegacyQuestion{At: q.askedAt, Seq: legacySeq(q.turn), Text: q.turn.reply}
		for _, candidate := range q.candidates {
			save.Candidates = append(save.Candidates, candidate.Name)
		}
		for _, waiting := range q.Waiting() {
			save.Waiting = append(save.Waiting, waiting.Name)
		}
		p.Asked[name] = save
	}
	if !m.previousStart.IsZero() {
		p.Started[name] = m.previousStart
	}
	if m.previousPane != nil {
		p.Handed[name] = m.previousPane.Seq
	}
	if m.previousReport != nil {
		p.HandedReports[name] = m.previousReport.ReportedAt
	}
	if a := m.agent; a != nil {
		t.projectLegacyAgent(p, a)
	}
}

func (h *handoff) projectionOpeningAt() (time.Time, bool) {
	if h.legacyOpenedAt != nil {
		return *h.legacyOpenedAt, true
	}
	if h.message == nil || h.message.state == Boxed || h.message.state == Undelivered {
		return time.Time{}, false
	}
	// The old opening marks input, not when a boxed message was written.
	return h.message.lastAttempt, true
}

func (t *Team) projectLegacyAgent(p *LegacyState, a *Agent) {
	name := a.member.Name
	// The old `started` key also recorded the read of a hook while Rex
	// still reported working. This is not a confirmed turn start.
	at := a.lastStart
	if !a.legacyStartFromHook.IsZero() {
		at = a.legacyStartFromHook
	}
	if !at.IsZero() {
		p.Started[name] = at
	}
	if a.completedPane != nil {
		p.Handed[name] = a.completedPane.Seq
	}
	if a.completedReport != nil {
		p.HandedReports[name] = a.completedReport.ReportedAt
	}
	if stop := a.legacyHanded; stop != nil {
		if stop.Kind == ReportedDone {
			if stop.ReportedAt.After(p.HandedReports[name]) {
				p.HandedReports[name] = stop.ReportedAt
			}
		} else if a.completedPane == nil || stop.SeenAt.After(a.completedPane.SeenAt) {
			p.Handed[name] = stop.Seq
		}
	}
	if a.stop != nil && !sameStop(a.legacyHanded, a.stop) {
		p.Waiting[name] = LegacyStop{Seq: a.stop.Seq, At: a.stop.SeenAt, ReportedAt: a.stop.ReportedAt}
	}
	if !a.legacySignalAt.IsZero() {
		p.Signaled[name] = a.legacySignalAt
	}
	if last := a.last; last != nil {
		if last.legacyRest || a.ReadingState().AwaitingFold {
			p.Rested[name] = LegacyRest{Seq: legacySeq(last), At: last.end.At, Text: last.reply}
		}
	}
}

func legacySeq(turn *turn) int {
	if turn.end != nil {
		if turn.end.ObservedSequence != nil {
			return *turn.end.ObservedSequence
		}
		if turn.end.Stop != nil {
			return turn.end.Stop.Seq
		}
	}
	return 0
}

// The legacy reader coalesces a hook with a subsequent pane report even if a
// different turn has begun. Retain the wire evidence for that reader only.
func (a *Agent) recordLegacyStop(stop ObservedStop) {
	if a.legacySignalAt.IsZero() || sameStop(a.legacyHanded, &stop) || a.stopCompleted(&stop) {
		return
	}
	if stop.SeenAt.Sub(a.legacySignalAt) <= SignalGrace {
		a.legacyHanded = &stop
	}
	a.legacySignalAt = time.Time{}
}
