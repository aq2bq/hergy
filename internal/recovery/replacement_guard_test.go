package recovery

import (
	"testing"
	"time"
)

func TestWatcherWaitsForTwoQuietShellObservations(t *testing.T) {
	start := time.Unix(1000, 0)
	agent := testAgent("original")
	observed := []Observation{{Agent: agent, Presence: Shell}}
	pane := PaneObservation{Pane: agent.Pane, Presence: Shell, PID: 11, Screen: "shell prompt",
		LastInput: start.Add(-time.Minute)}
	var record Record
	record.Step(agent.Member.Launch, "before", start, observed)
	record.Step(agent.Member.Launch, "after", start, observed)

	first := start.Add(ShellGrace)
	later := first.Add(9 * time.Second)
	for _, now := range []time.Time{first, later} {
		offer := record.Step(agent.Member.Launch, "after", now, observed)
		if offer == nil || record.MayClaim(offer, pane, now) {
			t.Fatalf("shell could be claimed after %v, offer = %+v", now.Sub(first), offer)
		}
	}
	pane.LastInput = later
	pane.Screen = "new shell prompt"
	changed := record.Step(agent.Member.Launch, "after", later, observed)
	if changed == nil || record.MayClaim(changed, pane, later) {
		t.Fatalf("a changed shell was immediately claimable: %+v", changed)
	}
	beforeQuiet := later.Add(10*time.Second - time.Nanosecond)
	offer := record.Step(agent.Member.Launch, "after", beforeQuiet, observed)
	if offer == nil || record.MayClaim(offer, pane, beforeQuiet) {
		t.Fatal("a shell with recent input was claimable")
	}
	quiet := later.Add(10 * time.Second)
	offer = record.Step(agent.Member.Launch, "after", quiet, observed)
	if !record.MayClaim(offer, pane, quiet) {
		t.Fatal("a fresh quiet shell interval did not qualify")
	}
}

func TestWatcherChecksDetailedLiveObservationBeforeClaiming(t *testing.T) {
	start := time.Unix(1000, 0)
	agent := testAgent("original")
	pane := PaneObservation{Pane: agent.Pane, Presence: Live, State: Resting, PID: 11,
		LastInput: start.Add(-QuietTerminal), Started: start.Add(-time.Hour)}
	observed := []Observation{{Agent: agent, Presence: Live, On: Resting, PID: pane.PID,
		LastInput: pane.LastInput, Started: pane.Started}}
	var record Record
	record.Step(agent.Member.Launch, "before", start, observed)
	record.Step(agent.Member.Launch, "after", start, observed)
	now := start.Add(RestingGrace)

	for _, reason := range []Reason{Draft, Turn, Question, Background} {
		fresh := pane
		fresh.State = reason
		offer := record.Step(agent.Member.Launch, "after", now, observed)
		if offer == nil || record.MayClaim(offer, fresh, now) {
			t.Errorf("live pane with %s was claimable", reason)
		}
	}
	for _, fresh := range []PaneObservation{
		{Pane: pane.Pane, Presence: Unavailable},
		{Pane: pane.Pane, Presence: Live, State: Resting, PID: pane.PID, LastInput: now, Started: pane.Started},
		{Pane: pane.Pane, Presence: Live, State: Resting, PID: pane.PID + 1, LastInput: pane.LastInput, Started: pane.Started},
		{Pane: pane.Pane, Presence: Live, State: Resting, PID: pane.PID, LastInput: pane.LastInput, Started: pane.Started.Add(time.Second)},
	} {
		offer := record.Step(agent.Member.Launch, "after", now, observed)
		if offer == nil || record.MayClaim(offer, fresh, now) {
			t.Errorf("unexpected claim for fresh pane %+v", fresh)
		}
	}
	offer := record.Step(agent.Member.Launch, "after", now, observed)
	if !record.MayClaim(offer, pane, now) {
		t.Fatal("unchanged resting process with a quiet terminal did not qualify")
	}
}
