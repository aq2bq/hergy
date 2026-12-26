package turntaking

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestTellPlansSourceBodyAndOutside(t *testing.T) {
	for _, tc := range []struct {
		request                       TellRequest
		source                        TellSource
		outside, missing, needsSender bool
	}{
		{TellRequest{From: "a", To: "b", Pane: "caller"}, TellFromName, false, true, false},
		{TellRequest{To: "b", Pane: "caller", Body: " "}, TellFromPane, false, false, false},
		{TellRequest{To: " HUMAN ", Pane: "caller"}, TellFromPane, true, false, true},
		{TellRequest{To: "outside", Dry: true, Pane: "caller"}, TellFromOutside, true, false, false},
		{TellRequest{To: "human", From: "a", Dry: true}, TellFromName, true, false, false},
	} {
		got := tc.request.Plan()
		if got.Source != tc.source || got.Outside != tc.outside || got.MissingBody != tc.missing ||
			got.NeedsSender("") != tc.needsSender || got.NeedsSender("a") {
			t.Errorf("tell plan for %+v = %+v", tc.request, got)
		}
	}
}

func TestTellPartyPriorityAndRecoveryFallback(t *testing.T) {
	parties := TellParties{{"demo-lead", "lead"}, {"demo-demo-lead", "demo-lead"}, {"demo-reviewer", "reviewer"}}
	if got, ok := parties.Find("demo-lead"); !ok || got != "demo-demo-lead" {
		t.Fatalf("short name priority = %v, %t", got, ok)
	}
	if got, ok := parties.Find("demo-reviewer"); !ok || got != "demo-reviewer" {
		t.Fatalf("full name fallback = %v, %t", got, ok)
	}
	hires := TellParties{{"unrelated", "unrelated"}, {"demo-helper", "helper"}, {"helper", "helper"}}
	var checked []string
	read := func(hire string) recovery.RecipientDisposition {
		checked = append(checked, hire)
		if hire == "helper" {
			return recovery.RestoreHeldTell(staffing.AgentRef{ID: "original"})
		}
		return recovery.RecipientDisposition{}
	}
	if got, ok := parties.Recipient("lead", hires, read); !ok || got != "demo-lead" || len(checked) != 0 {
		t.Fatalf("active party = %v, %t, recovery reads = %v", got, ok, checked)
	}
	if got, ok := parties.Recipient("helper", hires, read); !ok || got != "helper" ||
		!slices.Equal(checked, []string{"demo-helper", "helper"}) {
		t.Fatalf("fallback party = %v, %t, recovery reads = %v", got, ok, checked)
	}
	if got, ok := parties.Recipient("missing", hires, read); ok || got != "" || len(checked) != 2 {
		t.Fatalf("unknown party = %v, %t, recovery reads = %v", got, ok, checked)
	}
}

func TestTellOriginOnlyUsesAnEligibleParty(t *testing.T) {
	launch := staffing.Restore(staffing.Registration{Ref: "launch", Invocations: map[string]staffing.Invocation{
		"demo-a": {Label: "demo-a", ID: "a", Pane: "current"},
	}})
	parties := TellParties{{"demo-a", "a"}}
	observed := []staffing.PaneObservation{
		{Label: "foreign", Pane: "foreign"},
		{Label: "demo-a", Pane: "old"},
		{Label: "demo-a", Pane: "current"},
	}
	if origin := parties.Origin(launch, "current", observed); !origin.Accepted.Valid() || origin.Accepted.Member().Name != "demo-a" || origin.RegisteredLabel != "demo-a" {
		t.Fatalf("current origin = %+v", origin)
	}
	if origin := parties.Origin(launch, "old", observed); origin.Accepted.Valid() {
		t.Fatal("a stale pane was accepted as the member")
	}
	if origin := parties.Origin(launch, "foreign", observed); !origin.Accepted.Valid() || origin.Accepted.Member().Name != "" || origin.RegisteredLabel != "" {
		t.Fatalf("outside origin = %+v", origin)
	}
}

func TestQuestionInputIncludesOutsideAndNobodyAndWaitsFiveSeconds(t *testing.T) {
	a, b := &Member{Name: "a"}, &Member{Name: "b"}
	input := (questionReader{&question{candidates: []Party{a.Party(), b.Party()}}}).Input()
	if want := []Party{a.Party(), b.Party(), FromOutside(Human), NoOne()}; !slices.Equal(input.Choices, want) || input.Wait != 5*time.Second {
		t.Fatalf("question input = %+v", input)
	}
}

func TestBoxInputUsesItsRecipientAndKeepsTellAndReplyTextDistinct(t *testing.T) {
	from, to := (&Member{Name: "sender"}).Party(), (&Member{Name: "recipient"}).Party()
	tell := "opening\n" + strings.Repeat("line\n", 81) + "end"
	reply := "opening\n" + strings.Repeat("line\n", 79) + "end"
	batch := boxDeliveryReader{&boxDelivery{messages: []*message{
		{from: FromOutside(Human), to: to, text: tell, delivery: DirectTell},
		{from: from, to: to, text: reply, delivery: QuestionDelivery},
	}}}
	input := batch.Input()
	if input.From != from || input.To != to || len(input.Messages) != 2 {
		t.Fatalf("box input = %+v", input)
	}
	if input.Messages[0].InputText() != tell || input.Messages[1].InputText() != strings.TrimPrefix(reply, "opening\n") {
		t.Fatal("the tell and the 80-line handoff reply used the wrong text")
	}
}

func TestNudgeMessageSenderAndStopFollowUp(t *testing.T) {
	if got := (NudgeRequest{Caller: "pane"}).Message(); !got.UseDefault || got.SenderPane != "pane" {
		t.Fatalf("empty nudge = %+v", got)
	}
	if got := (NudgeRequest{Body: " ", Caller: "pane", Dry: true}).Message(); got.UseDefault || got.Body != " " || got.SenderPane != "" {
		t.Fatalf("explicit nudge = %+v", got)
	}
	agent := "demo-a"
	configured := []string{agent}
	if got := (NudgeMessage{SenderPane: "pane"}).Sender(agent, configured); got != agent {
		t.Fatalf("configured sender = %v", got)
	}
	if got := (NudgeMessage{SenderPane: "pane"}).Sender("demo-worker", configured); got != "" {
		t.Fatalf("outside sender = %v", got)
	}
	if got := (NudgeMessage{}).Sender(agent, configured); got != "" {
		t.Fatalf("preview sender = %v", got)
	}
	for _, action := range []StopAction{StopNothing, StopNoLongerWorking, StopEscapesExhausted, StopRefuseSelf, StopWait, StopSendEscape} {
		want := action == StopNoLongerWorking || action == StopEscapesExhausted
		if got := action.FollowUpRefresh(); got != want {
			t.Errorf("refresh after %v = %t", action, got)
		}
	}
}

func TestScreenObservationKeepsOrRestartsItsBaseline(t *testing.T) {
	first := time.Unix(1000, 0)
	later := first.Add(2*time.Minute + 59*time.Second)
	prior := ScreenReading{Hash: "first", At: first}
	for _, tc := range []struct {
		hash        string
		live        bool
		status      Readiness
		newBaseline bool
		unchanged   bool
	}{
		{"", true, Working, false, false},
		{"first", false, Working, false, false},
		{"first", true, Idle, false, false},
		{"first", true, Working, false, true},
		{"changed", true, Working, true, false},
	} {
		got, minutes := prior.ObserveScreen(tc.hash, tc.live, tc.status, later)
		want := prior
		if tc.newBaseline {
			want = ScreenReading{Hash: tc.hash, At: later}
		}
		if got != want || (minutes != nil) != tc.unchanged || (minutes != nil && *minutes != 2) {
			t.Fatalf("screen observation for %+v = %+v, %v", tc, got, minutes)
		}
	}
}
