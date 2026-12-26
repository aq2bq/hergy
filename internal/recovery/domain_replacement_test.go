package recovery

import (
	"errors"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func recoveryApprovalFixture(t *testing.T, presence Presence) (*Record, *staffing.Launch, Request, PaneObservation, time.Time) {
	t.Helper()
	start := time.Unix(1000, 0)
	agent := testAgent("original")
	launch := staffing.Restore(staffing.Registration{Ref: agent.Member.Launch, Invocations: map[string]staffing.Invocation{
		agent.Member.Name: {Label: agent.Member.Name, ID: agent.ID, Pane: agent.Pane,
			Conversation: staffing.Conversation{Reported: "conversation"}},
	}})
	pane := PaneObservation{Pane: agent.Pane, Presence: presence, PID: 11, LastInput: start.Add(-QuietTerminal),
		Started: start.Add(-time.Hour)}
	if presence == Live {
		pane.State = Resting
	}
	observation := Observation{Agent: agent, Presence: presence, On: pane.State,
		PID: pane.PID, Started: pane.Started, LastInput: pane.LastInput}
	record := new(Record)
	record.Step(agent.Member.Launch, "old", start, []Observation{observation})
	record.Step(agent.Member.Launch, "new", start, []Observation{observation})
	now := start.Add(ShellGrace)
	if presence == Shell {
		request := record.Step(agent.Member.Launch, "new", now, []Observation{observation})
		if request == nil || record.MayClaim(request, pane, now) {
			t.Fatal("first shell read must begin the quiet check")
		}
		now = now.Add(shellQuiet)
	}
	claim := record.Step(agent.Member.Launch, "new", now, []Observation{observation})
	if !record.MayClaim(claim, pane, now) || !record.Begin(*claim, now) {
		t.Fatal("expected to claim replacement")
	}
	return record, launch, *claim, pane, now
}

func approveRecoveryFixture(t *testing.T, record *Record, launch *staffing.Launch, claim Request, pane PaneObservation) ReplacementApproval {
	t.Helper()
	agent, ok := launch.CurrentAgent(claim.Agent())
	if !ok {
		t.Fatal("missing original agent")
	}
	check := staffing.CheckConversation(agent.Conversation.Active(), staffing.ConversationStored)
	if !record.PrepareConversation(claim, true, check, nil) {
		t.Fatal("expected the stored conversation to be usable")
	}
	record.RecordRestart(claim.Member(), check.Ref())
	request, requestErr := launch.RequestReplacement(agent.Ref, "")
	if requestErr != nil {
		t.Fatal("Staffing refused the current agent")
	}
	return record.ApproveReplacement(claim, agent, request, pane, check, agent.Conversation.Active())
}

func TestConfirmPaneRequiresTheSameSafeObservation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		presence Presence
		change   func(*PaneObservation, *time.Time)
		want     error
	}{
		{name: "exited", presence: Exited},
		{name: "shell", presence: Shell},
		{name: "quiet live", presence: Live},
		{name: "live became exited", presence: Live, change: func(p *PaneObservation, _ *time.Time) { p.Presence = Exited }, want: ErrPaneChanged},
		{name: "shell changed pane", presence: Shell, change: func(p *PaneObservation, _ *time.Time) { p.Pane = "other" }, want: ErrPaneChanged},
		{name: "shell changed screen", presence: Shell, change: func(p *PaneObservation, _ *time.Time) { p.Screen = "typed" }, want: ErrPaneChanged},
		{name: "live changed PID", presence: Live, change: func(p *PaneObservation, _ *time.Time) { p.PID++ }, want: ErrPaneChanged},
		{name: "live changed start time", presence: Live, change: func(p *PaneObservation, _ *time.Time) { p.Started = p.Started.Add(time.Second) }, want: ErrPaneChanged},
		{name: "live changed state", presence: Live, change: func(p *PaneObservation, _ *time.Time) { p.State = Question }, want: ErrPaneChanged},
		{name: "live changed last input", presence: Live, change: func(p *PaneObservation, at *time.Time) { p.LastInput = *at }, want: ErrPaneChanged},
		{name: "same live read but not quiet at confirmation", presence: Live, change: func(p *PaneObservation, at *time.Time) { *at = p.LastInput.Add(QuietTerminal - time.Nanosecond) }, want: ErrPaneChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record, launch, claim, pane, now := recoveryApprovalFixture(t, tc.presence)
			approval := approveRecoveryFixture(t, record, launch, claim, pane)
			if tc.change != nil {
				tc.change(&pane, &now)
			}
			if err := approval.ConfirmPane(pane, now); !errors.Is(err, tc.want) {
				t.Fatalf("ConfirmPane = %v, want %v", err, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name     string
		approved PaneObservation
		fresh    PaneObservation
	}{
		{name: "zero approval", fresh: PaneObservation{Pane: "pane", Presence: Exited}},
		{name: "even an unchanged unavailable observation", approved: PaneObservation{Pane: "pane", Presence: Unavailable},
			fresh: PaneObservation{Pane: "pane", Presence: Unavailable}},
		{name: "even an unchanged live question", approved: PaneObservation{Pane: "pane", Presence: Live, State: Question},
			fresh: PaneObservation{Pane: "pane", Presence: Live, State: Question}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Unix(1000, 0)
			approval := ReplacementApproval{pane: replacementPane{observed: tc.approved, observedAt: now}}
			if err := approval.ConfirmPane(tc.fresh, now); !errors.Is(err, ErrPaneChanged) {
				t.Fatalf("ConfirmPane = %v, want ErrPaneChanged", err)
			}
		})
	}
}

func TestApprovalUsesStaffingDecisionForTheSameObservation(t *testing.T) {
	record, launch, claim, pane, _ := recoveryApprovalFixture(t, Exited)
	current, _ := launch.CurrentAgent(claim.Agent())
	check := staffing.CheckConversation("conversation", staffing.ConversationStored)
	record.RecordRestart(claim.Member(), check.Ref())
	request, requestErr := launch.RequestReplacement(current.Ref, "")
	if requestErr != nil {
		t.Fatal("missing Staffing request")
	}
	changed := pane
	changed.PID++
	for _, approval := range []ReplacementApproval{
		record.ApproveReplacement(claim, current, staffing.ReplacementRequest{}, pane, check, "conversation"),
		record.ApproveReplacement(claim, current, request, changed, check, "conversation"),
		record.ApproveReplacement(claim, current, request, pane, staffing.CheckConversation(check.Ref(), staffing.ConversationMissing), "conversation"),
	} {
		if _, err := approval.Begin(launch, "new", current.Kind); !errors.Is(err, staffing.ErrRunChanged) {
			t.Fatalf("invalid approval returned %v", err)
		}
	}
	approval := record.ApproveReplacement(claim, current, request, pane, check, "conversation")
	if _, err := approval.Begin(launch, "new", current.Kind); err != nil {
		t.Fatal(err)
	}
	if _, err := approval.Begin(launch, "another", current.Kind); !errors.Is(err, staffing.ErrRunChanged) {
		t.Fatalf("reused approval returned %v", err)
	}
}

func closeRecoveryReplacement(t *testing.T, launch *staffing.Launch, approval ReplacementApproval, oldClose staffing.PaneCloseResult) staffing.ReplacementResult {
	t.Helper()
	start, err := approval.Begin(launch, "replacement", staffing.Invocation{}.Kind)
	if err != nil {
		t.Fatal(err)
	}
	start.Resume = staffing.ConversationSelection{Ref: "conversation"}
	if err := launch.Place(start, "window", "new-pane", start.Resume.Ref); err != nil {
		t.Fatal(err)
	}
	ref := staffing.AgentRef{Member: start.Member, ID: start.ID, Pane: "new-pane"}
	result, err := launch.ReplacementClosed(ref, oldClose)
	if err != nil || !result.Valid() {
		t.Fatalf("replacement closure = %+v, %v", result, err)
	}
	return result
}

func TestRetainedReplacementWaitsForTheNewInvocationReport(t *testing.T) {
	for _, tc := range []struct {
		name     string
		oldClose staffing.PaneCloseResult
		stage    staffing.ReplacementStage
	}{
		{"old pane closed", staffing.Closed, staffing.Replaced},
		{"cleanup pending", staffing.CloseRefused, staffing.CleanupPending},
		{"close timed out", staffing.CloseTimedOut, staffing.CleanupPending},
		{"close unreadable", staffing.CloseUnreadable, staffing.CleanupPending},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record, launch, claim, pane, now := recoveryApprovalFixture(t, Exited)
			result := closeRecoveryReplacement(t, launch, approveRecoveryFixture(t, record, launch, claim, pane), tc.oldClose)
			wrongClaim := claim
			wrongClaim.key.agent.Pane = "other-original-pane"
			if record.AcceptReplacement(claim, staffing.ReplacementResult{}) || record.AcceptReplacement(wrongClaim, result) {
				t.Fatal("accepted zero result or mismatched old pane")
			}
			if result.Replacement().Stage != tc.stage || !record.AcceptReplacement(claim, result) {
				t.Fatalf("did not accept Staffing's %v result", tc.stage)
			}
			wrongPane := result.Current()
			wrongPane.Pane = "other-pane"
			for _, observed := range []staffing.AgentRef{claim.Agent(), wrongPane} {
				record.Step(record.Generation, record.Instance, now.Add(time.Second), []Observation{{Agent: observed, Presence: Live, Report: ReadyReport}})
				p := record.Members[claim.Member()]
				if !isRecoveryPhase[RestartingPhase](p) || p.State.(RestartingPhase).AwaitingReport != result.Current() {
					t.Fatalf("unrelated readiness changed recovery: %+v", p)
				}
			}
			record.Step(record.Generation, record.Instance, now.Add(2*time.Second), []Observation{{Agent: result.Current(), Presence: Live, Report: ReadyReport}})
			if p := record.Members[claim.Member()]; !isRecoveryPhase[SettledPhase](p) || p.State.(SettledPhase).Outcome != Recovered || p.Agent != result.Current() {
				t.Fatalf("replacement report did not settle recovery: %+v", p)
			}
		})
	}
}

func TestReplacementMustMatchTheRecordedPreviousInvocation(t *testing.T) {
	// Saved phases restore Previous and Agent independently. A matching
	// registered agent or Staffing result cannot establish the previous
	// invocation of the recorded attempt.
	t.Run("approval", func(t *testing.T) {
		record, launch, claim, pane, _ := recoveryApprovalFixture(t, Exited)
		current, ok := launch.CurrentAgent(claim.Agent())
		if !ok {
			t.Fatal("missing original agent")
		}
		check := staffing.CheckConversation(current.Conversation.Active(), staffing.ConversationStored)
		if !record.PrepareConversation(claim, true, check, nil) {
			t.Fatal("expected the stored conversation to be usable")
		}
		record.RecordRestart(claim.Member(), check.Ref())
		request, requestErr := launch.RequestReplacement(current.Ref, "")
		if requestErr != nil {
			t.Fatal("Staffing refused the current agent")
		}

		original := record.Members[claim.Member()]
		changed := original
		claimState := original.State.(RestartingPhase)
		claimState.Previous = "another-invocation"
		changed.State = claimState
		record.Members[claim.Member()] = changed
		approval := record.ApproveReplacement(claim, current, request, pane, check, current.Conversation.Active())
		if _, err := approval.Begin(launch, "replacement", current.Kind); !errors.Is(err, staffing.ErrRunChanged) {
			t.Fatalf("approval with a different recorded previous invocation returned %v", err)
		}
		if _, ok := launch.CurrentAgent(claim.Agent()); !ok {
			t.Fatal("rejected approval changed the original registration")
		}

		record.Members[claim.Member()] = original
		approval = record.ApproveReplacement(claim, current, request, pane, check, current.Conversation.Active())
		if _, err := approval.Begin(launch, "replacement", current.Kind); err != nil {
			t.Fatalf("approval with a matching recorded previous invocation returned %v", err)
		}
	})

	t.Run("result", func(t *testing.T) {
		record, launch, claim, pane, _ := recoveryApprovalFixture(t, Exited)
		result := closeRecoveryReplacement(t, launch, approveRecoveryFixture(t, record, launch, claim, pane), staffing.Closed)

		original := record.Members[claim.Member()]
		changed := original
		claimState := original.State.(RestartingPhase)
		claimState.Previous = "another-invocation"
		changed.State = claimState
		record.Members[claim.Member()] = changed
		if record.AcceptReplacement(claim, result) {
			t.Fatal("accepted a result with a different recorded previous invocation")
		}
		if p := record.Members[claim.Member()]; p.State.(RestartingPhase).AwaitingReport != original.State.(RestartingPhase).AwaitingReport {
			t.Fatalf("rejected result changed the invocation awaiting a report: %+v", p)
		}

		record.Members[claim.Member()] = original
		if !record.AcceptReplacement(claim, result) {
			t.Fatal("rejected a result with a matching recorded previous invocation")
		}
		if p := record.Members[claim.Member()]; p.State.(RestartingPhase).AwaitingReport != result.Current() {
			t.Fatalf("did not wait for the replacement invocation: %+v", p)
		}
	})
}

func TestChangedPaneUsesTheAttemptBudgetOnlyForShellAndExited(t *testing.T) {
	for _, tc := range []struct {
		name     string
		presence Presence
	}{
		{"live", Live}, {"shell", Shell}, {"exited", Exited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record, launch, claim, pane, now := recoveryApprovalFixture(t, tc.presence)
			approval := approveRecoveryFixture(t, record, launch, claim, pane)
			fresh := pane
			fresh.PID++
			failure := approval.ConfirmPane(fresh, now)
			if !errors.Is(failure, ErrPaneChanged) {
				t.Fatalf("changed pane = %v", failure)
			}
			decision := record.ReplacementFailed(claim, failure, now)
			p := record.Members[claim.Member()]
			if tc.presence == Live {
				if decision != ReplacementCanceled || !isRecoveryPhase[WaitingPhase](p) || p.Reason() != RecentInput || p.State.(WaitingPhase).Rest != nil || p.Try != 0 || len(record.Restarts) != 0 {
					t.Fatalf("changed live pane spent a try or kept rest evidence: %+v, restarts = %v", p, record.Restarts)
				}
				return
			}
			if decision != ReplacementRetry || !isRecoveryPhase[CheckingPhase](p) || p.Try != 1 || len(record.Restarts) != 1 {
				t.Fatalf("changed non-live pane did not use retry: %+v, restarts = %v", p, record.Restarts)
			}
			observed := []Observation{{Agent: claim.Agent(), Presence: tc.presence}}
			if next := record.NextReview(observed, now); !next.Equal(now.Add(time.Minute)) {
				t.Fatalf("retry review = %v, want one minute after failure", next)
			}
		})
	}
}

func TestRecoveryReplacementConfirmsTheStaffingObservation(t *testing.T) {
	record, launch, claim, pane, now := recoveryApprovalFixture(t, Live)
	agent, ok := launch.CurrentAgent(claim.Agent())
	if !ok {
		t.Fatal("missing original agent")
	}
	conversation := agent.Conversation.Active()
	check := staffing.CheckConversation(conversation, staffing.ConversationStored)
	record.RecordRestart(claim.Member(), conversation)
	request, err := launch.RequestReplacement(agent.Ref, "")
	if err != nil {
		t.Fatal(err)
	}
	stale := record.PrepareReplacement(claim, pane, check, "changed-conversation")
	if _, err := stale.Begin(launch, agent, request, "replacement", agent.Kind); !errors.Is(err, staffing.ErrRunChanged) {
		t.Fatalf("stale conversation authorized replacement: %v", err)
	}
	policy := record.PrepareReplacement(claim, pane, check, conversation)
	confirm, err := policy.Begin(launch, agent, request, "replacement", agent.Kind)
	if err != nil {
		t.Fatal(err)
	}
	fresh := staffing.ReplacementObservation{Pane: pane.Pane, Presence: uint8(pane.Presence), State: string(pane.State),
		PID: pane.PID, LastInput: pane.LastInput, Screen: pane.Screen, Started: pane.Started}
	if err := confirm.ConfirmPane(fresh, now); err != nil {
		t.Fatalf("unchanged observation was rejected: %v", err)
	}
	fresh.PID++
	if err := confirm.ConfirmPane(fresh, now); !errors.Is(err, ErrPaneChanged) {
		t.Fatalf("changed process authorized replacement: %v", err)
	}
}

func TestCheckingOfferCannotCancelAsALiveOffer(t *testing.T) {
	record, _, claim, _, now := recoveryApprovalFixture(t, Shell)
	claim.pane.observed.Presence = Live
	if got := record.ReplacementFailed(claim, ErrPaneChanged, now); got != ReplacementRetry {
		t.Fatalf("checking offer was canceled as a live offer: %v", got)
	}
	if phase := record.Members[claim.Member()]; !isRecoveryPhase[CheckingPhase](phase) || phase.Try != 1 {
		t.Fatalf("checking offer lost its attempt: %+v", phase)
	}
}
