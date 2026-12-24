package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// PaneReading is readiness and stop evidence from one registered invocation.
type PaneReading struct {
	Agent       staffing.AgentRef
	Readiness   Readiness
	Sequence    int
	ReportedAt  time.Time
	ReportsDone bool
}

// PaneReadings supplies the independent status and turn-done readings for one
// watcher iteration. Reply is called only if a stop needs fallback evidence.
type PaneReadings struct {
	Before, Now []PaneReading
	Signals     []staffing.AcceptedTurnDone
	At          time.Time
	Reply       func(staffing.AgentRef, StopKind) string
}

// PaneEffect exposes the domain decisions produced in one reading.
type PaneEffect struct {
	Agent        staffing.AgentRef
	OutsideStart bool
	Dropped      bool
	Source       string
	WrittenAt    time.Time
	Completion   *TurnResult
	Delivery     BoxDelivery
}

// ReadPanes applies one watcher iteration in hook, stop, start, and delivery order.
func (t *Team) ReadPanes(input PaneReadings) []PaneEffect {
	before := make(map[staffing.AgentRef]PaneReading, len(input.Before))
	now := make(map[staffing.AgentRef]PaneReading, len(input.Now))
	for _, reading := range input.Before {
		before[reading.Agent] = reading
	}
	for _, reading := range input.Now {
		now[reading.Agent] = reading
		if a := t.agent(reading.Agent); a != nil && !a.exited {
			if reading.Readiness == Working {
				if previous, seen := before[reading.Agent]; seen && previous.Readiness.acceptsBox() && a.current != nil {
					a.current.seenStopped = true
				}
				// Keep a pending stop until the start/turn-done order is resolved.
				a.readiness, a.stoppedAt = Working, time.Time{}
			} else {
				a.ReadStatus(reading.Readiness, input.At)
			}
		}
	}
	effects := t.readHooks(input, now)
	appendCompletion := func(ref staffing.AgentRef, result *turnResult) {
		if result != nil {
			effects = append(effects, PaneEffect{Agent: ref, Completion: result.view()})
		}
	}
	t.readStops(input, before, appendCompletion)
	for _, reading := range input.Now {
		a := t.agent(reading.Agent)
		if a == nil {
			continue
		}
		previous, seen := before[reading.Agent]
		provisionalInThisReading := a.current != nil && a.current.start == NextTurnInference && a.legacyStartFromHook.Equal(input.At)
		if reading.Readiness == Working && (!seen || previous.Readiness != Working) && !provisionalInThisReading {
			if _, shown := t.workingStarted(a, input.At, !seen); shown {
				effects = append(effects, PaneEffect{Agent: reading.Agent, OutsideStart: true})
			}
		}
		appendCompletion(reading.Agent, t.startQueuedQuestion(a, input.At))
		appendCompletion(reading.Agent, t.settleHandoffs(a, input.At))
	}
	for _, reading := range input.Now {
		if a := t.agent(reading.Agent); a != nil {
			if batch := t.drainBox(a.member, input.At); batch != nil {
				effects = append(effects, PaneEffect{Agent: reading.Agent, Delivery: batch.view()})
			}
		}
	}
	return effects
}

func (t *Team) readHooks(input PaneReadings, now map[staffing.AgentRef]PaneReading) []PaneEffect {
	var effects []PaneEffect
	for _, signal := range input.Signals {
		ref := signal.Agent()
		reading, live := now[ref]
		var stop *ObservedStop
		if live {
			stop = reading.stop(input.At)
		}
		correlate := reading.ReportsDone
		result, dropped := t.turnDoneReading(signal, stop, correlate, input.At)
		if dropped {
			effects = append(effects, PaneEffect{Agent: ref, Dropped: true, Source: signal.Signal().Source})
		} else {
			if result != nil && result.Turn != nil && live &&
				result.Turn == result.Turn.agent.last && result.Turn.end.ObservedSequence == nil {
				seq := reading.Sequence
				result.Turn.end.ObservedSequence = &seq
			}
			if result != nil {
				effects = append(effects, PaneEffect{Agent: ref, Source: signal.Signal().Source, WrittenAt: signal.Signal().At, Completion: result.view()})
			}
		}
	}
	return effects
}

func (t *Team) readStops(input PaneReadings, before map[staffing.AgentRef]PaneReading, appendCompletion func(staffing.AgentRef, *turnResult)) {
	for _, reading := range input.Now {
		a := t.agent(reading.Agent)
		if a == nil {
			continue
		}
		previous, seen := before[reading.Agent]
		stop := reading.stop(input.At)
		if seen && stop != nil && a.sawStopTransition(previous, reading) {
			t.observeStop(a, *stop)
		}
		if a.stop != nil {
			if stop == nil {
				// A new working transition clears the stop and its provisional
				// turn together, in workingStarted.
				if reading.Readiness != Working {
					a.stop = nil
				}
			} else {
				appendCompletion(reading.Agent, t.checkStopReading(a, *stop, input.At, input.reply(reading.Agent, stop.Kind)))
			}
		}
	}
}

func (r PaneReading) stop(at time.Time) *ObservedStop {
	if r.ReportsDone && r.Readiness == Done && !r.ReportedAt.IsZero() {
		return &ObservedStop{Kind: ReportedDone, Seq: r.Sequence, ReportedAt: r.ReportedAt, SeenAt: at}
	}
	return nil
}

func (a *Agent) sawStopTransition(before, now PaneReading) bool {
	if !now.ReportedAt.After(before.ReportedAt) {
		return false
	}
	return before.Readiness == Working || before.Readiness == WaitingForPermission &&
		!a.lastStart.IsZero() && now.ReportedAt.After(a.lastStart)
}

func (input PaneReadings) reply(agent staffing.AgentRef, kind StopKind) func() string {
	return func() string {
		if input.Reply == nil {
			return ""
		}
		return input.Reply(agent, kind)
	}
}

// AgentReadingState projects the evidence needed by readers of the older
// watcher state. It does not infer a turn or associate a new notice.
type AgentReadingState struct {
	Current      Turn
	Last         Turn
	PendingStop  *ObservedStop
	AwaitingFold bool
}

// ReadingState exposes the work and stop evidence without changing it.
func (a *Agent) ReadingState() AgentReadingState {
	state := AgentReadingState{Current: a.current.view(), Last: a.last.view(), PendingStop: copyStop(a.stop)}
	if a.last != nil {
		for _, handoff := range a.member.team.handoffs {
			if a.member.question == nil && a.last.tell == nil && handoff.state == Awaiting &&
				handoff.turn == nil && foldedTellInference(handoff, a.last) {
				state.AwaitingFold = true
				break
			}
		}
	}
	return state
}
