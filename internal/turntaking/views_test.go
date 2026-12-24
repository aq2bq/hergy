package turntaking

import (
	"reflect"
	"testing"
	"time"
)

type borrowedQuestion struct{ Question }
type borrowedDelivery struct{ BoxDelivery }

func TestReadViewsKeepLiveIdentityAndCopyMutableResults(t *testing.T) {
	r := newRing()
	recorded := r.tell(r.lead, r.dev, at)
	turn, _ := r.WorkingStarted(r.dev.Agent(), at.Add(time.Second), false)
	r.dev.Agent().ReadStatus(Done, at.Add(time.Minute))
	got := requireResult(t, r.stop(r.dev, 3, at.Add(time.Minute), "reply"), TurnAsked).view()
	question := got.Question
	handoff := r.Handoffs()[0]
	message := handoff.Message()

	for _, view := range []any{turn, question, handoff, message} {
		if reflect.ValueOf(view).Kind() != reflect.Struct {
			t.Fatalf("live state escaped through %T", view)
		}
	}

	if question != r.dev.Question() || question.Turn() != turn || question.Handoffs()[0] != handoff ||
		message.Handoff() != handoff || handoff.State() != Asked || recorded.handoff.view() != handoff {
		t.Fatal("views disagree about the records they refer to")
	}
	turn.Handoffs()[0] = nil
	question.Handoffs()[0] = nil
	question.Candidates()[0] = nil
	r.Handoffs()[0] = nil
	receipt := message.Handoff()
	end := turn.End()
	end.Source = "changed"
	end.Stop.Seq = 55
	entries := r.TurnsLog()
	entries[len(entries)-1].Handoff = nil

	if turn.Handoffs()[0] != handoff || question.Handoffs()[0] != handoff ||
		question.Candidates()[0] != r.lead || receipt != r.Handoffs()[0] ||
		turn.End().Source != "" || turn.End().Stop.Seq != 3 || r.DisplayTurn().Handoff != handoff {
		t.Fatal("a read view exposed mutable backing data")
	}

	other := newRing()
	other.QuestionFailed(question, at.Add(2*time.Minute))
	r.QuestionFailed(borrowedQuestion{question}, at.Add(2*time.Minute))
	if question.State() != QuestionAsked {
		t.Fatal("a different team or an embedded view changed the question")
	}
	r.QuestionFailed(question, at.Add(2*time.Minute))
	if question.State() != QuestionUnanswered || handoff.State() != ReturnedToOutside {
		t.Fatal("the owning team's transition did not update the existing views")
	}
}

func TestOnlyOwningTeamCanResolveDelivery(t *testing.T) {
	r := newRing()
	r.recordTell(r.lead.Party(), r.dev.Party(), "queued", at, true)
	r.dev.Agent().ReadStatus(Idle, at)
	batch := r.DrainBox(r.dev, at.Add(time.Second))
	message := batch.Messages()[0]
	handoff := batch.Handoffs()[0]
	batch.Messages()[0] = nil
	batch.Handoffs()[0] = nil
	other := newRing()
	other.DeliveryReceived(batch)
	other.RequeueDelivery(batch)
	other.DeliveryFailed(batch, at.Add(time.Second))
	r.DeliveryReceived(borrowedDelivery{batch})
	if message.State() != Submitted || handoff.State() != Awaiting ||
		batch.Messages()[0] != message || batch.Handoffs()[0] != handoff {
		t.Fatal("a detached view or a different team changed the delivery")
	}
	r.DeliveryReceived(batch)
	if message.State() != Delivered || handoff.State() != Awaiting {
		t.Fatal("receipt did not update the owning team's message")
	}
}
