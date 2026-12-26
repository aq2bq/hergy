package statefile

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestStoreWritesOnlyChangedPromptRegistrations(t *testing.T) {
	store := At(t.TempDir())
	teamInstance := testName(t, "demo")
	attempt := RexAttempt{ID: "first", Label: "demo-lead", BlockID: "block:01a27827-3a33-7c5c-b1d2-efc82d98023c", WindowID: "window:01a27827-3a33-7c5c-b1d2-efc82d98023c"}
	if _, err := store.Begin(teamInstance, testLaunch(t)); err != nil {
		t.Fatal(err)
	}
	reg := requireState(t, store, teamInstance).Staffing().Registration()
	reg.Invocations = map[string]staffing.Invocation{attempt.Label: ToAttempt(attempt)}
	launch := staffing.Restore(reg)
	if err := store.writeLaunch(teamInstance, launch); err != nil {
		t.Fatal(err)
	}
	path := store.Path(teamInstance)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	agent, _ := launch.Agent(attempt.Label)
	input := staffing.PromptInput{Agent: agent.Ref, Operation: staffing.PromptInitial, Body: "prompt", TurnDestinations: []string{"human"}}
	at := testLaunch(t).StartedAt
	if err := store.RecordPromptResult(teamInstance, input, staffing.ReceiptUnconfirmed, at); err != nil {
		t.Fatal(err)
	}
	afterBootstrap, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(before, afterBootstrap) {
		t.Fatal("recording a bootstrap outcome did not replace the registration")
	}

	input.Operation = staffing.PromptResend
	if err := store.RecordPromptResult(teamInstance, input, staffing.ReceiptRefused, at); err != nil {
		t.Fatal(err)
	}
	afterResend, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(afterBootstrap, afterResend) {
		t.Fatal("recording a resend replaced an unchanged registration")
	}
	if err := store.RecordPromptResult(teamInstance, input, staffing.ReceiptConfirmed, at); err != nil {
		t.Fatal(err)
	}
	confirmed, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(confirmed, afterResend) {
		t.Fatal("confirmed resend did not replace the registration")
	}
	late := input
	late.Body, late.TurnDestinations = "older prompt", []string{"builder"}
	if err := store.RecordPromptResult(teamInstance, late, staffing.ReceiptConfirmed, at.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	afterLate, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(confirmed, afterLate) {
		t.Fatal("late confirmation replaced the latest saved receipt")
	}
	registration := requireState(t, store, teamInstance).Staffing().Registration()
	if got := registration.Received; len(got) != 1 || got[0].Input.Body != input.Body || !got[0].Time.Equal(at) ||
		!slices.Equal(got[0].Input.TurnDestinations, input.TurnDestinations) {
		t.Fatalf("saved resend = %+v", got)
	}
	outcomes := registration.Bootstrap
	if want := (staffing.PromptOutcome{Agent: agent.Ref, Result: staffing.ReceiptUnconfirmed}); len(outcomes) != 1 || outcomes[0] != want {
		t.Fatalf("saved bootstrap outcomes = %+v, want [%+v]", outcomes, want)
	}
}
