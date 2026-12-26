package turntaking

import (
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

type borrowedQuestion struct{ Question }
type borrowedDelivery struct{ BoxDelivery }

func TestReadViewsKeepLiveIdentityAndCopyMutableResults(t *testing.T) {
	r := newRing()
	recorded := r.tell(r.lead, r.dev, at)
	agent := r.dev.Agent()
	start := at.Add(time.Second)
	turn := readWorking(r.Instance, agent, start, false)
	working := PaneReading{Agent: agent.Ref(), Readiness: Working, ReportedAt: start}
	stopAt := at.Add(time.Minute)
	stopped := PaneReading{Agent: agent.Ref(), Readiness: Done, ReportedAt: stopAt, Sequence: 3, ReportsDone: true}
	input := PaneReadings{Before: []PaneReading{working}, Now: []PaneReading{stopped}, At: stopAt,
		Reply: func(_ staffing.AgentRef, _ StopKind) string { return "reply" }}
	r.ReadPanes(input)
	input.Before, input.At = input.Now, stopAt.Add(SignalGrace)
	effects := r.ReadPanes(input)
	if len(effects) != 1 || effects[0].Completion == nil || effects[0].Completion.Kind != TurnAsked {
		t.Fatalf("reported stop effects = %+v", effects)
	}
	got := effects[0].Completion
	question := got.Question
	handoff, message := recorded.handoff.view(), recorded.message.view()

	for _, view := range []any{got.Turn, question, handoff, message} {
		if reflect.ValueOf(view).Kind() != reflect.Struct {
			t.Fatalf("live state escaped through %T", view)
		}
	}
	q := r.dev.question
	if question != r.dev.Question() || got.Turn != turn.view() || q.turn != turn ||
		q.handoffs[0] != recorded.handoff || recorded.message.handoff != recorded.handoff ||
		recorded.handoff.state != Asked || r.DisplayTurn().Handoff != handoff {
		t.Fatal("views disagree about the records they refer to")
	}
	question.Candidates()[0] = nil
	end := got.Turn.End()
	end.Source = "changed"
	end.Stop.Seq = 55
	copyOfTeam := r.Record()
	copyOfTeam.Log[len(copyOfTeam.Log)-1].Handoff = nil
	copyOfTeam.Handoffs[0].Message.Text = "changed"
	if question.Candidates()[0] != r.lead || got.Turn.End().Source != "" || got.Turn.End().Stop.Seq != 3 ||
		r.DisplayTurn().Handoff != handoff || q.handoffs[0] != recorded.handoff ||
		recorded.message.text == "changed" {
		t.Fatal("a read view exposed mutable backing data")
	}

	other := newRing()
	other.QuestionFailed(question, at.Add(2*time.Minute))
	r.QuestionFailed(borrowedQuestion{question}, at.Add(2*time.Minute))
	if q.state != QuestionAsked {
		t.Fatal("a different team or an embedded view changed the question")
	}
	r.QuestionFailed(question, at.Add(2*time.Minute))
	if q.state != QuestionUnanswered || recorded.handoff.state != ReturnedToOutside {
		t.Fatal("the owning team's transition did not update the existing views")
	}
}

func TestOnlyOwningTeamCanResolveDelivery(t *testing.T) {
	r := newRing()
	tell := r.recordTell(r.lead.Party(), r.dev.Party(), "queued", at, true)
	batch := readDelivery(r.Instance, r.dev, Idle, at.Add(time.Second))
	if batch == nil {
		t.Fatal("missing delivery from the watcher reading")
	}
	message := batch.Messages()[0]
	delivery := batch.(boxDeliveryReader)
	if delivery.handoffs[0] != tell.handoff || message != tell.message.view() {
		t.Fatal("the batch did not preserve the handoff and message")
	}
	batch.Messages()[0] = nil
	other := newRing()
	other.DeliveryReceived(batch)
	other.RequeueDelivery(batch)
	other.DeliveryFailed(batch, at.Add(time.Second))
	r.DeliveryReceived(borrowedDelivery{batch})
	if tell.message.state != Submitted || tell.handoff.state != Awaiting ||
		batch.Messages()[0] != message || delivery.handoffs[0] != tell.handoff {
		t.Fatal("a detached view or a different team changed the delivery")
	}
	r.DeliveryReceived(batch)
	if tell.message.state != Delivered || tell.handoff.state != Awaiting {
		t.Fatal("receipt did not update the owning team's message")
	}
}
