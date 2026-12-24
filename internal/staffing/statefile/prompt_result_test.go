package statefile

import (
	"os"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestStoreWritesOnlyChangedPromptRegistrations(t *testing.T) {
	store := At(t.TempDir())
	team := testName(t, "demo")
	attempt := RexAttempt{ID: "first", Label: "demo-lead", BlockID: "block:01a27827-3a33-7c5c-b1d2-efc82d98023c", WindowID: "window:01a27827-3a33-7c5c-b1d2-efc82d98023c"}
	if _, err := store.Begin(team, testLaunch(t)); err != nil {
		t.Fatal(err)
	}
	reg := requireState(t, store, team).Staffing().Registration()
	reg.Invocations = map[string]staffing.Invocation{attempt.Label: ToAttempt(attempt)}
	launch := staffing.Restore(reg)
	if err := store.writeLaunch(team, launch); err != nil {
		t.Fatal(err)
	}
	path := store.Path(team)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := store.RecordPromptResult(team, launch.Ref(), attempt, staffing.PromptBootstrap, staffing.ReceiptUnconfirmed); err != nil {
		t.Fatal(err)
	}
	afterBootstrap, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(before, afterBootstrap) {
		t.Fatal("recording a bootstrap outcome did not replace the registration")
	}

	if err := store.RecordPromptResult(team, launch.Ref(), attempt, staffing.PromptResend, staffing.ReceiptConfirmed); err != nil {
		t.Fatal(err)
	}
	afterResend, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(afterBootstrap, afterResend) {
		t.Fatal("recording a resend replaced an unchanged registration")
	}
	outcomes := requireState(t, store, team).Staffing().Registration().Bootstrap
	agent, _ := launch.Agent(attempt.Label)
	if want := (staffing.PromptOutcome{Agent: agent.Ref, Result: staffing.ReceiptUnconfirmed}); len(outcomes) != 1 || outcomes[0] != want {
		t.Fatalf("saved bootstrap outcomes = %+v, want [%+v]", outcomes, want)
	}
}
