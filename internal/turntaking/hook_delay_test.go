package turntaking

import (
	"testing"
	"time"
)

func TestHookCorrectsAnInferredEnd(t *testing.T) {
	for _, tc := range []struct {
		name    string
		written time.Duration
		next    bool
	}{
		{"written before expiry", 6 * time.Second, false},
		{"written after expiry", 20 * time.Second, false},
		{"reader sees next turn first", 6 * time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRing()
			h := r.tell(r.lead, r.dev, at).handoff
			old := r.start(r.dev, at.Add(time.Second))
			agent := r.dev.Agent()
			agent.ReadStatus(Idle, at.Add(6*time.Second))
			r.settleHandoffs(agent, at.Add(17*time.Second))
			if (old.end == nil || old.end.Route != UnseenEndInference) || h.state != ReturnedToOutside {
				t.Fatal("precondition: grace did not close the old turn")
			}
			var next *turn
			if tc.next {
				r.tell(r.spec, r.dev, at.Add(18*time.Second))
				next = r.start(r.dev, at.Add(19*time.Second))
			}
			got, dropped := r.finishTurnDoneRead(agent, at.Add(tc.written), "hook", "response", nil, false, at.Add(21*time.Second))
			if dropped || got == nil || got.Turn != old || old.end.Route != TurnDone || old.reply != "response" ||
				h.state != Asked || agent.current != next {
				t.Fatalf("hook did not correct the old turn: %+v, handoff=%v, current=%v", got, h.state, agent.current)
			}
			if tc.next {
				if len(r.dev.waitingQuestions) != 1 || r.dev.question != nil {
					t.Fatal("late question should wait for the current turn")
				}
			} else {
				_, asked := requireResult[askedOutcome](t, got)
				if r.dev.question != asked.Question {
					t.Fatal("the corrected response should be asked now")
				}
			}
		})
	}
}

func TestHookThenIdleDiscardsProvisionalTurn(t *testing.T) {
	r := newRing()
	a := r.dev.Agent()
	r.start(r.dev, at)
	r.turnDone(a, at.Add(time.Second), "hook", "response", nil, false)
	if a.current == nil || a.current.start != NextTurnInference {
		t.Fatal("precondition: hook did not leave a provisional turn")
	}
	r.ReadPanes(PaneReadings{Before: []PaneReading{{Agent: a.Ref(), Readiness: Working}},
		Now: []PaneReading{{Agent: a.Ref(), Readiness: Idle}}, At: at.Add(2 * time.Second)})
	if a.current != nil || !a.lastStart.Equal(at) {
		t.Fatalf("idle retained a provisional turn or its start: %v %v", a.current, a.lastStart)
	}
}

func TestAcceptedHookFromAReplacedInvocationKeepsOutsideReply(t *testing.T) {
	r := newRing()
	member := r.dev
	a := member.Agent()
	notice := acceptedHook(t, a, at, "last reply")
	ref := a.Ref()
	ref.ID += "-replaced"
	next := r.placeAgent(member, ref)
	got, dropped := readHook(r.Instance, notice, false)
	requireOutcome[ReturnedToOutsideOutcome](t, got)
	if dropped || len(got.Text) != 1 || got.Text[0] != notice.Signal().Text ||
		next.current != nil {
		t.Fatalf("unmatched accepted hook did not retain the reply outside: %+v", got)
	}
}

func TestWorkingAfterPermissionWaitContinuesSameTurn(t *testing.T) {
	r := newRing()
	h := r.tell(r.lead, r.dev, at).handoff
	agent := r.dev.Agent()
	first := r.start(r.dev, at.Add(time.Second))
	r.ReadPanes(PaneReadings{Before: []PaneReading{{Agent: agent.Ref(), Readiness: Working}},
		Now: []PaneReading{{Agent: agent.Ref(), Readiness: WaitingForPermission}}, At: at.Add(2 * time.Second)})
	r.ReadPanes(PaneReadings{Before: []PaneReading{{Agent: agent.Ref(), Readiness: WaitingForPermission}},
		Now: []PaneReading{{Agent: agent.Ref(), Readiness: Working}}, At: at.Add(3 * time.Second)})
	if agent.current != first || h.turn != first || first.end != nil {
		t.Fatal("permission recovery split one turn")
	}
}
