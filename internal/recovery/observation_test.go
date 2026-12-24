package recovery

import (
	"errors"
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
	if got := o.AddLivePane(pane, nil, nil); got != nil {
		t.Errorf("active pane created samples: %v", got)
	}
	if o.On != pane.State || o.LastInput != pane.LastInput || o.Started != pane.Started {
		t.Errorf("detailed observation was lost: %+v", o)
	}

	pane.State = Resting
	samples := o.AddLivePane(pane, nil, nil)
	if samples[o.Member()] != pane || len(samples) != 1 {
		t.Fatalf("resting pane was not sampled: %v", samples)
	}
	other := Observation{Agent: o.Agent}
	other.Agent.Member.Name = "other"
	otherPane := pane
	otherPane.Pane = "other-pane"
	samples = other.AddLivePane(otherPane, nil, samples)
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

func TestFeedEvidenceRequiresReadableProcessAndStatus(t *testing.T) {
	for _, tc := range []struct {
		process, status bool
		wantPresence    Presence
		wantReport      Report
	}{
		{true, true, Live, ReadyReport},
		{true, false, Unavailable, NoReport},
		{false, true, Unavailable, NoReport},
		{false, false, Unavailable, NoReport},
	} {
		agent := testAgent("invocation")
		got := (Observation{Agent: agent}).WithFeedEvidence(Live, ReadyReport, tc.process, tc.status)
		if got.Agent != agent || got.Presence != tc.wantPresence || got.Report != tc.wantReport {
			t.Errorf("%+v: evidence = %+v", tc, got)
		}
	}
}

func TestDetailedObservationRequiresRegisteredSupportedLiveAgent(t *testing.T) {
	ref := testAgent("invocation")
	launch := staffing.Restore(staffing.Registration{Ref: ref.Member.Launch, Invocations: map[string]staffing.Invocation{
		ref.Member.Name: {ID: ref.ID, Pane: ref.Pane},
	}})
	record := Record{Generation: ref.Member.Launch, Instance: "old"}
	observed := Observation{Agent: ref, Presence: Live}
	if agent, ok := record.ReadLiveAgent(launch, "new", observed); !ok || agent.Ref != ref {
		t.Fatalf("detailed agent=%+v, eligible=%v", agent, ok)
	}
	notRegistered := observed
	notRegistered.Agent.Member.Name = "other"
	if _, ok := record.ReadLiveAgent(launch, "new", notRegistered); ok {
		t.Fatal("unregistered member qualified")
	}
	if _, ok := record.ReadLiveAgent(launch, "old", observed); ok {
		t.Fatal("ordinary live observation qualified without a recovery phase")
	}
	if observed.ExpectLivePane(false) || observed.On != NoClassifier {
		t.Fatal("unsupported driver changed the observation")
	}
	if !observed.ExpectLivePane(true) || observed.On != NoObservation {
		t.Fatal("supported driver did not mark missing detail")
	}
	unreadable := errors.New("unreadable")
	if observed.ReadLiveConversation("", nil) || observed.ReadLiveConversation("session", unreadable) ||
		!observed.ReadLiveConversation("session", nil) {
		t.Fatal("detailed read did not require a readable conversation")
	}
	if got := observed.AddLivePane(PaneObservation{PID: 23, State: Resting}, unreadable, nil); got != nil || observed.On != NoObservation || observed.PID != 23 {
		t.Fatalf("partial read=%+v, samples=%+v", observed, got)
	}
}

func TestLiveReadRequiresTheMatchingProcessProjectAndNoReport(t *testing.T) {
	for _, tc := range []struct {
		exited, matches bool
		pid             int
		want            bool
	}{
		{false, true, 12, true},
		{true, true, 12, false},
		{false, false, 12, false},
		{false, true, 0, false},
	} {
		var pane PaneObservation
		if got := pane.ObserveLiveProcess(tc.exited, tc.pid, tc.matches); got != tc.want {
			t.Fatalf("%+v: process admitted = %v", tc, got)
		}
		if tc.want && (pane.PID != tc.pid || pane.Presence != Live) || !tc.want && pane != (PaneObservation{}) {
			t.Fatalf("%+v: pane = %+v", tc, pane)
		}
	}
	var pane PaneObservation
	unreadable := errors.New("unreadable")
	if pane.ReadLiveStatus(false, nil) || pane.ReadLiveStatus(true, unreadable) || !pane.ReadLiveStatus(true, nil) {
		t.Fatal("status read did not require a matching project")
	}
	if pane.ReadLiveScreen(1, nil) || pane.ReadLiveScreen(0, unreadable) || !pane.ReadLiveScreen(0, nil) {
		t.Fatal("screen read did not require a known absence of reports")
	}
}
