package turntaking

import (
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func sampleTeamMessage(t *testing.T, to *Member) TeamMessage {
	t.Helper()
	var address staffing.TeamAddress
	if err := address.UnmarshalText([]byte("@audit/writer")); err != nil {
		t.Fatal(err)
	}
	return TeamMessage{Address: address, Sender: staffing.MemberRef{Launch: "audit-run", Name: "audit-writer"},
		Recipient: to.Ref(), At: at, Text: "report"}
}

func TestInboxReceiptSurvivesRestoreAndRepairsAnOlderAddress(t *testing.T) {
	r := newRing()
	input := sampleTeamMessage(t, r.dev)
	if r.TeamMessageState(input) != InboxMissing || !r.ReceiveTeamMessages([]TeamMessage{input}) ||
		r.ReceiveTeamMessages([]TeamMessage{input}) || r.TeamMessageState(input) != InboxPending {
		t.Fatal("a new inbox message was lost or entered the box twice")
	}
	record := r.Record()
	record.Handoffs[0].From.Address = staffing.TeamAddress{}
	record.Handoffs[0].Message.From.Address = staffing.TeamAddress{}
	restarted, err := Restore(record)
	if err != nil {
		t.Fatal(err)
	}
	if !restarted.ReceiveTeamMessage(input) {
		t.Fatal("restoring the old inbox address did not change the model")
	}
	dev := restarted.Member(input.Recipient)
	box := dev.Box()
	if len(box) != 1 || box[0].From().Label() != "@audit/writer" || box[0].Text() != "report" {
		t.Fatalf("restored box = %v", box)
	}
	dev.agent.ReadStatus(Idle, at)
	restarted.DeliveryReceived(restarted.drainBox(dev, at).view())
	if restarted.TeamMessageState(input) != InboxFinished || restarted.ReceiveTeamMessage(input) ||
		!restarted.ReceiveTeamMessages([]TeamMessage{input}) {
		t.Fatal("the delivered message came back to the box")
	}
	stale := input
	stale.Recipient.Launch = "old-run"
	if restarted.TeamMessageState(stale) != InboxStale || restarted.ReceiveTeamMessage(stale) {
		t.Fatal("accepted an item for a replaced launch")
	}
	retired := input
	retired.Recipient.Name = "retired"
	removed := restarted.InboxRemovals([]TeamMessage{input, stale, retired})
	if want := []InboxRemoval{{Index: 0}, {Index: 1}, {Index: 2, RecipientLeft: true}}; !slices.Equal(removed, want) {
		t.Fatalf("inbox removals = %v, want %v", removed, want)
	}
}

func TestTeamQuestionOffersOutsideRepliesAndRestoresOrderedCandidates(t *testing.T) {
	for _, tc := range []struct {
		name     string
		accepted bool
	}{{"accepted", true}, {"refused", false}} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRing()
			input := sampleTeamMessage(t, r.dev)
			var pair staffing.TeamAddress
			if err := pair.UnmarshalText([]byte("@design")); err != nil {
				t.Fatal(err)
			}
			waiter := OutsideMember(input.Address, input.Sender)
			paired := OutsideMember(pair, staffing.MemberRef{Launch: "design-run", Name: "design-lead"})
			r.SetTeamCandidates(map[staffing.MemberRef]TeamCandidates{r.dev.Ref(): {Pair: paired}}, false)
			r.ReceiveTeamMessage(input)
			r.dev.agent.ReadStatus(Idle, at)
			r.DeliveryReceived(r.drainBox(r.dev, at).view())
			r.start(r.dev, at.Add(time.Second))
			_, asked := requireResult[askedOutcome](t, r.stop(r.dev, 1, at.Add(2*time.Second), "result"))
			want := []Party{waiter, r.spec.Party(), paired}
			if !slices.Equal(asked.Question.Candidates(), want) {
				t.Fatalf("candidates = %v, want %v", asked.Question.Candidates(), want)
			}
			record := r.Record()
			restored, err := Restore(record)
			if err != nil {
				t.Fatal(err)
			}
			qs := restored.Member(r.dev.Ref()).Question().Candidates()
			if len(qs) != 3 || qs[0] != waiter || qs[1].Label() != "spec" || qs[2] != paired {
				t.Fatalf("restored candidates = %v", qs)
			}
			r.start(r.dev, at.Add(3*time.Second))
			result, answered := requireResult[teamAnswerOutcome](t, r.stop(r.dev, 2, at.Add(4*time.Second), "@audit/writer"))
			if answered.Recipient != waiter {
				t.Fatalf("chosen party = %+v", answered.Recipient)
			}
			r.FinishTeamAnswer(result.view(), tc.accepted)
			if tc.accepted {
				requireDisplay(t, r.Instance, "@audit/writer", "dev", "")
				display := r.DisplayReading()
				meaning, ok := display.Meaning()
				if holder, team := meaning.Holder.(TeamHolding); !ok || !team || holder.Address != input.Address {
					t.Fatalf("display meaning = %+v", meaning)
				}
			} else {
				requireDisplay(t, r.Instance, "human", "dev", DeliveryUndelivered)
			}
		})
	}
}

func TestTeamAnswerTakesPrecedenceOverLocalWords(t *testing.T) {
	r := newRing()
	input := sampleTeamMessage(t, r.dev)
	remote := OutsideMember(input.Address, input.Sender)
	writer := r.AddMember("writer").Party()
	var humanTeam staffing.TeamAddress
	if err := humanTeam.UnmarshalText([]byte("@human")); err != nil {
		t.Fatal(err)
	}
	other := OutsideMember(humanTeam, staffing.MemberRef{Launch: "other", Name: "human-lead"})
	choices := []Party{writer, remote, other, FromOutside(Human), NoOne()}
	for _, tc := range []struct {
		reply string
		want  Party
	}{
		{"@audit/writer", remote},
		{"@audit/writer, not human", remote},
		{"@human", other},
		{"@missing/writer", Party{}},
		{"@audit/writer and @human", Party{}},
		{"@audit/writer and @human\n@audit/writer", remote},
		{"writer", writer},
		{"human", FromOutside(Human)},
	} {
		if got := readAnswer(tc.reply, choices); got != tc.want {
			t.Errorf("%q = %v, want %v", tc.reply, got, tc.want)
		}
	}
}

func TestLocalAnswerDoesNotFlushAnInboxWhileRecipientHasAQuestion(t *testing.T) {
	r := newRing()
	r.askDev()
	r.tell(r.spec, r.lead, at.Add(2*time.Minute))
	r.start(r.lead, at.Add(3*time.Minute))
	requireResult[askedOutcome](t, r.stop(r.lead, 2, at.Add(4*time.Minute), "question first"))
	r.ReceiveTeamMessage(sampleTeamMessage(t, r.lead))
	r.start(r.dev, at.Add(5*time.Minute))
	requireResult[answerBoxedOutcome](t, r.stop(r.dev, 5, at.Add(6*time.Minute), "lead"))
	if inbox := r.lead.Box(); len(inbox) != 2 || inbox[0].Text() != "report" {
		t.Fatalf("box while answering a question = %v", inbox)
	}
}

func TestReturningTeamHeldTurnRespectsANewerLocalStart(t *testing.T) {
	for _, tc := range []struct {
		name       string
		localStart bool
	}{
		{"held by audit", false},
		{"local start after watcher restart", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRing()
			input := sampleTeamMessage(t, r.dev)
			r.start(r.dev, at)
			r.recordTell(r.dev.Party(), OutsideMember(input.Address, input.Sender), "report", at.Add(time.Second), false)
			requireResult[passedOutcome](t, r.stop(r.dev, 2, at.Add(2*time.Second), "sent"))
			held := r.DisplayTurn()
			address, recipient, ok := held.TeamRecipient()
			if !ok || address != input.Address || recipient != (staffing.Run{Instance: "audit", Launch: input.Sender.Launch}) {
				t.Fatalf("recipient = %v, %v, %t", address, recipient, ok)
			}
			if tc.localStart {
				r.workingStarted(r.lead.Agent(), at.Add(3*time.Second), true)
				requireDisplay(t, r.Instance, input.Address.String(), "dev", "")
			}
			before := r.LogLength()
			returnAt := at.Add(4 * time.Second)
			if returned := r.ReturnTurnFromTeam(held, RecipientExited, returnAt); returned == tc.localStart {
				t.Fatalf("returned = %t with newer local start = %t", returned, tc.localStart)
			}
			if tc.localStart {
				if r.LogLength() != before {
					t.Fatal("the active local turn gained a return from audit")
				}
				return
			}
			requireDisplay(t, r.Instance, "human", "dev", RecipientExited)
			display := r.DisplayTurn()
			if _, _, ok := display.TeamRecipient(); ok || !display.Since.Equal(returnAt) {
				t.Fatalf("display after return = %+v", display)
			}
			if r.ReturnTurnFromTeam(held, RecipientExited, returnAt) || r.LogLength() != before+1 {
				t.Fatal("the same handoff returned twice")
			}
		})
	}
}
