package turntaking

import (
	"slices"
	"testing"
	"time"
)

func TestTurnDoneClosesOnceBeforeObservedStop(t *testing.T) {
	r := newRing()
	r.tell(r.spec, r.dev, at.Add(-time.Minute))
	turn := r.start(r.dev, at.Add(-time.Second))
	result, dropped := r.turnDone(r.dev.Agent(), at, "claude", "d6465cd を積んだ。", nil, true)
	_, got := requireResult[askedOutcome](t, result)
	if dropped || got.Question.turn != turn || turn.reply != "d6465cd を積んだ。" || turn.end.Route != TurnDone ||
		turn.end.Source != "claude" || turn.end.Stop != nil {
		t.Fatalf("turn-done = %+v", got)
	}
	r.dev.Agent().ReadStatus(Done, at)
	stop := ObservedStop{Seq: 3, SeenAt: at.Add(time.Second)}
	r.observeStop(r.dev.Agent(), stop)
	if again := r.checkStop(r.dev.Agent(), stop, stop.SeenAt.Add(SignalGrace), "x"); again != nil {
		t.Fatalf("the stop completed twice: %+v", again)
	}
	if turn.end.Stop != nil || r.dev.Agent().stop != nil || r.dev.Agent().legacyHanded.Seq != 3 ||
		!r.dev.Agent().legacySignalAt.IsZero() {
		t.Fatalf("stop changed a hook completion or left an unmatched signal: %+v", turn.end)
	}
}

func TestAnswerTurnDoesNotDisplayAnOutsideStart(t *testing.T) {
	for _, tc := range []struct {
		name           string
		now            Readiness
		hookOnly, tell bool
	}{
		{"idle to working", Working, false, false},
		{"idle to working with hooks only", Working, true, false},
		{"still working", Working, false, false},
		{"still idle", Idle, false, false},
		{"also told to lead", Working, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRing()
			r.tell(r.spec, r.lead, at.Add(-time.Minute))
			r.start(r.lead, at.Add(-time.Minute))
			r.turnDone(r.lead.Agent(), at.Add(-time.Second), "claude", "result", nil, false)
			if tc.name == "still working" || tc.now == Working {
				turn, show := r.workingStarted(r.lead.Agent(), at, false)
				if show || turn.answering != r.lead.question {
					t.Fatal("outside start shown for answer")
				}
			}
			if tc.now == Idle {
				r.lead.Agent().ReadStatus(Idle, at)
			}
			if tc.tell {
				r.tell(r.spec, r.lead, at)
			}
			got, dropped := r.turnDone(r.lead.Agent(), at, "claude", "nobody", nil, !tc.hookOnly)
			_, outside := requireResult[returnedToOutsideOutcome](t, got)
			if dropped || outside.Why != Nobody || got.Turn.end.Route != TurnDone || got.Turn.end.Source != "claude" ||
				r.lead.question != nil {
				t.Fatalf("answer = %+v", got)
			}
			requireDisplay(t, r.Instance, "human", "lead", Nobody)
			if tc.tell {
				requireWaits(t, r.Instance, "spec → lead")
			}
		})
	}
}

func TestReportedStopWaitsForTurnDoneBeforeFallback(t *testing.T) {
	for _, getsSignal := range []bool{true, false} {
		r := newRing()
		r.tell(r.spec, r.dev, at.Add(-time.Minute))
		r.start(r.dev, at.Add(-time.Second))
		a := r.dev.Agent()
		a.ReadStatus(Done, at)
		stop := ObservedStop{Seq: 3, SeenAt: at}
		r.observeStop(a, stop)
		if a.stop == nil || a.stop.Seq != 3 {
			t.Fatal("reported stop did not wait")
		}
		var got *turnResult
		if getsSignal {
			got, _ = r.turnDone(a, at.Add(2*time.Second), "opencode", "合図から", &stop, true)
			_, asked := requireResult[askedOutcome](t, got)
			if asked.Question.turn.reply != "合図から" || got.Turn.end.Route != TurnDone {
				t.Fatal("turn-done did not take precedence")
			}
		} else {
			if early := r.checkStop(a, stop, at.Add(SignalGrace-time.Second), "ペインから"); early != nil {
				t.Fatal("fallback ran before grace")
			}
			got = r.checkStop(a, stop, at.Add(SignalGrace), "ペインから")
			_, asked := requireResult[askedOutcome](t, got)
			if asked.Question.turn.reply != "ペインから" || got.Turn.end.Route != LateStopInference {
				t.Fatal("fallback did not use pane text")
			}
		}
		if a.stop != nil || got.Turn.end.Stop.Seq != 3 || r.checkStop(a, stop, at.Add(time.Minute), "") != nil {
			t.Fatal("completion was not consumed exactly once")
		}
	}
}

func TestNewWorkingTransitionAbandonsThePendingStop(t *testing.T) {
	r := newRing()
	before := r.start(r.dev, at.Add(-time.Second))
	a := r.dev.Agent()
	a.ReadStatus(Done, at)
	r.observeStop(a, ObservedStop{Seq: 3, SeenAt: at})
	next, show := r.workingStarted(a, at.Add(time.Second), false)
	if !show || next == before || a.stop != nil {
		t.Fatalf("move on retained the pending stop: %+v", a.stop)
	}
}

func TestWorkingAfterTurnDoneCanOpenTheNextTurn(t *testing.T) {
	r := newRing()
	r.start(r.lead, at)
	h := r.tell(r.dev, r.lead, at.Add(30*time.Second)).handoff
	a := r.lead.Agent()
	got, _ := r.turnDone(a, at.Add(time.Minute), "claude", "起動しました", nil, true)
	requireResult[restedOutcome](t, got)
	if next := a.current; next == nil || next.start != NextTurnInference || h.turn != next {
		t.Fatal("handoff missed the inferred next turn")
	}
	got, _ = r.turnDone(a, at.Add(2*time.Minute), "claude", "dev への答え", nil, true)
	_, asked := requireResult[askedOutcome](t, got)
	if asked.Question.turn.agent.member != r.lead || !slices.Equal(asked.Waiting, []Party{r.dev.Party()}) {
		t.Fatalf("result = %+v", got)
	}
}

func TestIdleWithoutStopEvidenceStillAcceptsDistinctTurnDone(t *testing.T) {
	r := newRing()
	r.tell(r.spec, r.dev, at.Add(-time.Minute))
	turn := r.start(r.dev, at.Add(-time.Second))
	a := r.dev.Agent()
	a.ReadStatus(Idle, at)
	if a.current != turn || a.stop != nil || turn.end != nil {
		t.Fatal("idle alone closed the hook-only turn")
	}
	for i := 1; i <= 2; i++ {
		got, dropped := r.turnDone(a, at.Add(time.Duration(i)*time.Second), "opencode", "spec", nil, false)
		if dropped || got == nil || got.Turn.end.Route != TurnDone {
			t.Fatalf("hook %d lost: %+v", i, got)
		}
	}
}

func TestReportedDoneWaitsForTurnDoneAndHoldsBox(t *testing.T) {
	r := newRing()
	r.tell(r.lead, r.dev, at.Add(-time.Minute))
	r.start(r.dev, at.Add(-time.Second))
	a := r.dev.Agent()
	a.ReadStatus(WaitingForPermission, at)
	boxed := r.recordTell(r.spec.Party(), r.dev.Party(), "queued", at, true)
	a.ReadStatus(Done, at)
	stop := ObservedStop{Kind: ReportedDone, ReportedAt: at, SeenAt: at}
	r.observeStop(a, stop)
	if a.stop == nil || r.drainBox(r.dev, at) != nil {
		t.Fatal("a reported stop waiting for turn-done let the box overtake")
	}
	got, asked := requireResult[askedOutcome](t, r.checkStop(a, stop, at.Add(SignalGrace), "reported reply"))
	if asked.Question.turn.reply != "reported reply" || len(r.dev.box) != 1 || r.dev.box[0] != boxed.message {
		t.Fatal("reported reply or queued tell lost")
	}
	result, dropped := r.turnDone(a, at, "agy", "hook reply", &stop, true)
	_, updated := requireResult[questionUpdatedOutcome](t, result)
	if dropped || updated.Question != asked.Question || got.Turn.end.Route != TurnDone || got.Turn.reply != "hook reply" {
		t.Fatal("late turn-done did not replace the agy fallback without asking again")
	}
}
