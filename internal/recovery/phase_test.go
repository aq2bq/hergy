package recovery

import (
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestReturnWithoutAnEpochUsesThePreviousPhaseTime(t *testing.T) {
	start := time.Unix(1000, 0).UTC()
	for _, tc := range []struct {
		name  string
		state PhaseState
	}{
		{"checking", CheckingPhase{Since: start}},
		{"restart claim", RestartingPhase{Since: start}},
		{"unreadable pane", NeedsPersonPhase{Cause: ObservationUnavailable{
			Since: start, Reading: LiveReading{Reason: WaitingReason(NoObservation)},
		}}},
		{"conversation before claim", NeedsPersonPhase{Cause: ConversationUnavailable{
			Reason: NeedsPersonReason(NoConversation), ObservedSince: start,
		}}},
		{"conversation after claim", NeedsPersonPhase{Cause: ConversationUnavailable{
			Reason: NeedsPersonReason(MissingConversation), Claim: &FailedClaim{Previous: "old", At: start},
		}}},
		{"attempts exhausted", NeedsPersonPhase{Cause: AttemptsExhaustedCause{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const member = "worker"
			previous := Record{Members: map[string]Phase{member: {State: tc.state}}}
			current := Record{Members: map[string]Phase{member: {State: SettledPhase{}}}}
			now := start.Add(time.Second)
			want := time.Second
			if tc.name == "attempts exhausted" {
				want = now.Sub(time.Time{})
			}
			got := current.Changes(previous, now, nil, nil)
			if len(got) != 1 || !got[0].Back || got[0].Elapsed != want {
				t.Fatalf("return after %s = %+v, want elapsed %v", tc.name, got, want)
			}
		})
	}
}

func TestRecoveryKeepsTheObservationTimeWhenTheConversationFailsBeforeClaim(t *testing.T) {
	start := time.Unix(1000, 0).UTC()
	for _, tc := range []struct {
		name     string
		presence Presence
		grace    time.Duration
	}{
		{"checking shell", Shell, ShellGrace},
		{"waiting for live rest", Live, RestingGrace},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := Observation{Agent: testAgent("old"), Presence: tc.presence, On: Resting, PID: 42, LastInput: start.Add(-QuietTerminal)}
			launch := o.Agent.Member.Launch
			var r Record
			r.Step(launch, "old", start, []Observation{o})
			r.Step(launch, "new", start, []Observation{o})
			offer := r.Step(launch, "new", start.Add(tc.grace), []Observation{o})
			if offer == nil {
				t.Fatal("member did not qualify for an offer")
			}
			if r.PrepareConversation(*offer, false, staffing.ConversationCheck{}, nil) {
				t.Fatal("the member without a resumable conversation continued")
			}
			got := r.Members[o.Member()]
			state, ok := got.State.(NeedsPersonPhase)
			if !ok {
				t.Fatalf("conversation failure left phase %+v", got)
			}
			cause, ok := state.Cause.(ConversationUnavailable)
			if !ok || cause.Claim != nil || !cause.ObservedSince.Equal(start) || got.Try != 0 {
				t.Fatalf("failure before claim left %+v", got)
			}
		})
	}
}

func TestRecoveryResetsObservedProcessWhenInvocationChanges(t *testing.T) {
	start := time.Unix(1000, 0).UTC()
	reading := LiveReading{Reason: WaitingReason(NoObservation), PID: 42, UnclearSince: start}
	unclear := LiveReading{Reason: WaitingReason(CannotTellIdle), PID: 42, UnclearSince: start}
	for _, state := range []PhaseState{
		CheckingPhase{Since: start.Add(ReportGrace), Unreadable: reading},
		WaitingPhase{Since: start, LiveReading: LiveReading{Reason: WaitingReason(Resting), PID: 42}, Rest: &RestInterval{Since: start}},
		NeedsPersonPhase{Cause: ObservationUnavailable{Since: start, Reading: unclear}},
		NeedsPersonPhase{Cause: ConversationUnavailable{Reason: NeedsPersonReason(NoConversation), ObservedSince: start}},
	} {
		old := testAgent("old")
		next := old
		next.ID, next.Pane = "next", "new-pane"
		record := Record{Generation: old.Member.Launch, Instance: "server",
			Members: map[string]Phase{old.Member.Name: {Agent: old, State: state}}}
		record.Step(old.Member.Launch, "server", start, []Observation{{Agent: next, Presence: Live}})
		got := record.Members[old.Member.Name]
		if got.Agent != next || reflect.TypeOf(got.State) != reflect.TypeOf(state) {
			t.Fatalf("registration change lost the status: %+v", got)
		}
		switch s := got.State.(type) {
		case CheckingPhase:
			if s.Unreadable.PID != 0 || !s.Unreadable.UnclearSince.Equal(start) {
				t.Fatalf("checking kept evidence for a different process: %+v", got)
			}
		case NeedsPersonPhase:
			if cause, ok := s.Cause.(ObservationUnavailable); ok && (cause.Reading.PID != 0 || !cause.Reading.UnclearSince.Equal(start)) {
				t.Fatalf("unreadable pane kept evidence for a different process: %+v", got)
			}
		case WaitingPhase:
			if s.PID != 0 || s.Rest != nil {
				t.Fatalf("waiting kept rest evidence for a different process: %+v", got)
			}
		case SettledPhase, EndedPhase, RestartingPhase, UnknownPhase:
			t.Fatalf("unexpected phase after changing invocations: %+v", got)
		}
	}
}

func TestSnapshotDetachesRestAndFailedClaim(t *testing.T) {
	start := time.Unix(1000, 0).UTC()
	rest := &RestInterval{Since: start}
	claim := &FailedClaim{Previous: "original", At: start}
	record := Record{Members: map[string]Phase{
		"resting": {State: WaitingPhase{Rest: rest}},
		"help":    {State: NeedsPersonPhase{Cause: ConversationUnavailable{Reason: NeedsPersonReason(MissingConversation), Claim: claim}}},
	}}
	snapshot := record.Snapshot()
	snapshot.Members["resting"].State.(WaitingPhase).Rest.Since = time.Time{}
	snapshot.Members["help"].State.(NeedsPersonPhase).Cause.(ConversationUnavailable).Claim.Previous = "other"
	if !rest.Since.Equal(start) || claim.Previous != "original" {
		t.Fatalf("editing a snapshot changed the live evidence: %+v, %+v", rest, claim)
	}
}

func TestLegacyRecoveryFollowsTheInvocationRecordedInItsClaim(t *testing.T) {
	epoch := time.Unix(1000, 0).UTC()
	const previous = "original"
	for _, state := range []PhaseState{
		RestartingPhase{Previous: previous, Since: epoch},
		NeedsPersonPhase{Cause: ConversationUnavailable{Reason: NeedsPersonReason(MissingConversation),
			Claim: &FailedClaim{Previous: previous, At: epoch}}},
	} {
		t.Run(reflect.TypeOf(state).Name(), func(t *testing.T) {
			for _, tc := range []struct {
				name  string
				id    staffing.InvocationID
				hired time.Time
				keep  bool
			}{
				{"same invocation", previous, epoch.Add(time.Second), true},
				{"another invocation", "other", epoch.Add(time.Second), false},
				{"already hired at server change", "other", epoch, true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					agent := testAgent(string(tc.id))
					agent.Member.Hire = staffing.HireRef{Name: agent.Member.Name, At: tc.hired}
					r := Record{Generation: agent.Member.Launch, Instance: "server", Since: epoch,
						Members: map[string]Phase{agent.Member.Name: {State: state, Attempts: Attempts{Try: 1}}}}
					r.Step(r.Generation, r.Instance, epoch.Add(2*time.Second), []Observation{{Agent: agent, Presence: Shell}})
					got := r.Members[agent.Member.Name]
					if tc.keep {
						if reflect.TypeOf(got.State) != reflect.TypeOf(state) || got.Try != 1 {
							t.Fatalf("legacy claim was discarded: %+v", got)
						}
					} else if !isRecoveryPhase[SettledPhase](got) || got.Try != 0 {
						t.Fatalf("another invocation inherited a legacy claim: %+v", got)
					}
				})
			}
		})
	}
}

func TestRecoveryStatusAndReviewBeforeTheFirstMemberObservation(t *testing.T) {
	agent := testAgent("first")
	r := Record{Generation: agent.Member.Launch, Instance: "old"}
	o := Observation{Agent: agent, Presence: Live}
	if phase, shown := r.StatusFor(agent.Member.Name, NoReport); shown || !isRecoveryPhase[SettledPhase](phase) {
		t.Fatalf("missing recovery row showed a phase: %+v, %t", phase, shown)
	}
	if next := r.NextReview([]Observation{o}, time.Unix(1000, 0)); !next.IsZero() {
		t.Fatalf("scheduled a deadline before observing the member: %v", next)
	}
	if got := r.RecipientDisposition(r.Instance, agent, nil); got.Valid() {
		t.Fatalf("decided a recipient's recovery before observing it: %+v", got)
	}
	if got := r.RecipientDisposition("new", agent, nil); !got.ReplacementPending() {
		t.Fatalf("stopped waiting for an unobserved agent after a server change: %+v", got)
	}
}

func TestRecoveryKeepsFuturePhaseAndReasonUntilReady(t *testing.T) {
	const reason = "future-reason"
	for _, state := range []PhaseState{
		UnknownPhase{Name: "future-phase", Reason: reason},
		NeedsPersonPhase{Cause: UnknownCause{Reason: reason}},
	} {
		agent := testAgent("current")
		r := Record{Generation: agent.Member.Launch, Instance: "server",
			Members: map[string]Phase{agent.Member.Name: {Agent: agent, State: state}}}
		now := time.Unix(1000, 0)
		o := Observation{Agent: agent, Presence: Live, On: Resting}
		r.Step(r.Generation, r.Instance, now, []Observation{o})
		phase := r.Members[agent.Member.Name]
		if !reflect.DeepEqual(phase.State, state) || phase.Reason() != reason {
			t.Fatalf("future state changed without a ready report: %+v", phase)
		}
		o.Report = ReadyReport
		r.Step(r.Generation, r.Instance, now, []Observation{o})
		if got := r.Members[agent.Member.Name]; !isRecoveryPhase[SettledPhase](got) {
			t.Fatalf("ready report did not settle a future state: %+v", got)
		}
	}
}

func TestRecoveryChangesUseThePresenceOfAMemberNeedingHelp(t *testing.T) {
	agent := testAgent("current")
	phase := Phase{Agent: agent, State: NeedsPersonPhase{
		Cause: ConversationUnavailable{Reason: NeedsPersonReason(MissingConversation)},
	}}
	record := Record{Generation: agent.Member.Launch, Instance: "server",
		Members: map[string]Phase{agent.Member.Name: phase}}
	changes := record.Changes(record, time.Unix(1000, 0), map[staffing.AgentRef]Presence{agent: Live},
		map[staffing.AgentRef]Presence{agent: Exited})
	if len(changes) != 1 || !changes[0].PreviousDisposition.WaitingForPerson() || !changes[0].CurrentDisposition.ReplacementRuledOut() {
		t.Fatalf("recovery changes lost the before and after presence: %+v", changes)
	}
}
