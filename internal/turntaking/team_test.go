package turntaking

import (
	"slices"
	"testing"
	"time"
)

func TestRosterRemovalReturnsAnUndeliveredWorkerTurnOutside(t *testing.T) {
	r := newRing()
	worker := r.Hire(r.lead, "worker", 1)
	h := r.tell(r.lead, worker, at).handoff
	r.Roster(at, r.lead, r.spec, r.dev, worker)
	requireWaits(t, r.Instance, "lead → worker")
	r.Roster(at.Add(time.Second), r.lead, r.spec, r.dev)
	if h.state != Removed || worker.Agent() != nil || worker.hire != nil {
		t.Fatal("stopped worker remains")
	}
	requireWaits(t, r.Instance)
	requireDisplay(t, r.Instance, "human", "worker", Unanswered)
}

func TestRosterPrunesReferencesFromRetainedRun(t *testing.T) {
	r := newRing()
	old := r.AddMember("old")
	r.HandsTheTurnTo(r.lead.Party(), old.Party())
	r.tell(r.lead, old, at)
	r.start(old, at)
	r.tell(old, r.lead, at)
	r.tell(r.spec, r.lead, at)
	r.start(r.lead, at)
	_, asked := requireResult[askedOutcome](t, r.stop(r.lead, 3, at, "keep question"))
	q := asked.Question
	r.tell(old, r.lead, at)
	keepOutside := r.recordTell(FromOutside(Human), r.lead.Party(), "outside", at, false)
	keepSpec := r.tell(r.spec, r.lead, at)
	keepLead := r.start(r.lead, at)
	r.tell(r.lead, old, at)
	r.recordTell(r.lead.Party(), old.Party(), "remove recipient", at, true)
	r.recordTell(old.Party(), r.lead.Party(), "remove sender", at, true)
	keepBoxed := r.recordTell(r.spec.Party(), r.lead.Party(), "keep", at, true)
	r.recordTell(FromOutside(Human), r.lead.Party(), "outside", at, false)
	r.Roster(at.Add(time.Minute), r.lead, r.spec, r.dev)
	if old.Agent() != nil || len(old.box) != 0 || old.question != nil || keepLead.tell != nil || r.lead.Agent().current != keepLead {
		t.Fatal("roster pruning lost a retained turn or kept removed-member state")
	}
	if !slices.Equal(q.Waiting(), []Party{r.spec.Party()}) || !slices.Equal(q.candidates, []Party{r.spec.Party()}) ||
		len(r.lead.box) != 1 || r.lead.box[0] != keepBoxed.message || keepOutside.handoff.state != Awaiting || keepSpec.handoff.state != Awaiting {
		t.Fatal("roster pruning removed unrelated references")
	}
	requireWaits(t, r.Instance, "spec → lead")
	requireDisplay(t, r.Instance, "lead", "human", "")
	if r.DisplayTurn().Since != at {
		t.Fatal("retained display was reset")
	}
}

func TestRosterDoesNotDependOnAnAgentReading(t *testing.T) {
	for _, holder := range []string{"human", "lead", "worker"} {
		r := newRing()
		worker := r.Hire(r.lead, "worker", 1)
		r.tell(r.lead, worker, at)
		p := FromOutside(Human)
		if holder == "lead" {
			p = r.lead.Party()
		}
		if holder == "worker" {
			p = worker.Party()
		}
		if p.member == nil {
			r.stop(r.dev, 1, at, "")
			p = FromOutside(OutsideUnidentified)
		} else {
			r.recordTell(FromOutside(Human), p, "outside", at, false)
		}
		if r.Roster(at.Add(time.Minute), r.lead, r.spec, r.dev, worker) {
			t.Fatal("roster unexpectedly changed")
		}
		requireWaits(t, r.Instance, "lead → worker")
		if r.DisplayTurn().Holder != p || r.DisplayTurn().Since != at {
			t.Fatal("display changed without roster change")
		}
	}
}

func TestAwaitingDeduplicatesDisplayWithoutMergingHandoffs(t *testing.T) {
	r := newRing()
	first := r.tell(r.lead, r.dev, at).handoff
	second := r.tell(r.spec, r.dev, at).handoff
	third := r.tell(r.lead, r.dev, at).handoff
	requireWaits(t, r.Instance, "lead → dev", "spec → dev")
	if first == third || !slices.Equal(r.start(r.dev, at).handoffs, []*handoff{first, second, third}) {
		t.Fatal("display collapsed handoffs")
	}
}

func TestBoxRequiresKnownInputReadiness(t *testing.T) {
	r := newRing()
	r.recordTell(r.dev.Party(), r.spec.Party(), "retained", at, true)
	r.spec.Agent().ReadStatus(Unknown, at)
	if got := r.drainBox(r.spec, at); got != nil || len(r.spec.box) != 1 {
		t.Fatalf("unknown status drained the box: %+v", got)
	}
	r.spec.Agent().ReadStatus(Idle, at)
	if got := r.drainBox(r.spec, at); got == nil || len(got.messages) != 1 || len(r.spec.box) != 0 {
		t.Fatalf("ready status did not deliver: %+v", got)
	}
}

func TestFreshRunHasOutsideDisplayAndIndependentTurnState(t *testing.T) {
	r := newRing()
	if r.DisplayTurn().Holder.Label() != "human" {
		t.Fatal("fresh run must display human")
	}
	q := r.askDev()
	r.recordTell(r.dev.Party(), r.spec.Party(), "x", at, true)
	h := r.tell(r.lead, r.dev, at).handoff
	r.recordTell(FromOutside(Human), r.lead.Party(), "outside", at, false)
	if r.DisplayTurn().Holder != r.lead.Party() || r.spec.box[0].text != "x" || h.From() != r.lead.Party() ||
		r.dev.question != q || q.turn.reply != "結果" || q.turn.end.Stop.Seq != 3 {
		t.Fatal("run misplaced its domain values")
	}
	restarted := newRing()
	if restarted.DisplayTurn().Holder.Label() != "human" || restarted.dev.question != nil || len(restarted.spec.box) != 0 {
		t.Fatal("fresh run inherited old state")
	}
	requireWaits(t, restarted.Instance)
}

func TestOutsideDisplayExistsForAnInitializedRun(t *testing.T) {
	var missing *Instance
	fresh := &Instance{}
	if missing != nil || fresh.DisplayTurn().Holder.Label() != "human" {
		t.Fatal("a missing run is different from a fresh run held by the outside")
	}
}
