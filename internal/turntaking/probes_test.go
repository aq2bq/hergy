package turntaking

import (
	"slices"
	"testing"
	"time"
)

func TestP1OutsideWorkerTurnUsesHiringMember(t *testing.T) {
	r := newRing()
	worker := r.Hire(r.spec, "scroll", 1)
	turn, show := r.workingStarted(worker.Agent(), at, false)
	if !show || turn.start != OutsideStartInference {
		t.Fatal("P1 did not display the outside start")
	}
	requireDisplay(t, r.Instance, "scroll", "human", "")
	_, got := requireResult[askedOutcome](t, r.stop(worker, 3, at.Add(time.Minute), "終わった"))
	if got.Question.turn != turn || turn.end.Route != LateStopInference ||
		!slices.Equal(got.Waiting, []Party{r.spec.Party()}) || !slices.Equal(got.Question.candidates, []Party{r.spec.Party()}) {
		t.Fatalf("P1 = %+v", got)
	}
}

func TestP2SettlesUnseenEndAfterGrace(t *testing.T) {
	r := newRing()
	h := r.tell(r.lead, r.dev, at).handoff
	a := r.dev.Agent()
	turn := r.start(r.dev, at.Add(time.Second))
	stoppedAt := at.Add(time.Hour)
	a.ReadStatus(Done, stoppedAt)
	r.settleHandoffs(a, stoppedAt.Add(OpenGrace-time.Second))
	if a.current != turn || h.state != Awaiting {
		t.Fatal("P2 settled before grace")
	}
	requireWaits(t, r.Instance, "lead → dev")
	requireDisplay(t, r.Instance, "dev", "lead", "")
	r.settleHandoffs(a, stoppedAt.Add(OpenGrace))
	if turn.end == nil || turn.end.Route != UnseenEndInference || a.current != nil ||
		r.dev.question != nil || h.state != ReturnedToOutside {
		t.Fatal("P2 did not settle the unobserved turn")
	}
	requireWaits(t, r.Instance)
	requireDisplay(t, r.Instance, "human", "lead", EndUnconfirmed)

}

func TestP3ReplacementRetainsMemberAwaitingAndBox(t *testing.T) {
	r := newRing()
	h := r.tell(r.lead, r.dev, at).handoff
	boxed := r.recordTell(r.lead.Party(), r.dev.Party(), "x", at, true)
	a := r.dev.Agent()
	if r.Roster(at, r.lead, r.spec, r.dev) {
		t.Fatal("P3 changed the roster")
	}
	requireWaits(t, r.Instance, "lead → dev")
	if len(r.dev.box) != 1 {
		t.Fatal("P3 lost the message")
	}
	for _, operation := range []string{"recovery", "refresh"} {
		t.Run(operation, func(t *testing.T) {
			old := a
			next := r.AgentReplaced(r.dev)
			if next == old || h.To() != r.dev.Party() || h.state != Awaiting || !slices.Equal(r.dev.box, []*message{boxed.message}) {
				t.Fatalf("%s lost member relations", operation)
			}
			requireWaits(t, r.Instance, "lead → dev")
			if result, dropped := r.turnDone(old, at.Add(time.Second), "claude", "old", nil, false); result != nil || !dropped {
				t.Fatalf("%s allowed old agent to close a turn", operation)
			}
			a = next
		})
	}
	a.ReadStatus(Idle, at)
	if batch := r.drainBox(r.dev, at.Add(time.Minute)); batch == nil || batch.messages[0] != boxed.message {
		t.Fatal("replacement did not deliver retained message")
	}
}

func TestHireEdgeRemainsAfterOneHandoffAndOutsideTellTakesPrecedence(t *testing.T) {
	r := newRing()
	w := r.Hire(r.spec, "scroll", 1)
	requireWaits(t, r.Instance)
	_, first := requireResult[askedOutcome](t, r.stop(w, 1, at, "first"))
	r.start(w, at.Add(time.Second))
	requireResult[returnedToOutsideOutcome](t, r.stop(w, 2, at.Add(2*time.Second), "nobody"))
	r.recordTell(FromOutside(Human), w.Party(), "from the person", at.Add(3*time.Second), false)
	r.start(w, at.Add(4*time.Second))
	requireResult[restedOutcome](t, r.stop(w, 3, at.Add(5*time.Second), "outside reply"))
	r.start(w, at.Add(6*time.Second))
	_, second := requireResult[askedOutcome](t, r.stop(w, 4, at.Add(7*time.Second), "second"))
	if one, two := first.Question.handoffs[0], second.Question.handoffs[0]; one == two || one.edge == nil || one.edge != two.edge {
		t.Fatal("hire should supply separate handoffs across turns")
	}
	r.Roster(at.Add(8*time.Second), r.lead, r.spec, r.dev)
	if w.hire != nil || slices.Contains(r.edges, second.Question.handoffs[0].edge) {
		t.Fatal("hire edge survived worker removal")
	}
}

func TestTemplateEdgeOffersACandidateWithoutCreatingAHandoff(t *testing.T) {
	r := newRing()
	r.start(r.dev, at)
	requireResult[restedOutcome](t, r.stop(r.dev, 3, at.Add(time.Minute), "result"))
	if r.dev.question != nil || !slices.Equal(r.Candidates(r.dev, nil), []Party{r.spec.Party()}) {
		t.Fatal("template edge must offer spec without making it wait")
	}
}

func TestWorkingTellAndPermissionBlockedAnswerHaveDifferentDelivery(t *testing.T) {
	r := newRing()
	q := r.askDev()
	r.spec.SetAnswerName("t-spec")
	r.start(r.spec, at.Add(time.Minute))
	tell := r.tell(r.lead, r.spec, at.Add(2*time.Minute))
	if tell.message.state != Delivered || tell.handoff.state != Awaiting || len(r.spec.box) != 0 {
		t.Fatal("working recipient did not take direct tell")
	}
	r.spec.Agent().ReadStatus(WaitingForPermission, at)
	r.start(r.dev, at.Add(3*time.Minute))
	requireResult[answerBoxedOutcome](t, r.stop(r.dev, 5, at.Add(4*time.Minute), "t-spec"))
	box := r.spec.box
	if len(box) != 1 || box[0].delivery != QuestionDelivery || box[0].text != q.turn.reply {
		t.Fatal("question answer was not boxed")
	}
}

func TestOutsideAgentAndHumanKeepTheSameLegacyLabel(t *testing.T) {
	r := newRing()
	human := r.recordTell(FromOutside(Human), r.dev.Party(), "human", at, false)
	external := r.recordTell(FromOutside(OutsideAgent), r.dev.Party(), "other team", at, false)
	if human.from == external.from || human.from.Label() != "human" || external.from.Label() != "human" {
		t.Fatal("outside identities or existing display were conflated")
	}
	r.start(r.dev, at.Add(time.Second))
	requireResult[restedOutcome](t, r.stop(r.dev, 3, at.Add(time.Minute), "for the outside"))
	requireWaits(t, r.Instance)
}

func TestFirstWorkingReadingKeepsUnknownStartEvidence(t *testing.T) {
	r := newRing()
	turn, shown := r.workingStarted(r.dev.Agent(), at, true)
	if turn.start != SeenMidTurnInference || shown {
		t.Fatal("n-1f2e current display and beginning evidence must be distinguishable")
	}
	requireDisplay(t, r.Instance, "human", "human", "")
}

func TestQuestionOrDeliveryFailureReturnsTheDisplayOutside(t *testing.T) {
	r := newRing()
	q := r.askDev()
	r.questionFailed(q, at.Add(2*time.Minute))
	if q.state != QuestionUnanswered || q.handoffs[0].state != ReturnedToOutside || r.dev.question != nil {
		t.Fatal("failed question remained outstanding")
	}
	requireDisplay(t, r.Instance, "human", "dev", Unanswered)

	r = newRing()
	r.askDev()
	r.start(r.dev, at.Add(2*time.Minute))
	_, got := requireResult[answerDeliveredOutcome](t, r.stop(r.dev, 5, at.Add(3*time.Minute), "lead"))
	r.deliveryFailed(got.Delivery, at.Add(3*time.Minute))
	if got.Delivery.messages[0].state != Undelivered {
		t.Fatal("delivery failure was lost")
	}
	requireDisplay(t, r.Instance, "human", "dev", DeliveryUndelivered)
	requireWaits(t, r.Instance)
}

func TestHomeBoxKeepsEverySender(t *testing.T) {
	r := newRing()
	first := r.recordTell(r.lead.Party(), r.dev.Party(), "first", at, true)
	second := r.recordTell(r.spec.Party(), r.dev.Party(), "second", at.Add(time.Second), true)
	requireWaits(t, r.Instance)
	if first.handoff.state != Awaiting || second.handoff.state != Awaiting {
		t.Fatal("each boxed tell must already have its own waiting handoff")
	}
	r.dev.Agent().ReadStatus(Idle, at)
	got := r.drainBox(r.dev, at.Add(2*time.Second))
	if got == nil || !slices.Equal(got.messages, []*message{first.message, second.message}) ||
		!slices.Equal(got.handoffs, []*handoff{first.handoff, second.handoff}) {
		t.Fatalf("batch = %+v", got)
	}
	requireWaits(t, r.Instance, "lead → dev", "spec → dev")
	requireDisplay(t, r.Instance, "dev", "spec", "")
	r.DeliveryReceived(got.view())
	r.start(r.dev, at.Add(3*time.Second))
	_, end := requireResult[askedOutcome](t, r.stop(r.dev, 5, at.Add(time.Minute), "A と B の結果"))
	if !slices.Equal(end.Waiting, []Party{r.lead.Party(), r.spec.Party()}) {
		t.Fatalf("waiting = %v", end.Waiting)
	}
	if display := r.DisplayTurn(); display.Handoff != second.handoff.view() {
		t.Fatalf("asked turn opener = %+v, want the last member handoff", display.Handoff)
	}
}

func TestHomeFoldedTellAfterABusyTurn(t *testing.T) {
	r := newRing()
	first := r.tell(r.lead, r.dev, at).handoff
	turn := r.start(r.dev, at.Add(time.Second))
	second := r.tell(r.spec, r.dev, at.Add(2*time.Second)).handoff
	r.recordTell(r.dev.Party(), r.lead.Party(), "両方の結果", at.Add(3*time.Second), false)
	requireResult[passedOutcome](t, r.stop(r.dev, 5, at.Add(time.Minute), "両方終わった"))
	if first.state != Passed || second.state != Awaiting {
		t.Fatalf("before grace: first=%v second=%v", first.state, second.state)
	}
	requireResult[passedOutcome](t, r.settleHandoffs(r.dev.Agent(), at.Add(time.Hour)))
	if second.state != Passed || second.turn != turn || r.dev.question != nil {
		t.Fatal("folded tell did not share the same outgoing handoff")
	}
	requireWaits(t, r.Instance, "dev → lead")
}

func TestUnseenEndAcceptsALateCompletionForTheSameTurn(t *testing.T) {
	r := newRing()
	h := r.tell(r.lead, r.dev, at).handoff
	turn := r.start(r.dev, at.Add(time.Second))
	stopped := at.Add(time.Minute)
	r.dev.Agent().ReadStatus(Done, stopped)
	r.settleHandoffs(r.dev.Agent(), stopped.Add(OpenGrace))
	if (turn.end == nil || turn.end.Route != UnseenEndInference) || h.state != ReturnedToOutside {
		t.Fatal("unseen end not settled")
	}
	late, dropped := r.turnDone(r.dev.Agent(), stopped.Add(time.Second), "claude", "late", nil, true)
	requireResult[askedOutcome](t, late)
	if dropped || late.Turn != h.turn || late.Turn.reply != "late" {
		t.Fatal("late completion did not correct the inferred end")
	}
	next := r.start(r.dev, stopped.Add(2*time.Minute))
	got, dropped := r.turnDone(r.dev.Agent(), stopped.Add(3*time.Minute), "claude", "next", nil, true)
	if dropped || got.Turn != next {
		t.Fatal("known next turn's completion was lost")
	}
}

func TestDisplayFollowsLogOrderAtTheSameTimestamp(t *testing.T) {
	r := newRing()
	// Both handoffs remain awaiting, so the current graph alone cannot say
	// which one supplied the most recent holder.
	r.tell(r.lead, r.dev, at)
	r.tell(r.dev, r.spec, at)
	requireWaits(t, r.Instance, "lead → dev", "dev → spec")
	requireDisplay(t, r.Instance, "spec", "dev", "")
	entries := r.turnsLog
	if len(entries) != 2 || entries[0].At != entries[1].At {
		t.Fatalf("log = %+v", entries)
	}
	if _, ok := entries[1].Fact.(deliveryAttemptedFact); !ok {
		t.Fatalf("last fact = %+v, want a delivery attempt", entries[1].Fact)
	}
	r.Roster(at, r.lead, r.dev)
	requireDisplay(t, r.Instance, "human", "spec", Unanswered)
	if r.DisplayTurn().Since != at {
		t.Fatal("projection changed the time of the event")
	}
}

func TestTeamActivityKeepsLegacyPriority(t *testing.T) {
	r := newRing()
	display := r.DisplayReading()
	if JudgeActivity(&display, false, nil, at).State() != Stalled || JudgeActivity(&display, true, nil, at).State() != WaitingTurn {
		t.Fatal("only a watching team recognizes the fresh outside holder")
	}
	r.start(r.spec, at)
	display = r.DisplayReading()
	if JudgeActivity(&display, true, []ActivityObservation{{Label: "spec", Working: true}}, at).State() != TeamWorking {
		t.Fatal("working agent must be visible")
	}
	r.start(r.dev, at)
	r.stop(r.dev, 1, at.Add(time.Minute), "")
	display = r.DisplayReading()
	if JudgeActivity(&display, true, []ActivityObservation{{Label: "spec", Working: true}}, at).State() != WaitingTurn || JudgeActivity(&display, false, []ActivityObservation{{Label: "spec", Working: true}}, at).State() != TeamWorking {
		t.Fatal("watcher outside holder must take priority over spec working")
	}
	r.spec.Agent().ReadStatus(WaitingForPermission, at.Add(2*time.Minute))
	display = r.DisplayReading()
	if JudgeActivity(&display, true, []ActivityObservation{{Label: "spec", Blocked: true}}, at).State() != WaitingAnswer {
		t.Fatal("permission must take priority over outside holder")
	}
}

func TestLateDeliveryFailureCannotCloseARetriedTell(t *testing.T) {
	r := newRing()
	h := r.recordTell(r.lead.Party(), r.dev.Party(), "retry", at, true).handoff
	r.dev.Agent().ReadStatus(Idle, at)
	first := r.drainBox(r.dev, at.Add(time.Second))
	r.RequeueDelivery(first.view())
	second := r.drainBox(r.dev, at.Add(2*time.Second))
	r.deliveryFailed(first, at.Add(3*time.Second))
	if h.state != Awaiting || h.message.state != Submitted {
		t.Fatal("old attempt closed the retried tell")
	}
	r.deliveryFailed(second, at.Add(4*time.Second))
	if h.state != ReturnedToOutside || h.message.state != Undelivered {
		t.Fatal("final failure did not settle")
	}
}

func TestWorkerRehireKeepsPriorHireOutOfTheNewTurn(t *testing.T) {
	r := newRing()
	old := r.Hire(r.lead, "scroll", 1)
	h := r.tell(r.lead, old, at).handoff
	r.start(old, at.Add(time.Second))
	oldAgent := old.Agent()
	r.Roster(at.Add(2*time.Second), r.lead, r.spec, r.dev)
	if r.Hire(r.lead, "scroll", 1) != nil {
		t.Fatal("reused a retired HireRef")
	}
	next := r.Hire(r.lead, "scroll", 2)
	nextTurn := r.start(next, at.Add(3*time.Second))
	if got, dropped := r.turnDone(oldAgent, at.Add(4*time.Second), "claude", "old", nil, true); !dropped || got != nil {
		t.Fatal("old worker's signal reached the new hire")
	}

	if h.state != Removed || h.To().member != old || len(nextTurn.handoffs) != 0 || !isOpenTurn(nextTurn) {
		t.Fatal("the old hire's handoff attached to the new hire")
	}
	_, got := requireResult[askedOutcome](t, r.stop(next, 1, at.Add(time.Minute), "new result"))
	if final := got.Question.handoffs[0]; final.To().member != next || final.edge.Hire != next.Ref().Hire {
		t.Fatal("new worker did not use its own HireEdge")
	}
}
