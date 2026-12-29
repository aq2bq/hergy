package turntaking

import (
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestUndeliveredUsesTheBoxDeliveryDecision(t *testing.T) {
	for _, tc := range []struct {
		name      string
		readiness Readiness
		question  bool
		stop      bool
		exited    bool
		want      DeliveryWait
	}{
		{name: "working", readiness: Working, want: DeliveryWorking},
		{name: "permission", readiness: WaitingForPermission, want: DeliveryPermission},
		{name: "unknown", readiness: Unknown, want: DeliveryStatusUnknown},
		{name: "question", readiness: Done, question: true, want: DeliveryUnansweredQuestion},
		{name: "turn end", readiness: Done, stop: true, want: DeliveryTurnEnd},
		{name: "exited", readiness: Done, exited: true, want: DeliveryRecipientMissing},
		{name: "ready", readiness: Idle, want: DeliveryPending},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRing()
			input := TeamMessage{Sender: staffing.MemberRef{Launch: "source", Name: "writer"},
				Recipient: r.lead.Ref(), At: at, Text: "reply"}
			r.ReceiveTeamMessage(input)
			r.lead.agent.readiness, r.lead.agent.exited = tc.readiness, tc.exited
			if tc.question {
				r.lead.question = &question{}
			}
			if tc.stop {
				r.lead.agent.stop = &ObservedStop{Kind: ReportedDone}
			}
			got := r.Undelivered([]TeamMessage{input}, nil, true)
			want := UndeliveredMessages{Member: "lead", Count: 1, OldestAt: at, Reason: tc.want}
			if !slices.Equal(got, []UndeliveredMessages{want}) {
				t.Fatalf("undelivered = %+v, want %+v", got, want)
			}
			if delivered := r.drainBox(r.lead, at) != nil; delivered != (tc.want == DeliveryPending) {
				t.Fatalf("drainBox delivered = %t with wait %q", delivered, tc.want)
			}
		})
	}
}

func TestUndeliveredCountsOnlyInboxMessagesWithoutAReceipt(t *testing.T) {
	r := newRing()
	inbox := []TeamMessage{
		{Recipient: r.lead.Ref(), At: at, Text: "finished"},
		{Recipient: r.lead.Ref(), At: at.Add(time.Second), Text: "boxed"},
		{Recipient: r.lead.Ref(), At: at.Add(2 * time.Second), Text: "unread"},
		{Recipient: r.dev.Ref(), At: at.Add(3 * time.Second), Text: "other recipient"},
		{Recipient: r.spec.Ref(), At: at.Add(4 * time.Second), Text: "recipient left"},
	}
	for i := range inbox {
		inbox[i].Sender = staffing.MemberRef{Launch: "audit", Name: "writer"}
	}
	r.ReceiveTeamMessage(inbox[0])
	r.lead.agent.ReadStatus(Done, at)
	r.deliveryReceived(r.drainBox(r.lead, at))
	r.ReceiveTeamMessage(inbox[1])
	r.lead.agent.ReadStatus(Working, at)
	roster := []staffing.Participation{{Member: r.lead.Ref()}, {Member: r.dev.Ref()}}
	want := []UndeliveredMessages{
		{Member: "dev", Count: 1, OldestAt: inbox[3].At, Reason: DeliveryInboxUnread},
		{Member: "lead", Count: 2, OldestAt: inbox[1].At, Reason: DeliveryWorking},
		{Member: "spec", Count: 1, OldestAt: inbox[4].At, Reason: DeliveryRecipientMissing},
	}
	if got := r.Undelivered(inbox, roster, true); !slices.Equal(got, want) {
		t.Fatalf("undelivered = %+v, want %+v", got, want)
	}
	r.Roster(at.Add(time.Minute), r.dev, r.spec)
	saved, err := Restore(r.Record())
	if err != nil {
		t.Fatal(err)
	}
	roster = roster[1:]
	want[1] = UndeliveredMessages{Member: "lead", Count: 1, OldestAt: inbox[2].At, Reason: DeliveryRecipientMissing}
	if got := saved.Undelivered(inbox, roster, true); !slices.Equal(got, want) {
		t.Fatalf("undelivered after the participation left = %+v, want %+v", got, want)
	}
	var missing *Instance
	got := missing.Undelivered(inbox[3:4], roster, false)
	want = []UndeliveredMessages{{Member: "dev", Count: 1, OldestAt: inbox[3].At, Reason: DeliveryNoWatcher}}
	if !slices.Equal(got, want) {
		t.Fatalf("undelivered before first checkpoint = %+v, want %+v", got, want)
	}
}
