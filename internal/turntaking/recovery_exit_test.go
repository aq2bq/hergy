package turntaking

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
)

func TestReplacementKeepsAnExitedRecipientsBox(t *testing.T) {
	r := newRing()
	member := r.dev
	started, queued := at.Add(time.Second), at.Add(2*time.Second)
	r.start(member, started)
	r.recordTell(r.lead.Party(), member.Party(), "keep this reply", queued, true)
	old := member.Agent().Ref()
	exit, ok := registeredAgent(member.Agent()).ObserveAgentExit(old)
	if !ok || !r.ObserveExit(exit) {
		t.Fatal("exit for the current registration was not recorded")
	}

	live := recovery.Observation{Agent: old, Presence: recovery.Live, Report: recovery.ReadyReport}
	ended := recovery.Observation{Agent: old, Presence: recovery.Exited}
	var record recovery.Record
	record.Step(old.Member.Launch, "before", started, []recovery.Observation{live})
	record.Step(old.Member.Launch, "after", queued, []recovery.Observation{ended})
	disposition, issued := record.ExitDisposition(exit)
	if !issued || !disposition.ReplacementPending() || r.SettleExit(disposition, queued) {
		t.Fatal("the box must survive pending replacement")
	}

	replaced := at.Add(3 * time.Second)
	r.AgentReplaced(member)
	handoffs := r.handoffs
	if member.Agent().Ref() == old || len(handoffs) != 1 || handoffs[0].state != Awaiting {
		t.Fatal("replacement lost the pending participation or handoff")
	}

	var ordinary recovery.Record
	ordinary.Step(old.Member.Launch, "same", queued, []recovery.Observation{ended})
	ordinary.Step(old.Member.Launch, "same", queued.Add(recovery.EndGrace), []recovery.Observation{ended})
	stale, issued := ordinary.ExitDisposition(exit)
	if !issued || stale.ReplacementPending() || r.SettleExit(stale, replaced) {
		t.Fatal("an old exit must not close work for its replacement")
	}

	member.Agent().ReadStatus(Idle, replaced.Add(time.Second))
	message := handoffs[0].message
	if message.state != Delivered {
		batch := readDelivery(r.Instance, member, Idle, replaced.Add(time.Second))
		if batch == nil {
			t.Fatal("replacement could not receive the previous invocation's box")
		}
		r.DeliveryReceived(batch)
	}
	if message.state != Delivered || message.text != "keep this reply" {
		t.Fatalf("replacement box message was not delivered: %v", message)
	}
}
