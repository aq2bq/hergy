package recovery

import (
	"errors"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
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

	for _, reason := range []Reason{UnsentText, TurnRunning, Question, BackgroundTask} {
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

func TestReplacementApprovalRequiresEligiblePaneEvidence(t *testing.T) {
	for _, tc := range []struct {
		name     string
		presence Presence
		state    Reason
		stable   time.Duration
		quiet    time.Duration
		want     bool
	}{
		{"exited", Exited, NoClassifier, 0, 0, true},
		{"unavailable", Unavailable, NoObservation, time.Minute, QuietTerminal, false},
		{"quiet shell", Shell, NoClassifier, 10 * time.Second, 10 * time.Second, true},
		{"shell still changing", Shell, NoClassifier, 9 * time.Second, time.Minute, false},
		{"shell with recent input", Shell, NoClassifier, time.Minute, time.Second, false},
		{"shell with a draft", Shell, UnsentText, time.Minute, time.Minute, false},
		{"shell with recent input and a draft", Shell, UnsentText, time.Minute, time.Second, false},
		{"silent resting agent", Live, Resting, RestingGrace, QuietTerminal, true},
		{"agent just started resting", Live, Resting, RestingGrace - time.Second, QuietTerminal, false},
		{"agent with recent input", Live, Resting, RestingGrace, time.Second, false},
		{"agent with a draft", Live, UnsentText, RestingGrace, QuietTerminal, false},
		{"agent working on a turn", Live, TurnRunning, RestingGrace, QuietTerminal, false},
		{"agent asking a question", Live, Question, RestingGrace, QuietTerminal, false},
		{"agent running a background task", Live, BackgroundTask, RestingGrace, QuietTerminal, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record, launch, claim, observed, now := recoveryApprovalFixture(t, Exited)
			agent, ok := launch.CurrentAgent(claim.Agent())
			if !ok {
				t.Fatal("missing original agent")
			}
			check := staffing.CheckConversation(agent.Conversation.Active(), staffing.ConversationStored)
			record.RecordRestart(claim.Member(), check.Ref())
			request, requestErr := launch.RequestReplacement(agent.Ref, "")
			if requestErr != nil {
				t.Fatal("Staffing refused the current agent")
			}

			observed.Presence, observed.State = tc.presence, tc.state
			if tc.presence == Shell || tc.presence == Live {
				observed.LastInput = now.Add(-tc.quiet)
			} else {
				observed.LastInput = time.Time{}
			}
			// Supply evidence directly, without the watcher's MayClaim path.
			claim.pane = replacementPane{
				observed: observed, observedAt: now,
				shell: shellCheck{pane: observed, since: now.Add(-tc.stable)},
				rest: RestingIntervalInference{PID: observed.PID, ProcessStarted: observed.Started,
					RestingSince: now.Add(-tc.stable)},
			}
			approval := record.ApproveReplacement(claim, agent, request, observed, check, agent.Conversation.Active())
			if approved := approval.request.Valid(); approved != tc.want {
				t.Fatalf("issued approval = %t, want %t", approved, tc.want)
			}
			wantConfirmation, wantStart := ErrPaneChanged, staffing.ErrRunChanged
			if tc.want {
				wantConfirmation, wantStart = nil, nil
			}
			if err := approval.ConfirmPane(observed, now); !errors.Is(err, wantConfirmation) {
				t.Fatalf("approved confirmation = %v, want %v", err, wantConfirmation)
			}
			if _, err := approval.Begin(launch, "replacement", agent.Kind); !errors.Is(err, wantStart) {
				t.Fatalf("starting the approved replacement = %v, want %v", err, wantStart)
			}
			if !tc.want {
				// Confirmation must reject the observation even if another
				// Recovery path put the unchecked evidence in an approval.
				direct := ReplacementApproval{request: request, pane: claim.pane}
				if err := direct.ConfirmPane(observed, now); !errors.Is(err, ErrPaneChanged) {
					t.Fatalf("unchecked confirmation = %v, want ErrPaneChanged", err)
				}
				if _, err := direct.Begin(launch, "replacement", agent.Kind); !errors.Is(err, staffing.ErrRunChanged) {
					t.Fatalf("starting an unchecked replacement = %v, want ErrRunChanged", err)
				}
			}
		})
	}
}
