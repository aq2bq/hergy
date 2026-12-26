package recovery

import (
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
	o := Observation{Agent: testAgent("old"), Presence: Live, On: Resting, PID: 42, LastInput: start.Add(-QuietTerminal)}
	launch := o.Agent.Member.Launch
	var r Record
	r.Step(launch, "old", start, []Observation{o})
	r.Step(launch, "new", start, []Observation{o})
	offer := r.Step(launch, "new", start.Add(RestingGrace), []Observation{o})
	if offer == nil {
		t.Fatal("resting member did not qualify")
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
}

func TestRecoveryResetsTheUnreadableProcessWhenInvocationChanges(t *testing.T) {
	start := time.Unix(1000, 0).UTC()
	reading := LiveReading{Reason: WaitingReason(NoObservation), PID: 42, UnclearSince: start}
	unclear := LiveReading{Reason: WaitingReason(CannotTellIdle), PID: 42, UnclearSince: start}
	for _, state := range []PhaseState{
		CheckingPhase{Since: start.Add(ReportGrace), Unreadable: reading},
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
		if got.Agent != next || got.Kind() != state.kind() {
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
