package turntaking

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestDeliveryObservationControlsBoxAndHandoff(t *testing.T) {
	for _, tc := range []struct {
		observation           DeliveryObservation
		recovering, holdsTell bool
		want                  MessageState
	}{
		{InputConfirmed, false, false, Delivered},
		{InputWithoutStatus, false, true, Boxed},
		{InputNotReady, false, false, Boxed},
		{InputRecipientGone, false, true, Undelivered},
		{InputRecipientGone, true, true, Boxed},
		{InputUnconfirmed, true, false, Undelivered},
		{InputFailed, true, false, Undelivered},
	} {
		r := newRing()
		note := r.recordTell(r.lead.Party(), r.dev.Party(), "work", at, true)
		r.dev.Agent().ReadStatus(Idle, at)
		batch := readDelivery(r.Instance, r.dev, Idle, at)
		var disposition recovery.RecipientDisposition
		if tc.recovering {
			disposition = recovery.RestoreHeldTell(batch.Recipient())
		}
		got := r.ObserveDelivery(batch, tc.observation, disposition, at)
		wantHandoff := Awaiting
		if tc.want == Undelivered {
			wantHandoff = ReturnedToOutside
		}
		if tc.observation.HoldsTellDuringRecovery(recovery.RestoreHeldTell(batch.Recipient())) != tc.holdsTell || got != tc.want ||
			note.message.state != tc.want || note.handoff.state != wantHandoff || (len(r.dev.Box()) != 0) != (tc.want == Boxed) {
			t.Errorf("observation %v, recovering=%v: state=%v, box=%v, handoff=%v",
				tc.observation, tc.recovering, got, r.dev.Box(), note.handoff.state)
		}
	}
}

func TestNextDeadlineChoosesAReportOrUnconfirmedEnd(t *testing.T) {
	r := newRing()
	r.tell(r.lead, r.dev, at)
	a := r.dev.Agent()
	r.start(r.dev, at)
	if got := r.NextDeadline(); !got.IsZero() {
		t.Fatalf("working turn has deadline %v", got)
	}
	stopped := at.Add(time.Second)
	a.ReadStatus(Done, stopped)
	if got := r.NextDeadline(); !got.Equal(stopped.Add(OpenGrace)) {
		t.Fatalf("unconfirmed end deadline = %v", got)
	}
	report := ObservedStop{Kind: ReportedDone, ReportedAt: stopped, SeenAt: stopped}
	r.observeStop(a, report)
	if got := r.NextDeadline(); !got.Equal(stopped.Add(SignalGrace)) {
		t.Fatalf("reported completion deadline = %v", got)
	}
}

func TestDisplayMeaningAndPendingFollowQuestionBeforeBox(t *testing.T) {
	r := newRing()
	fresh := r.DisplayReading()
	if _, ok := fresh.Meaning(); ok {
		t.Fatal("fresh holder had a turn line")
	}
	r.recordTell(r.spec.Party(), r.lead.Party(), "wait", at, true)
	if got := r.Pending(); !slices.Equal(got.Boxed, []string{"lead"}) || got.QuestionMember != "" {
		t.Fatalf("pending before question = %+v", got)
	}
	q := r.askDev()
	view := r.DisplayReading()
	if got, ok := view.Meaning(); !ok || got.Kind != AskedMemberHolding || got.Holder != "dev" || got.From != "lead" {
		t.Fatalf("question display = %+v, %v", got, ok)
	}
	if got := r.Pending(); got.QuestionMember != "dev" || !slices.Equal(got.Waiting, []string{"lead"}) || len(got.Boxed) != 0 {
		t.Fatalf("question did not take precedence: %+v", got)
	}
	r.questionFailed(q, at.Add(time.Hour))
	view = r.DisplayReading()
	if got, ok := view.Meaning(); !ok || got.Kind != OutsideHolding || got.Why != Unanswered {
		t.Fatalf("outside display = %+v, %v", got, ok)
	}
}

func TestRecordRestoresQuestionBoxAndHookWithoutAliasing(t *testing.T) {
	r := newRing()
	r.tell(r.lead, r.dev, at)
	r.start(r.dev, at)
	r.dev.Agent().ReadStatus(Idle, at.Add(time.Second))
	hook := acceptedHook(t, r.dev.Agent(), at.Add(2*time.Second), "reply")
	readHook(r.Instance, hook, false)
	r.recordTell(r.spec.Party(), r.lead.Party(), "wait", at.Add(3*time.Second), true)
	record := r.Record()
	restored, err := Restore(record)
	if err != nil {
		t.Fatal(err)
	}
	dev, lead := restored.NamedMember("dev"), restored.NamedMember("lead")
	q := dev.Question()
	if dev == r.dev || lead == r.lead || q == nil || dev.question.turn.reply != "reply" ||
		q.Waiting()[0] != lead || dev.question.handoffs[0] != restored.handoffs[0] || len(lead.Box()) != 1 {
		t.Fatal("record restore lost relationships or reused pointers from the old team")
	}
	if disposition, kept := restored.hookReplies[keyForHook(hook)]; !kept || disposition != ReplyUsedByQuestion {
		t.Fatalf("restored reply = %v, %v", disposition, kept)
	}
	restored.QuestionFailed(q, at.Add(time.Minute))
	if r.dev.Question() == nil {
		t.Fatal("restored team changed its source")
	}
	broken := record
	broken.Log = []TurnLogRecord{{Kind: TurnResolved}}
	if _, err := Restore(broken); err == nil {
		t.Fatal("invalid log reference was accepted")
	}
}

func TestSetParticipationsPreservesHandoffsAndDownRemovesOnlyItsHire(t *testing.T) {
	r := newRing()
	worker := r.Hire(r.lead, "scroll", 1)
	note := r.tell(r.lead, worker, at)
	plan, ok := registeredAgent(worker.Agent()).PlanWorkerDown(worker.Name)
	if !ok {
		t.Fatal("no down plan for fixture hire")
	}
	roster := []staffing.Participation{
		{Label: r.lead.Name, Member: r.lead.Ref(), Agent: r.lead.Agent().Ref()},
		{Label: worker.Name, Member: worker.Ref(), Agent: worker.Agent().Ref(), Hirer: r.lead.Ref()},
	}
	roster[1].Agent.ID = "replacement"
	if !r.SetParticipations(roster, at) || r.Member(worker.Ref()) != worker || worker.Agent().Ref() != roster[1].Agent ||
		note.handoff.state != Awaiting || r.SetParticipations(roster, at) {
		t.Fatal("roster refresh lost the participation or handoff")
	}
	if r.RemoveWorker(staffing.Down{}, at) || !r.RemoveWorker(plan, at) || note.handoff.state != Removed {
		t.Fatal("down did not remove exactly the authorized worker")
	}
	next := r.Hire(r.lead, worker.Name, 2)
	if r.RemoveWorker(plan, at) || r.Member(next.Ref()) != next {
		t.Fatal("old down plan reached the new hire")
	}
}

func TestReadingStateCopiesThePendingReportAndRecognizesFold(t *testing.T) {
	r := newRing()
	a := r.dev.Agent()
	start := PaneReading{Agent: a.Ref(), Readiness: Working, ReportedAt: at}
	r.ReadPanes(PaneReadings{Now: []PaneReading{start}, At: at})
	tell := r.tell(r.lead, r.dev, at.Add(time.Second))
	stopAt := at.Add(2 * time.Second)
	report := PaneReading{Agent: a.Ref(), Readiness: Done, ReportsDone: true, Sequence: 3, ReportedAt: stopAt}
	r.ReadPanes(PaneReadings{Before: []PaneReading{start}, Now: []PaneReading{report}, At: stopAt})
	recordedAgent := func() *AgentRecord {
		for _, member := range r.Record().Participations {
			if member.Ref == r.dev.Ref() {
				return member.Agent
			}
		}
		t.Fatal("record lost the member")
		return nil
	}
	got := recordedAgent()
	if got.Current == nil || got.Last != nil || got.Stop == nil || tell.handoff.turn != nil {
		t.Fatalf("reading before report settled = %+v", got)
	}
	got.Stop.Seq++
	if recordedAgent().Stop.Seq != report.Sequence {
		t.Fatal("readout exposed the mutable report")
	}
	stillDone := PaneReadings{Before: []PaneReading{report}, Now: []PaneReading{report},
		At: stopAt.Add(SignalGrace), Reply: func(staffing.AgentRef, StopKind) string { return "reply" }}
	r.ReadPanes(stillDone)
	got = recordedAgent()
	if got.Current != nil || got.Last == nil || got.Stop != nil || tell.handoff.turn != nil {
		t.Fatalf("reading after report settled = %+v", got)
	}
	stillDone.At = stopAt.Add(OpenGrace)
	r.ReadPanes(stillDone)
	if q := r.dev.question; q == nil || q.turn != a.last || q.turn.reply != "reply" ||
		len(q.handoffs) != 1 || q.handoffs[0] != tell.handoff || tell.handoff.turn != q.turn {
		t.Fatal("settling did not fold the delivered handoff into the reported turn")
	}
}

func TestLegacyTellKeepsUnverifiedSenderOutsideAndRefusesAbsentTarget(t *testing.T) {
	r := newRing()
	if got := r.RecordLegacyTell("lead", "absent", "missing", at, recovery.RecipientDisposition{}); got != nil {
		t.Fatal("tell for an absent target was accepted")
	}
	got := r.RecordLegacyTell("unregistered", "dev", "outside", at, recovery.RestoreHeldTell(staffing.AgentRef{}))
	if got == nil || got.From != FromOutside(OutsideUnidentified) || got.To != r.dev.Party() {
		t.Fatalf("legacy origin = %+v", got)
	}
}

func TestCorrectedReplyAppearsInRollbackOnlyUntilItsQuestionIsAsked(t *testing.T) {
	r := newRing()
	a := r.dev.Agent()
	r.tell(r.lead, r.dev, at)
	r.start(r.dev, at.Add(time.Second))
	stopped := at.Add(2 * time.Second)
	a.ReadStatus(Idle, stopped)
	r.tell(r.spec, r.dev, stopped.Add(time.Second))
	r.start(r.dev, stopped.Add(2*time.Second))
	hook := acceptedHook(t, a, stopped, "first reply")
	readHook(r.Instance, hook, false)
	want := []RollbackQuestion{{Member: "dev", Reply: "first reply", Waiting: []string{"lead"}}}
	if got := r.RollbackQuestions(); !reflect.DeepEqual(got, want) {
		t.Fatalf("rollback questions = %+v", got)
	}
	// Receipt of the second reply makes room for the earlier question.
	readHook(r.Instance, acceptedHook(t, a, stopped.Add(3*time.Second), "second reply"), false)
	r.questionFailed(r.dev.question, stopped.Add(4*time.Second))
	a.ReadStatus(Idle, stopped.Add(5*time.Second))
	r.startQueuedQuestion(a, stopped.Add(5*time.Second))
	if r.dev.Question() == nil || r.dev.question.turn.reply != "first reply" || len(r.RollbackQuestions()) != 0 {
		t.Fatal("question stayed on the rollback list after being asked")
	}
}
