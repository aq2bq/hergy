package turntaking

func (r *checkpointReader) restoreRelations(c Checkpoint, t *Team) {
	for i, row := range c.Handoffs {
		h := r.handoffs[i]
		*h = handoff{from: r.party(row.From), to: r.party(row.To), edge: savedRef(r, r.edges, row.Edge), turn: savedRef(r, r.turns, row.Turn),
			acceptedDuring: savedRef(r, r.turns, row.AcceptedDuring), unseenEnd: savedRef(r, r.turns, row.UnseenEnd),
			carriedFrom: savedRef(r, r.turns, row.CarriedFrom), state: row.State, inference: row.Inference, legacyOpenedAt: row.LegacyOpenedAt}
		if m := row.Message; m != nil {
			h.message = &message{from: r.party(m.From), to: r.party(m.To), text: m.Text, at: m.At,
				lastAttempt: m.LastAttempt, state: m.State, delivery: m.Delivery, handoff: h}
		}
	}
	for i, row := range c.Members {
		member := r.members[i]
		*member = Member{Name: row.Name, answerName: row.AnswerName, ref: row.Ref, team: t, agent: savedRef(r, r.agents, row.Agent),
			hire: savedRef(r, r.edges, row.Hire), question: savedRef(r, r.questions, row.Question), lastTell: savedRef(r, r.tells, row.LastTell),
			waitingQuestions: savedRefs(r, r.questions, row.WaitingQuestions), previousStart: row.PreviousStart,
			previousPane: row.PreviousPane, previousReport: row.PreviousReport}
		for _, h := range savedRefs(r, r.handoffs, row.Box) {
			if h.message == nil {
				r.valid = false
				continue
			}
			member.box = append(member.box, h.message)
		}
	}
	for i, row := range c.Agents {
		a := r.agents[i]
		*a = Agent{ref: row.Ref, member: savedRef(r, r.members, row.Member), current: savedRef(r, r.turns, row.Current),
			last: savedRef(r, r.turns, row.Last), turns: savedRefs(r, r.turns, row.Turns), exited: row.Exited, exitSettled: row.ExitSettled,
			readiness: row.Readiness, stoppedAt: row.StoppedAt, lastStart: row.LastStart, legacyStartFromHook: row.LegacyStartFromHook,
			legacySignalAt: row.LegacySignalAt, legacyHanded: row.LegacyHanded, stop: copyStop(row.Stop),
			completedPane: row.CompletedPane, completedReport: row.CompletedReport}
		r.valid = r.valid && a.member != nil
		if a.stop != nil {
			a.stop.turn = savedRef(r, r.turns, row.StopTurn)
			r.valid = r.valid && a.stop.turn != nil
		}
	}
	for i, row := range c.Turns {
		turn := r.turns[i]
		*turn = savedTurnToTurn(r, row)
		r.valid = r.valid && turn.agent != nil
	}
	for i, row := range c.Questions {
		q := r.questions[i]
		*q = question{turn: savedRef(r, r.turns, row.Turn), handoffs: savedRefs(r, r.handoffs, row.Handoffs),
			candidates: savedRefs(r, r.members, row.Candidates), state: row.State, askedAt: row.AskedAt}
		r.valid = r.valid && q.turn != nil
	}
	for i, row := range c.Tells {
		h := savedRef(r, r.handoffs, row.Handoff)
		value := tell{from: r.party(row.From), to: r.party(row.To), at: row.At, handoff: h}
		if h != nil {
			value.message = h.message
		}
		*r.tells[i] = value
	}
	for i, row := range c.Edges {
		*r.edges[i] = Edge{Kind: row.Kind, Hire: row.Hire, From: r.party(row.From), To: r.party(row.To)}
	}
}

func savedTurnToTurn(r *checkpointReader, row savedTurn) turn {
	return turn{agent: savedRef(r, r.agents, row.Agent), start: row.Start, startedAt: row.StartedAt, end: row.End,
		reply: row.Reply, tell: savedRef(r, r.tells, row.Tell), answering: savedRef(r, r.questions, row.Answering),
		handoffs: savedRefs(r, r.handoffs, row.Handoffs), seenStopped: row.SeenStopped, legacyRest: row.LegacyRest}
}
