package recovery

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestScreenObservationPlansReadsFromVisibleEvidence(t *testing.T) {
	for _, tc := range []struct {
		name        string
		facts       ScreenFacts
		beforeTurn  Reason
		afterTurn   Reason
		readHistory bool
	}{
		{"question takes precedence", ScreenFacts{Question: true, BackgroundHint: true, InputDraft: true}, Question, Question, false},
		{"background before interrupt", ScreenFacts{BackgroundHint: true, InterruptHint: true, InputEmpty: true}, Resting, BackgroundTask, true},
		{"interrupt before draft", ScreenFacts{InterruptHint: true, InputDraft: true}, UnsentText, TurnRunning, true},
		{"draft", ScreenFacts{InputDraft: true, CompleteFooter: true}, UnsentText, UnsentText, false},
		{"complete footer", ScreenFacts{InputEmpty: true, CompleteFooter: true}, Resting, Resting, true},
		{"truncated footer", ScreenFacts{InputEmpty: true}, Resting, CannotTellIdle, true},
		{"missing input evidence", ScreenFacts{CompleteFooter: true}, CannotTellIdle, CannotTellIdle, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, history := tc.facts.BeforeTurnHistory(); got != tc.afterTurn || history != tc.readHistory {
				t.Errorf("provisional reason = %q, read history = %t; want %q, %t", got, history, tc.afterTurn, tc.readHistory)
			}
			for _, hadTurn := range []bool{false, true} {
				want := tc.beforeTurn
				if hadTurn {
					want = tc.afterTurn
				}
				if got, lastInput := tc.facts.AfterTurnHistory(hadTurn); got != want || lastInput != (want == Resting) {
					t.Errorf("had turn %t: final reason = %q, read last input = %t; want %q, %t", hadTurn, got, lastInput, want, want == Resting)
				}
			}
		})
	}
}

func TestPaneObservationSelectsShellAndLiveRechecks(t *testing.T) {
	for _, tc := range []struct {
		presence    Presence
		shell, live bool
	}{
		{Unavailable, false, false},
		{Exited, false, false},
		{Shell, true, false},
		{Live, false, true},
	} {
		pane := PaneObservation{Presence: tc.presence}
		if got := tc.presence.NeedsShellCheck(); got != tc.shell {
			t.Errorf("presence %v: shell check = %t, want %t", tc.presence, got, tc.shell)
		}
		if got := pane.NeedsLiveReplacementRecheck(); got != tc.live {
			t.Errorf("presence %v: live replacement recheck = %t, want %t", tc.presence, got, tc.live)
		}
	}
}

func TestAddLivePaneRetainsOnlyRestingSamples(t *testing.T) {
	o := Observation{Agent: testAgent("original")}
	pane := PaneObservation{Pane: o.Agent.Pane, Presence: Live, State: TurnRunning, PID: 11,
		LastInput: time.Unix(20, 0), Started: time.Unix(10, 0)}
	if got := o.AddLivePane(pane, nil); got != nil {
		t.Errorf("active pane created samples: %v", got)
	}
	if o.On != pane.State || o.LastInput != pane.LastInput || o.Started != pane.Started {
		t.Errorf("detailed observation was lost: %+v", o)
	}

	pane.State = Resting
	samples := o.AddLivePane(pane, nil)
	if samples[o.Member()] != pane || len(samples) != 1 {
		t.Fatalf("resting pane was not sampled: %v", samples)
	}
	other := Observation{Agent: o.Agent}
	other.Agent.Member.Name = "other"
	otherPane := pane
	otherPane.Pane = "other-pane"
	samples = other.AddLivePane(otherPane, samples)
	if samples[o.Member()] != pane || samples[other.Member()] != otherPane || len(samples) != 2 {
		t.Errorf("resting samples = %v, want both panes", samples)
	}
}

func TestWitnessedExitRequiresAnExitedCurrentInvocation(t *testing.T) {
	agent := testAgent("original")
	launch := staffing.Restore(staffing.Registration{Ref: agent.Member.Launch, Invocations: map[string]staffing.Invocation{
		agent.Member.Name: {Label: agent.Member.Name, ID: agent.ID, Pane: agent.Pane},
	}})
	for _, presence := range []Presence{Unavailable, Exited, Shell, Live} {
		exit, ok := (Observation{Agent: agent, Presence: presence}).WitnessedExit(launch)
		if ok != (presence == Exited) || exit.Valid() != ok || ok && exit.Agent() != agent {
			t.Errorf("presence %v: witnessed exit = %+v, %t", presence, exit, ok)
		}
	}
	agent.ID = "stale"
	if exit, ok := (Observation{Agent: agent, Presence: Exited}).WitnessedExit(launch); ok || exit.Valid() {
		t.Fatalf("stale invocation witnessed an exit: %+v, %t", exit, ok)
	}
}
