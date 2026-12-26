package turntaking

import (
	"testing"
	"time"
)

func TestQueuedQuestionWithoutWaitingMembersRestsWithoutAsking(t *testing.T) {
	r := newRing()
	a := r.dev.Agent()
	r.tell(r.lead, r.dev, at)
	r.start(r.dev, at.Add(time.Second))
	written := at.Add(2 * time.Second)
	stopped := written.Add(time.Second)
	a.ReadStatus(Idle, stopped)
	r.settleHandoffs(a, stopped.Add(OpenGrace))

	next := stopped.Add(OpenGrace + time.Second)
	r.start(r.dev, next)
	notice := acceptedHook(t, a, written, "original reply")
	corrected, dropped := r.turnDoneReading(notice, nil, true, next)
	if dropped {
		t.Fatal("late completion was dropped")
	}
	_, boxed := requireResult[questionBoxedOutcome](t, corrected)
	if r.hookReplies[keyForHook(notice)] != ReplyUsedByQuestion {
		t.Fatal("fixture did not use the original reply in the queued question")
	}
	r.Roster(next.Add(time.Second), r.spec, r.dev)
	requireResult[restedOutcome](t, r.stop(r.dev, 3, next.Add(2*time.Second), "next reply"))

	readAt := next.Add(3 * time.Second)
	handoffCount := len(r.handoffs)
	effects := r.ReadPanes(PaneReadings{
		Now: []PaneReading{{Agent: a.Ref(), Readiness: Idle}}, At: readAt,
	})
	if len(effects) != 1 || effects[0].Delivery != nil {
		t.Fatalf("effects = %+v, want one completion without delivery", effects)
	}
	result := effects[0].Completion
	requireOutcome[RestedOutcome](t, result)
	if result.Turn != corrected.Turn.view() || len(result.Text) != 0 || r.dev.Question() != nil || len(r.RollbackQuestions()) != 0 {
		t.Fatalf("completion = %+v, want the original turn to rest without asking or forwarding text", result)
	}
	if boxed.Question.state != QuestionUnanswered || r.hookReplies[keyForHook(notice)] != ReplyOutside || corrected.Turn.reply != "original reply" {
		t.Fatal("the original reply was lost or still attached to a question")
	}
	if len(r.handoffs) != handoffCount || len(r.dev.Box()) != 0 || len(r.spec.Box()) != 0 {
		t.Fatal("the original reply produced a new handoff or box message")
	}
	if display := r.DisplayReading(); display.Holder != "human" || display.From != "dev" || !display.Since.Equal(readAt) ||
		display.Asked || len(display.Waits) != 0 || display.Why != "" {
		t.Fatalf("display = %+v, want an ordinary rested turn", display)
	}
}

func TestAlreadyAskedQuestionKeepsItsAnswerAfterTheLastWaitingMemberLeaves(t *testing.T) {
	r := newRing()
	question := r.askDev()
	r.Roster(at.Add(2*time.Minute), r.spec, r.dev)
	if r.dev.question != question || len(question.Waiting()) != 0 {
		t.Fatal("the active question did not survive its waiting member leaving")
	}
	if display := r.DisplayTurn(); display.Holder != r.dev.Party() || display.From != r.lead.Party() {
		t.Fatalf("display = %+v, want the original handoff", display)
	}
	r.start(r.dev, at.Add(3*time.Minute))
	_, delivered := requireResult[answerDeliveredOutcome](t, r.stop(r.dev, 5, at.Add(4*time.Minute), "spec"))
	if delivered.Message.to != r.spec.Party() || delivered.Message.text != "結果" {
		t.Fatalf("delivered = %+v, want the original reply sent to spec", delivered.Message)
	}
}
