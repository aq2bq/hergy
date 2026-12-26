package turntaking

import (
	"slices"
	"testing"

	"time"
)

func TestWatcherDomainReadinessAndQuestionReplies(t *testing.T) {
	r := newRing()
	dev, lead := r.dev, r.lead
	for _, readiness := range []Readiness{Unknown, WaitingForPermission} {
		dev.Agent().ReadStatus(readiness, at)
		r.recordTell(lead.Party(), dev.Party(), "held", at, true)
		if readDelivery(r.Instance, dev, dev.Agent().readiness, at) != nil || len(dev.Box()) == 0 {
			t.Fatalf("the watcher delivered a box while readiness was %v", readiness)
		}
	}
	dev.Agent().ReadStatus(Idle, at.Add(time.Second))
	r.DeliveryReceived(readDelivery(r.Instance, dev, Idle, at.Add(time.Second)))
	readWorking(r.Instance, dev.Agent(), at.Add(2*time.Second), false)
	readHook(r.Instance, acceptedHook(t, dev.Agent(), at.Add(3*time.Second), "result"), false)
	dev.Agent().ReadStatus(Idle, at.Add(4*time.Second))
	q := dev.Question()
	if q == nil || dev.question.turn.reply != "result" || len(q.Waiting()) != 1 || q.Waiting()[0].Name != "lead" {
		t.Fatalf("wrong question after the handed turn: %v", q)
	}
	var names []string
	for _, m := range q.Candidates() {
		names = append(names, m.Name)
	}
	if !slices.Equal(names, []string{"lead", "spec"}) {
		t.Fatalf("candidate order = %v", names)
	}
	lead.SetAnswerName("diff-lead")
	for _, item := range []struct{ text, want string }{
		{"diff-lead", "lead"}, {"lead or spec\nlead", "lead"}, {"developer", ""}, {"lead or spec", ""}, {"human", "human"}, {"nobody", "nobody"},
	} {
		answer := ReadAnswer(item.text, q.Candidates(), func(m *Member) string { return "diff-" + m.Name })
		got := ""
		switch {
		case answer.To != nil:
			got = answer.To.Name
		case answer.Outside:
			got = "human"
		case answer.Nobody:
			got = "nobody"
		}
		if got != item.want {
			t.Fatalf("answer %q = %q, want %q", item.text, got, item.want)
		}
	}
	readWorking(r.Instance, lead.Agent(), at.Add(5*time.Second), false)
	readWorking(r.Instance, dev.Agent(), at.Add(6*time.Second), false)
	readHook(r.Instance, acceptedHook(t, dev.Agent(), at.Add(7*time.Second), "lead"), false)
	if messages := lead.Box(); len(messages) != 1 || messages[0].Text() != "result" || dev.Question() != nil {
		t.Fatalf("complete answer while recipient is working: box=%v question=%v", messages, dev.Question())
	}
}
