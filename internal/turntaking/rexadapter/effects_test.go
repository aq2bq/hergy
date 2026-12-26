package rexadapter

import (
	"bytes"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestOutsideReasonsKeepWatcherLogAndMarks(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	const edge = "recipient -> the human: the turn went to the human (via codex)\n"
	at := time.Date(2026, 1, 1, 9, 10, 11, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		reason turntaking.OutsideReason
		log    string
		mark   string
	}{
		{"no reason", "", edge, "✓"},
		{"silent", turntaking.Silent, "recipient stopped without writing a line; sender waits for the answer. nothing to hand on, so the turn is the human's (via codex)\n", "✗"},
		{"nobody", turntaking.Nobody, "recipient answered nobody; nothing to hand on, so the turn is the human's (via codex)\n", "✗"},
		{"unclear", turntaking.Unclear, "recipient's answer names no one party; the turn is the human's (via codex)\n", "✗"},
		{"unanswered", turntaking.Unanswered, edge, "✗"},
		{"delivery undelivered", turntaking.DeliveryUndelivered, edge, "✗"},
		{"recipient exited", turntaking.RecipientExited, edge, "✗"},
		{"end unconfirmed", turntaking.EndUnconfirmed, edge, "✗"},
		{"unknown reason in an existing file", turntaking.OutsideReason("older-reason"), edge, "✗"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			band := NewBand("fixture", nil, nil, nil)
			effects := Effects{Log: &log, Band: band, Clock: func() time.Time { return at }}
			effects.toHuman("recipient", tc.reason, []string{"sender"}, " (via codex)")
			if got := log.String(); got != tc.log {
				t.Fatalf("log = %q, want %q", got, tc.log)
			}
			if got := band.eventsLine(120); got != " 09:10:11 recipient→human "+tc.mark {
				t.Fatalf("band = %q, want return mark %q", got, tc.mark)
			}
		})
	}
}

func TestAnswerToSelfInRestoredQuestionReturnsHandoffToHuman(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	askedAt := time.Date(2026, 1, 1, 9, 10, 11, 0, time.UTC)
	member := &turntaking.MemberRecord{Name: "recipient", Ref: staffing.MemberRef{Launch: "fixture", Name: "recipient"}}
	sender := &turntaking.MemberRecord{Name: "sender", Ref: staffing.MemberRef{Launch: "fixture", Name: "sender"}}
	ref := staffing.AgentRef{Member: member.Ref, ID: "start", Pane: "recipient-pane"}
	agent := &turntaking.AgentRecord{Member: member, Ref: ref, Readiness: turntaking.Idle}
	member.Agent = agent
	completed := &turntaking.TurnRecord{Agent: agent, Reply: "original reply", End: &turntaking.TurnEnd{Route: turntaking.TurnDone, At: askedAt}}
	handoff := &turntaking.HandoffRecord{From: turntaking.PartyRecord{Member: sender}, To: turntaking.PartyRecord{Member: member},
		Turn: completed, State: turntaking.Asked}
	member.Question = &turntaking.QuestionRecord{Turn: completed, AskedAt: askedAt,
		Candidates: []*turntaking.MemberRecord{member}, Handoffs: []*turntaking.HandoffRecord{handoff}}
	instance, err := turntaking.Restore(turntaking.InstanceRecord{Launch: "fixture",
		Participations: []*turntaking.MemberRecord{sender, member}, Handoffs: []*turntaking.HandoffRecord{handoff}})
	if err != nil {
		t.Fatal(err)
	}
	launch := staffing.Restore(staffing.Registration{Ref: ref.Member.Launch, Invocations: map[string]staffing.Invocation{
		member.Name: {Label: member.Name, ID: ref.ID, Pane: ref.Pane},
	}})
	at := askedAt.Add(time.Second)
	signal, disposition := launch.AcceptTurnDone(staffing.TurnDoneSignal{
		Launch: ref.Member.Launch, Label: member.Name, ID: ref.ID, Pane: ref.Pane, At: at, Text: member.Name,
	})
	if disposition != staffing.SignalAccepted {
		t.Fatalf("fixture hook disposition = %v, want accepted", disposition)
	}
	results := instance.ReadPanes(turntaking.PaneReadings{At: at, Signals: []staffing.AcceptedTurnDone{signal}})
	if len(results) != 1 || results[0].Completion == nil {
		t.Fatalf("effects = %+v, want one completion", results)
	}
	result := results[0].Completion
	outside, ok := result.Outcome.(turntaking.ReturnedToOutsideOutcome)
	if !ok || outside.Why != turntaking.DeliveryUndelivered ||
		len(result.Text) != 1 || result.Text[0] != completed.Reply {
		t.Fatalf("completion = %+v, want the original reply returned outside after failed delivery", result)
	}
	handoffs := instance.Record().Handoffs
	if len(handoffs) != 1 || handoffs[0].State != turntaking.ReturnedToOutside {
		t.Fatalf("handoffs = %+v, want the original handoff returned outside", handoffs)
	}
	var log bytes.Buffer
	band := NewBand("fixture", nil, nil, nil)
	effects := Effects{Instance: instance, Log: &log, Band: band, Clock: func() time.Time { return at }}
	effects.Perform(member.Name, results[0])
	if got, want := log.String(), "recipient -> the human: the turn went to the human\n"; got != want {
		t.Fatalf("log = %q, want %q", got, want)
	}
	if got, want := band.eventsLine(120), " 09:10:12 recipient→human ✗"; got != want {
		t.Fatalf("band = %q, want %q", got, want)
	}
}
