package recovery

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestReviewRequiresServerAndMatchingLaunch(t *testing.T) {
	record := Record{Generation: "current", Instance: "before"}
	if record.CanReview("") || !record.CanReview("after") {
		t.Fatal("review did not require an observed instance")
	}
	if record.BelongsTo("retired") || !record.BelongsTo("current") {
		t.Fatal("record was attached to the wrong launch")
	}
}

func TestReviewEndsWhenTheFirstInvocationChanged(t *testing.T) {
	before := time.Unix(1000, 0)
	first, second := testAgent("original"), testAgent("second")
	second.Member.Name, second.Pane = "other", "other-pane"
	launch := staffing.Restore(staffing.Registration{Ref: first.Member.Launch, Invocations: map[string]staffing.Invocation{
		first.Member.Name:  {ID: "superseding", Pane: first.Pane},
		second.Member.Name: {ID: second.ID, Pane: second.Pane},
	}})
	observed := []Observation{{Agent: first, Presence: Exited}, {Agent: second, Presence: Exited}}
	var record Record
	record.Step(launch.Ref(), "old", before, observed)
	record.Step(launch.Ref(), "new", before, observed)
	now := before.Add(ShellGrace)
	request := record.Step(launch.Ref(), "new", now, observed)
	if request == nil || request.Agent() != first {
		t.Fatalf("first offer = %+v", request)
	}
	for candidate := range record.ReviewCandidates(launch, request, observed, now) {
		t.Fatalf("offered %+v after the original registration changed", candidate.Agent())
	}
}

func TestUnreadablePaneConsumesOnlyAClaimableAttempt(t *testing.T) {
	before := time.Unix(1000, 0)
	agent := testAgent("original")
	observed := []Observation{{Agent: agent, Presence: Exited}}
	var record Record
	record.Step(agent.Member.Launch, "old", before, observed)
	record.Step(agent.Member.Launch, "new", before, observed)
	now := before.Add(ShellGrace)
	req := record.Step(agent.Member.Launch, "new", now, observed)
	if req == nil || !record.ObservationFailed(*req, now) {
		t.Fatal("failed observation did not consume a try")
	}
	phase := record.Members[req.Member()]
	if !isRecoveryPhase[CheckingPhase](phase) || phase.Try != 1 || record.RestartInProgress() {
		t.Fatalf("after read failure: %+v", phase)
	}
	if record.ObservationFailed(*req, now) || !reflect.DeepEqual(record.Members[req.Member()], phase) {
		t.Fatal("further read using the stale request consumed another try")
	}
}

func TestReviewConversationSkipsStorageUntilAResumableConversationIsKnown(t *testing.T) {
	for _, tc := range []struct {
		resumable bool
		selected  staffing.ConversationRef
		want      bool
	}{
		{true, "chosen", true},
		{true, "", false},
		{false, "chosen", false},
	} {
		record, _, claim, _, _ := recoveryApprovalFixture(t, Exited)
		got := record.ReviewConversation(claim, tc.selected, tc.resumable)
		phase := record.Members[claim.Member()]
		if got != tc.want || got && !isRecoveryPhase[RestartingPhase](phase) ||
			!got && (!isRecoveryPhase[NeedsPersonPhase](phase) || phase.Reason() != NoConversation || phase.StatusConversation("") != tc.selected || phase.Try != 1) {
			t.Fatalf("%+v: read storage=%v, phase=%+v", tc, got, phase)
		}
	}
}

func TestPlacementCompletionFollowsTheAcceptedInvocation(t *testing.T) {
	failure := errors.New("could not close old pane")
	for _, tc := range []struct {
		name         string
		close        staffing.PaneCloseResult
		cause        error
		wantAnnounce bool
	}{
		{"old pane closed", staffing.Closed, nil, true},
		{"old pane still there", staffing.CloseRefused, failure, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record, launch, claim, pane, now := recoveryApprovalFixture(t, Exited)
			approval := approveRecoveryFixture(t, record, launch, claim, pane)
			result := closeRecoveryReplacement(t, launch, approval, tc.close)
			got := record.CompletePlacement(claim, result, tc.cause, now)
			phase := record.Members[claim.Member()]
			if !got.Save || got.Announce != tc.wantAnnounce || !errors.Is(got.Err, tc.cause) ||
				phase.State.(RestartingPhase).AwaitingReport != result.Current() || !record.RestartInProgress() {
				t.Fatalf("completion=%+v phase=%+v", got, phase)
			}
		})
	}
	for _, tf := range []struct {
		label    string
		presence Presence
		cause    error
		want     Phase
		wantErr  error
	}{
		{"transport failure", Exited, failure, Phase{State: CheckingPhase{}, Attempts: Attempts{Try: 1}}, failure},
		{"changed live pane", Live, ErrPaneChanged, Phase{State: WaitingPhase{LiveReading: LiveReading{Reason: WaitingReason(RecentInput)}}}, nil},
	} {
		t.Run(tf.label, func(t *testing.T) {
			record, _, claim, _, now := recoveryApprovalFixture(t, tf.presence)
			got := record.CompletePlacement(claim, staffing.ReplacementResult{}, tf.cause, now)
			phase := record.Members[claim.Member()]
			if !got.Save || got.Announce || !errors.Is(got.Err, tf.wantErr) || reflect.TypeOf(phase.State) != reflect.TypeOf(tf.want.State) ||
				phase.Try != tf.want.Try || phase.Reason() != tf.want.Reason() || record.RestartInProgress() {
				t.Fatalf("completion=%+v phase=%+v", got, phase)
			}
		})
	}
	record, _, claim, _, now := recoveryApprovalFixture(t, Exited)
	if got := record.CompletePlacement(claim, staffing.ReplacementResult{}, nil, now); got.Save || !got.Announce || got.Err != nil {
		t.Fatalf("completion without error or placement = %+v", got)
	}
}

func TestReviewOrderStartsWithTheLowestMemberName(t *testing.T) {
	before := time.Unix(1000, 0)
	first, second := testAgent("first"), testAgent("second")
	first.Member.Name, second.Member.Name = "a", "z"
	observed := Observations{{Agent: second, Presence: Exited}, {Agent: first, Presence: Exited}}.InReviewOrder()
	var record Record
	record.Step(first.Member.Launch, "old", before, observed)
	record.Step(first.Member.Launch, "new", before, observed)
	request := record.Step(first.Member.Launch, "new", before.Add(ShellGrace), observed)
	if request == nil || request.Agent() != first {
		t.Fatalf("first offer = %+v", request)
	}
}

func TestStatusConversationUsesTheRegistrationOnlyWhenPhaseHasNone(t *testing.T) {
	if got := (Phase{State: RestartingPhase{Conversation: "recovery"}}).StatusConversation("registered"); got != "recovery" {
		t.Fatalf("recorded phase conversation was overwritten: %q", got)
	}
	if got := (Phase{State: RestartingPhase{}}).StatusConversation("registered"); got != "registered" {
		t.Fatalf("registered conversation was not included: %q", got)
	}
}

func TestResumeDiagnosticPrecedenceInRecovery(t *testing.T) {
	if got := (ResumeRecords{
		{Reason: "ignored"}, {Chosen: true, Trusted: true, Reason: "also_ignored"},
		{Chosen: true, Reason: "first_bad"}, {Chosen: true, Reason: "second_bad"},
	}).Diagnostic(); got != "first_bad" {
		t.Fatalf("chosen diagnostic=%q", got)
	}
	if got := (ResumeRecords{{Chosen: true, Reason: "unsafe text"}}).Diagnostic(); got != "untrusted" {
		t.Fatalf("unsafe reason normalized to %q", got)
	}
	flags := []string{"--resume"}
	for _, tc := range []struct {
		file                           ResumeDiagnostic
		managed, uncertain, incomplete bool
		install                        ResumeInstallation
		want                           ResumeDiagnostic
		wantFlags                      []string
	}{
		{"no_rule", true, false, true, RulesMissing, "config_incomplete", nil},
		{"no_rule", true, true, false, RulesMissing, "server", nil},
		{"", true, false, false, RulesMissing, "server", nil},
		{"no_rule", true, false, false, RulesMissing, "rules_missing", flags},
		{"flag_not_listed", true, false, false, RulesBroken, "rules_broken", flags},
		{"flag_not_listed", true, false, false, RulesOutdated, "rules_outdated", flags},
		{"flag_not_listed", true, false, false, RulesUnloaded, "rules_unloaded", flags},
		{"wrong_dir", true, false, false, RulesMissing, "wrong_dir", flags},
		{"no_rule", false, false, false, RulesMissing, "no_rule", flags},
	} {
		check := ResumeCheck{File: tc.file, Server: "server", Flags: flags, Uncertain: tc.uncertain, Managed: tc.managed}
		got, gotFlags := check.Warning(tc.incomplete, tc.install)
		if got != tc.want || !slices.Equal(gotFlags, tc.wantFlags) {
			t.Errorf("%+v: warning=%q %v, want %q %v", tc, got, gotFlags, tc.want, tc.wantFlags)
		}
	}
}
