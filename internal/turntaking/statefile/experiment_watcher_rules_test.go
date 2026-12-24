package statefile_test

import (
	"slices"
	"testing"

	tt "github.com/aq2bq/hergy/internal/turntaking"
)

func TestWatcherDomainReadinessAndQuestionReplies(t *testing.T) {
	f := newFixture(t)
	engine := f.newEngine()
	apply := func(events ...event) {
		for _, e := range events {
			f.apply(&engine, e, f.advance(t, e))
		}
	}
	for _, kind := range []string{"unknown", "blocked"} {
		a := f.readings["dev"]
		a.Status = kind
		f.readings["dev"] = a
		apply(atSecond(1, "boxed tell", "dev", "lead", "held"))
		if len(engine.next.Member(f.refs["dev"].Member).Box()) == 0 {
			t.Fatalf("the watcher delivered a box while the recipient was %s", kind)
		}
	}
	apply(atSecond(2, "idle", "dev", "", ""), atSecond(3, "working", "dev", "", ""),
		atSecond(4, "turn-done", "dev", "", "result"), atSecond(5, "idle", "dev", "", ""))
	dev := engine.next.Member(f.refs["dev"].Member)
	q := dev.Question()
	if q == nil || q.Turn().Reply() != "result" || len(q.Waiting()) != 1 || q.Waiting()[0].Name != "lead" {
		t.Fatalf("wrong question after the handed turn: %v", q)
	}
	var names []string
	for _, m := range q.Candidates() {
		names = append(names, m.Name)
	}
	if !slices.Equal(names, []string{"lead", "spec"}) {
		t.Fatalf("candidate order = %v", names)
	}
	lead := engine.next.Member(f.refs["lead"].Member)
	lead.SetAnswerName("diff-lead")
	for _, item := range []struct{ text, want string }{
		{"diff-lead", "lead"}, {"lead or spec\nlead", "lead"}, {"developer", ""}, {"lead or spec", ""}, {"human", "human"}, {"nobody", "nobody"},
	} {
		answer := tt.ReadAnswer(item.text, q.Candidates(), func(m *tt.Member) string { return "diff-" + m.Name })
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
	apply(atSecond(6, "working", "lead", "", ""), atSecond(7, "working", "dev", "", ""),
		atSecond(8, "answer", "dev", "", "lead"))
	if messages := lead.Box(); len(messages) != 1 || messages[0].Text() != "result" || dev.Question() != nil {
		t.Fatalf("complete answer while recipient is working: box=%v question=%v", messages, dev.Question())
	}
}
