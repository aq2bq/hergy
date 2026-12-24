package statefile_test

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	tt "github.com/aq2bq/hergy/internal/turntaking"
)

func TestReplacementKeepsAnExitedRecipientsBox(t *testing.T) {
	f := newFixture(t)
	model := f.newEngine()
	start := atSecond(1, "working", "dev", "", "")
	boxed := atSecond(2, "boxed tell", "dev", "lead", "keep this reply")
	for _, e := range []event{start, boxed} {
		f.apply(&model, e, f.advance(t, e))
	}
	old := f.refs["dev"]
	exit, ok := f.launch.ObserveAgentExit(old)
	if !ok || !model.next.ObserveExit(exit) {
		t.Fatal("exit for the current registration was not recorded")
	}

	live := recovery.Observation{Agent: old, Presence: recovery.Live, Report: recovery.ReadyReport}
	ended := recovery.Observation{Agent: old, Presence: recovery.Exited}
	var record recovery.Record
	record.Step(old.Member.Launch, "before", start.At, []recovery.Observation{live})
	record.Step(old.Member.Launch, "after", boxed.At, []recovery.Observation{ended})
	disposition, issued := record.ExitDisposition(exit)
	if !issued || !disposition.ReplacementPending() || model.next.SettleExit(disposition, boxed.At) {
		t.Fatal("the box must survive pending replacement")
	}

	replaced := atSecond(3, "replace", "dev", "", "")
	f.apply(&model, replaced, f.advance(t, replaced))
	member := model.next.Member(old.Member)
	handoffs := model.next.Handoffs()
	if member.Agent().Ref() == old || len(handoffs) != 1 || handoffs[0].State() != tt.Awaiting {
		t.Fatal("replacement lost the pending participation or handoff")
	}

	var ordinary recovery.Record
	ordinary.Step(old.Member.Launch, "same", boxed.At, []recovery.Observation{ended})
	ordinary.Step(old.Member.Launch, "same", boxed.At.Add(recovery.EndGrace), []recovery.Observation{ended})
	stale, issued := ordinary.ExitDisposition(exit)
	if !issued || stale.ReplacementPending() || model.next.SettleExit(stale, replaced.At) {
		t.Fatal("an old exit must not close work for its replacement")
	}

	member.Agent().ReadStatus(tt.Idle, replaced.At.Add(time.Second))
	message := handoffs[0].Message()
	if message.State() != tt.Delivered {
		batch := model.next.DrainBox(member, replaced.At.Add(time.Second))
		if batch == nil {
			t.Fatal("replacement could not receive the previous invocation's box")
		}
		model.next.DeliveryReceived(batch)
	}
	if message.State() != tt.Delivered || message.Text() != "keep this reply" {
		t.Fatalf("replacement box message was not delivered: %v", message)
	}
}
