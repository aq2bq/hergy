package recovery

import (
	"testing"
	"time"
)

func TestRecoveryClaimSurvivesLearningTheProcessStartDuringRest(t *testing.T) {
	now := time.Unix(1000, 0).UTC()
	o := Observation{Agent: testAgent("old"), Presence: Live, On: Resting, PID: 42, LastInput: now.Add(-QuietTerminal)}
	var record Record
	record.Step(o.Agent.Member.Launch, "old", now, []Observation{o})
	record.Step(o.Agent.Member.Launch, "new", now, []Observation{o})
	now = now.Add(RestingGrace)
	offer := record.Step(o.Agent.Member.Launch, "new", now, []Observation{o})
	if offer == nil {
		t.Fatal("resting member did not qualify")
	}
	o.Started = now.Add(-time.Hour)
	record.Step(o.Agent.Member.Launch, "new", now, []Observation{o})
	if got := record.Members[o.Member()].State.(WaitingPhase).Rest.ProcessStarted; !got.Equal(o.Started) {
		t.Fatalf("stored process start = %v, want %v", got, o.Started)
	}
	if !record.Begin(*offer, now) {
		t.Fatal("learning the same process's start invalidated the claim")
	}
}

func TestRecoveryKeepsAnUnreadableSampleWhenResumingChecking(t *testing.T) {
	now := time.Unix(1000, 0).UTC()
	o := Observation{Agent: testAgent("old"), Presence: Live, On: NoObservation, PID: 42}
	record := Record{Generation: o.Agent.Member.Launch, Instance: "server",
		Members: map[string]Phase{o.Member(): {State: RestartingPhase{}, Agent: o.Agent, Attempts: Attempts{Try: 3}}}}
	record.Retry(o.Member(), now)
	record.Step(o.Agent.Member.Launch, "server", now, []Observation{o})
	record.Step(o.Agent.Member.Launch, "server", now.Add(ReportGrace), []Observation{o})
	if got := record.Members[o.Member()]; !isRecoveryPhase[NeedsPersonPhase](got) || got.Reason() != NoObservation {
		t.Fatalf("unreadable pane did not reach NeedsPerson: %+v", got)
	}

	o.On = NoClassifier
	record.Step(o.Agent.Member.Launch, "server", now.Add(ReportGrace+time.Second), []Observation{o})
	if got := record.Members[o.Member()]; !isRecoveryPhase[CheckingPhase](got) || got.Reason() != NoObservation || got.State.(CheckingPhase).Unreadable.PID != o.PID || !got.State.(CheckingPhase).Unreadable.UnclearSince.Equal(now) {
		t.Fatalf("checking lost the unreadable sample: %+v", got)
	}

	o.On = NoObservation
	record.Step(o.Agent.Member.Launch, "server", now.Add(ReportGrace+2*time.Second), []Observation{o})
	if got := record.Members[o.Member()]; !isRecoveryPhase[NeedsPersonPhase](got) || got.Reason() != NoObservation {
		t.Fatalf("repeated unreadable sample started a new grace period: %+v", got)
	}
}
