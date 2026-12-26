package turntaking

import (
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

func registeredAgent(a *Agent) *staffing.Launch {
	ref := a.Ref()
	registration := staffing.Registration{Ref: ref.Member.Launch,
		Invocations: map[string]staffing.Invocation{
			ref.Member.Name: {Label: ref.Member.Name, ID: ref.ID, Pane: ref.Pane},
		},
	}
	if hire := ref.Member.Hire; hire != (staffing.HireRef{}) {
		registration.Hires = []staffing.Hire{{Name: hire.Name, Time: hire.At}}
	}
	return staffing.Restore(registration)
}

func acceptedHook(t *testing.T, agent *Agent, written time.Time, reply string) staffing.AcceptedTurnDone {
	t.Helper()
	ref := agent.Ref()
	notice, disposition := registeredAgent(agent).AcceptTurnDone(staffing.TurnDoneSignal{
		Launch: ref.Member.Launch, Label: ref.Member.Name, ID: ref.ID, Pane: ref.Pane, At: written, Text: reply,
	})
	if disposition != staffing.SignalAccepted || notice.Agent() != ref {
		t.Fatalf("fixture hook for %v was refused or misattributed: %v", ref, disposition)
	}
	return notice
}

func TestE8DisplayUsesTheHandoffOfTheQuestionOrFailure(t *testing.T) {
	r := newRing()
	questionHandoff := r.tell(r.lead, r.dev, at).handoff
	r.start(r.dev, at.Add(time.Second))
	r.tell(r.spec, r.lead, at.Add(2*time.Second))
	requireResult[askedOutcome](t, r.stop(r.dev, 3, at.Add(time.Minute), "result"))
	requireDisplay(t, r.Instance, "dev", "lead", "")
	if r.DisplayTurn().Handoff != questionHandoff.view() {
		t.Fatal("question display points to the wrong handoff")
	}

	r = newRing()
	failed := r.recordTell(r.spec.Party(), r.dev.Party(), "queued", at, true).handoff
	r.dev.Agent().ReadStatus(Idle, at)
	box := r.drainBox(r.dev, at.Add(time.Second))
	r.tell(r.lead, r.spec, at.Add(2*time.Second))
	r.deliveryFailed(box, at.Add(3*time.Second))
	requireDisplay(t, r.Instance, "human", "spec", DeliveryUndelivered)
	if r.DisplayTurn().Handoff != failed.view() {
		t.Fatal("failure display points to the wrong handoff")
	}
}

func TestExitedAgentCanStillSupplyAcceptedTurnDone(t *testing.T) {
	r := newRing()
	agent := r.dev.Agent()
	turn := r.start(r.dev, at)
	if _, dropped := readHook(r.Instance, staffing.AcceptedTurnDone{}, false); !dropped {
		t.Fatal("zero acceptance can advance a turn")
	}
	exit, ok := registeredAgent(agent).ObserveAgentExit(agent.Ref())
	if !ok || !r.ObserveExit(exit) {
		t.Fatal("exit was not recorded")
	}
	notice := acceptedHook(t, agent, at.Add(time.Second), "last reply")
	got, dropped := readHook(r.Instance, notice, false)
	requireOutcome[RestedOutcome](t, got)
	if dropped || got.Turn != turn.view() ||
		turn.reply != "last reply" || agent.current != nil {
		t.Fatalf("accepted completion was lost or started another turn: %+v", got)
	}
}

func TestE7CleanupPaneCannotReachTell(t *testing.T) {
	r := newRing()
	old := r.dev.Agent().Ref()
	registration := registeredAgent(r.dev.Agent()).Registration()
	registration.Replacements = map[string]staffing.Replacement{old.Member.Name: {
		Previous: registration.Invocations[old.Member.Name], Request: "replacement", Stage: staffing.CleanupPending,
	}}
	launch := staffing.Restore(registration)
	origin, ok := launch.ResolveTellOrigin(old.Pane, []staffing.PaneObservation{{Label: old.Member.Name, Pane: old.Pane}})
	if ok || origin.Valid() || r.CanTell(origin, r.spec.Party()) ||
		r.RecordTell(origin, r.spec.Party(), "must be refused", at, recovery.RecipientDisposition{}) != nil || len(r.handoffs) != 0 {
		t.Fatal("CleanupPending pane could reach a tell")
	}
}

func TestRegisteredSenderUsesSourceRunAndRejectsSelfTell(t *testing.T) {
	r := newRing()
	originFor := func(launch *staffing.Launch, pane staffing.PaneRef) staffing.AcceptedTellOrigin {
		t.Helper()
		origin, ok := launch.ResolveTellOrigin(pane, []staffing.PaneObservation{{Label: "lead", Pane: "lead"}})
		if !ok {
			t.Fatal("fixture sender refused")
		}
		return origin
	}
	local := registeredAgent(r.lead.Agent())
	other := local.Registration()
	other.Ref = "foreign"
	foreign := originFor(staffing.Restore(other), "lead")
	got := r.RecordTell(foreign, r.lead.Party(), "cross-team", at, recovery.RecipientDisposition{})
	if got == nil || got.From.outside != OutsideAgent || got.From.outsideMember != foreign.Member() {
		t.Fatalf("foreign sender = %+v", got)
	}
	origin := originFor(local, "lead")
	if r.CanTell(origin, r.lead.Party()) || r.RecordTell(origin, r.lead.Party(), "self", at, recovery.RecipientDisposition{}) != nil {
		t.Fatal("local self-tell accepted")
	}
	if got := r.RecordTell(origin, r.dev.Party(), "local", at, recovery.RecipientDisposition{}); got == nil || got.From != r.lead.Party() {
		t.Fatal("local sender was lost")
	}
	unregistered := originFor(local, "unregistered")
	if got := r.RecordTell(unregistered, r.dev.Party(), "outside", at, recovery.RecipientDisposition{}); got == nil || got.From != FromOutside(OutsideUnidentified) {
		t.Fatal("unregistered sender was not represented as outside")
	}
}

func TestAcceptedWorkerTurnDoneCannotReachSameNameRehire(t *testing.T) {
	r := newRing()
	old := r.Hire(r.lead, "scroll", 1)
	handoff := r.tell(r.lead, old, at).handoff
	r.start(old, at)
	notice := acceptedHook(t, old.Agent(), at.Add(time.Second), "old")
	r.Roster(at.Add(2*time.Second), r.lead, r.spec, r.dev)
	worker := r.Hire(r.lead, "scroll", 2)
	turn := r.start(worker, at.Add(time.Minute))
	got, dropped := readHook(r.Instance, notice, false)
	if old.Ref() == worker.Ref() || handoff.state != Removed || handoff.To() != old.Party() {
		t.Fatal("same-name hire reused the previous participation")
	}
	requireOutcome[ReturnedToOutsideOutcome](t, got)
	if dropped || !containsReply(got.Text, "old") ||
		worker.Agent().current != turn || len(turn.handoffs) != 0 {
		t.Fatalf("accepted evidence from the old hire changed the new turn: %+v", got)
	}
}

func TestLateTurnDoneCannotCloseANewerTurn(t *testing.T) {
	r := newRing()
	a := r.dev.Agent()
	first := r.tell(r.lead, r.dev, at).handoff
	r.start(r.dev, at.Add(time.Second))
	written := at.Add(30 * time.Second)
	stopped := written.Add(time.Second)
	a.ReadStatus(Idle, stopped)
	r.ReadPanes(PaneReadings{Now: []PaneReading{{Agent: a.Ref(), Readiness: Idle}}, At: stopped.Add(OpenGrace)})
	if first.state != ReturnedToOutside {
		t.Fatalf("first handoff did not close: %v", first.state)
	}
	began := stopped.Add(OpenGrace + 2*time.Second)
	next := r.tell(r.spec, r.dev, began.Add(-time.Second)).handoff
	turn := r.start(r.dev, began)
	notice := acceptedHook(t, a, written, "result x")
	result, dropped := readHook(r.Instance, notice, true)
	boxed := requireOutcome[QuestionBoxedOutcome](t, result)
	if dropped || result.Turn != first.turn.view() || first.turn.reply != "result x" {
		t.Fatalf("late turn-done did not correct the earlier turn: %+v", result)
	}
	queued := r.dev.waitingQuestions
	if len(queued) != 1 || boxed.Question != queued[0].view() || queued[0].turn != first.turn {
		t.Fatalf("boxed question = %+v, want the earlier turn's queued question", boxed.Question)
	}
	if a.current != turn || next.state != Awaiting || r.dev.Question() != nil {
		t.Fatal("late completion changed the second turn or its handoff")
	}
	result, dropped = readHook(r.Instance, acceptedHook(t, a, began, "result y"), true)
	if dropped || result == nil || result.Turn != turn.view() {
		t.Fatal("the actual second completion was lost")
	}
}

func TestFirstWorkingReadingDoesNotSetAnEarliestTurnDoneTime(t *testing.T) {
	r := newRing()
	a := r.dev.Agent()
	turn := readWorking(r.Instance, a, at.Add(2*time.Second), true)
	result, dropped := readHook(r.Instance, acceptedHook(t, a, at.Add(time.Second), "already written"), true)
	if dropped || result == nil || result.Turn != turn.view() {
		t.Fatal("a first observation was mistaken for evidence of a start")
	}
}

func TestE3ExitOnlySettlesWithNoReplacementAndReturnsTheBox(t *testing.T) {
	for _, restart := range []bool{false, true} {
		r := newRing()
		dev := r.dev
		a := dev.Agent()
		tell := r.tell(r.lead, dev, at).handoff
		turn := r.start(dev, at.Add(time.Second))
		boxed := r.recordTell(r.lead.Party(), dev.Party(), "queued", at.Add(2*time.Second), true).handoff
		exit, ok := registeredAgent(a).ObserveAgentExit(a.Ref())
		if !ok || !r.ObserveExit(exit) || r.SettleExit(recovery.RecipientDisposition{}, at) {
			t.Fatal("Staffing did not announce exit or a zero disposition could settle it")
		}
		if !slices.Equal(r.UnsettledExits(), []staffing.AgentRef{a.Ref()}) ||
			tell.state != Awaiting || !isOpenTurn(turn) || len(dev.Box()) != 1 || readDelivery(r.Instance, dev, dev.Agent().readiness, at) != nil {
			t.Fatal("exit alone consumed the turn or allowed delivery")
		}
		var record recovery.Record
		observed := recovery.Observation{Agent: a.Ref(), Presence: recovery.Exited}
		live := recovery.Observation{Agent: a.Ref(), Presence: recovery.Live, Report: recovery.ReadyReport}
		record.Step(r.Launch(), "before", at, []recovery.Observation{live})
		instance, deadline := recovery.ServerInstance("before"), at.Add(time.Second+recovery.EndGrace)
		if restart {
			instance, deadline = "after", at.Add(time.Second+recovery.ReportGrace)
		}
		record.Step(r.Launch(), instance, at.Add(time.Second), []recovery.Observation{observed})
		decision, issued := record.ExitDisposition(exit)
		if issued != restart || (issued && !decision.ReplacementPending()) || r.SettleExit(decision, at.Add(time.Second)) {
			t.Fatal("exit settled while still within the observation window or pending replacement")
		}
		if restart {
			observed.Presence = recovery.Unavailable
		}
		record.Step(r.Launch(), instance, deadline, []recovery.Observation{observed})
		decision, issued = record.ExitDisposition(exit)
		if !issued || !r.SettleExit(decision, deadline) || r.SettleExit(decision, deadline) {
			t.Fatal("exit was lost or settled twice")
		}
		if len(r.UnsettledExits()) != 0 || turn.end.Route != AgentEnded || a.current != nil || len(dev.Box()) != 0 || tell.state != ReturnedToOutside ||
			boxed.state != ReturnedToOutside || boxed.message.state != Undelivered {
			t.Fatal("final exit did not settle the turn and both handoffs")
		}
		requireWaits(t, r.Instance)
		requireDisplay(t, r.Instance, "human", "lead", RecipientExited)
	}
}
