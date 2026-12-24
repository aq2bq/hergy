package recovery

import (
	"errors"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRecoveryRequiresFreshApprovalAfterTheReportedConversationChanges(t *testing.T) {
	now := time.Unix(1000, 0)
	ref := testAgent("old")
	launch := staffing.Restore(staffing.Registration{
		Ref: ref.Member.Launch,
		Invocations: map[string]staffing.Invocation{
			ref.Member.Name: {
				ID: ref.ID, Label: ref.Member.Name, Pane: ref.Pane,
				Conversation: staffing.Conversation{Reported: "original"},
			},
		},
	})
	var record Record
	o := Observation{Agent: ref, Presence: Exited}
	record.Step(ref.Member.Launch, "old", now, []Observation{o})
	record.Step(ref.Member.Launch, "new", now, []Observation{o})
	now = now.Add(ShellGrace)
	claim := record.Step(ref.Member.Launch, "new", now, []Observation{o})
	pane := PaneObservation{Pane: ref.Pane, Presence: Exited}
	if !record.MayClaim(claim, pane, now) || !record.Begin(*claim, now) {
		t.Fatal("could not claim the observed exit")
	}
	observed, _ := launch.Agent(ref.Member.Name)
	check := staffing.CheckConversation("original", staffing.ConversationStored)
	if !record.PrepareConversation(*claim, true, check, nil) {
		t.Fatal("the original conversation was not available")
	}
	record.RecordRestart(claim.Member(), check.Ref())

	if changed, err := launch.ReportConversation(ref, agentkind.Kind{}, "new-report"); err != nil || !changed {
		t.Fatalf("could not report the new conversation: %v", err)
	}
	current, _ := launch.Agent(ref.Member.Name)
	request, requestErr := launch.RequestReplacement(ref, "")
	if requestErr != nil {
		t.Fatal("Staffing did not recognize the registered agent")
	}
	approval := record.ApproveReplacement(*claim, current, request, pane, check, observed.Conversation.Active())
	if _, err := approval.Begin(launch, "new-invocation", current.Kind); !errors.Is(err, staffing.ErrRunChanged) {
		t.Fatalf("stale approval returned %v", err)
	}
	if registered, _ := launch.Agent(ref.Member.Name); registered.Ref != ref || registered.Conversation.Active() != "new-report" {
		t.Fatalf("stale approval changed the registered agent: %+v", registered)
	}
}

func TestRecoveryShellMustStayUnchangedBeforeReplacement(t *testing.T) {
	start := time.Unix(1000, 0)
	shell := PaneObservation{Presence: Shell, Screen: "prompt", LastInput: start, PID: 10}
	if shell.QuietSince(shell, start, start.Add(9*time.Second)) {
		t.Fatal("accepted a shell before the quiet interval")
	}
	if !shell.QuietSince(shell, start, start.Add(10*time.Second)) {
		t.Fatal("unchanged shell was not accepted")
	}
	for _, changed := range []PaneObservation{
		{Presence: Shell, Screen: "typed draft", LastInput: shell.LastInput, PID: shell.PID},
		{Presence: Shell, Screen: shell.Screen, LastInput: shell.LastInput.Add(time.Nanosecond), PID: shell.PID},
		{Presence: Shell, Screen: shell.Screen, LastInput: shell.LastInput, PID: shell.PID + 1},
		{Presence: Live, Screen: shell.Screen, LastInput: shell.LastInput, PID: shell.PID},
	} {
		if changed.QuietSince(shell, start, start.Add(10*time.Second)) {
			t.Fatalf("accepted a changed observation: %+v", changed)
		}
	}
}
