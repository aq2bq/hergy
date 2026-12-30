package staffing

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/instructions"
)

func TestRecordPromptResultChangesRegistrationOnlyForBootstrapOrConfirmedResend(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{"lead": {ID: "first", Pane: "pane"}}})
	agent, _ := launch.Agent("lead")
	at := time.Unix(10, 0)
	input := PromptInput{Agent: agent.Ref, Operation: PromptInitial, Body: "first", Start: "argv", Env: "env"}
	if changed, err := launch.RecordPromptResult(input, ReceiptUnconfirmed, at); err != nil || !changed {
		t.Fatalf("unconfirmed initial prompt changed registration = %t, err = %v", changed, err)
	}
	if got := launch.ReceivedPrompts(); len(got) != 0 {
		t.Fatalf("unconfirmed initial prompt saved a body: %+v", got)
	}
	input.Operation, input.Body = PromptResend, "resend"
	input.Docs = []RuleText{{Path: "role.md", Text: "role"}}
	input.TurnDestinations = []string{"builder", "human"}
	if changed, err := launch.RecordPromptResult(input, ReceiptConfirmed, at); err != nil || !changed {
		t.Fatalf("confirmed resend changed registration = %t, err = %v", changed, err)
	}
	for _, result := range []ReceiptResult{ReceiptRefused, ReceiptUnconfirmed} {
		rejected := input
		rejected.Body = "not delivered"
		if changed, err := launch.RecordPromptResult(rejected, result, at.Add(time.Second)); err != nil || changed {
			t.Errorf("resend %s changed registration = %t, err = %v", result, changed, err)
		}
	}
	got := launch.Registration()
	want := PromptOutcome{Agent: agent.Ref, Result: ReceiptUnconfirmed}
	if len(got.Bootstrap) != 1 || got.Bootstrap[0] != want {
		t.Fatalf("bootstrap history = %+v, want [%+v]", got.Bootstrap, want)
	}
	if len(got.Received) != 1 {
		t.Fatalf("receipts = %+v", got.Received)
	}
	receipt := got.Received[0]
	if receipt.Input.Agent != agent.Ref || receipt.Input.Body != input.Body ||
		!slices.Equal(receipt.Input.Docs, input.Docs) || !slices.Equal(receipt.Input.TurnDestinations, input.TurnDestinations) ||
		receipt.Input.Start != "" || receipt.Input.Env != "" || receipt.Time != at {
		t.Fatalf("confirmed resend = %+v", receipt)
	}
}

func TestRecordPromptResultRejectsPendingAndUnknownKind(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{"lead": {ID: "first", Pane: "pane"}}})
	agent, _ := launch.Agent("lead")
	input := PromptInput{Agent: agent.Ref, Operation: PromptInitial}
	if changed, err := launch.RecordPromptResult(input, ReceiptPending, time.Time{}); err == nil || changed {
		t.Errorf("pending result = %t, %v", changed, err)
	}
	input.Operation = 0
	if changed, err := launch.RecordPromptResult(input, ReceiptConfirmed, time.Time{}); err == nil || changed {
		t.Errorf("unknown prompt kind = %t, %v", changed, err)
	}
	if got := launch.Registration().Bootstrap; len(got) != 0 {
		t.Fatalf("invalid reports changed bootstrap history: %+v", got)
	}
}

func TestRecordPromptResultUsesTheRegisteredInvocationAndHire(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Hires: []Hire{{Name: "worker"}}, Invocations: map[string]Invocation{
		"lead": {ID: "replacement", Pane: "lead-pane"}, "worker": {ID: "hired", Pane: "worker-pane"},
	}})
	lead, _ := launch.Agent("lead")
	worker, _ := launch.Agent("worker")
	stale := lead.Ref
	stale.ID = "original"
	at := time.Unix(20, 0)
	if changed, err := launch.RecordPromptResult(PromptInput{Agent: stale, Operation: PromptInitial}, ReceiptConfirmed, at); !errors.Is(err, ErrRunChanged) || changed {
		t.Fatalf("stale report changed registration = %t, err = %v", changed, err)
	}
	for _, agent := range []Agent{lead, worker} {
		input := PromptInput{Agent: agent.Ref, Operation: PromptInitial, Body: "prompt", Start: "argv", Env: "env"}
		if changed, err := launch.RecordPromptResult(input, ReceiptConfirmed, at); err != nil || !changed {
			t.Fatalf("%s changed registration = %t, err = %v", agent.Ref.Member.Name, changed, err)
		}
	}
	reg := launch.Registration()
	if !slices.Equal(reg.Bootstrap, []PromptOutcome{{lead.Ref, ReceiptConfirmed}, {worker.Ref, ReceiptConfirmed}}) {
		t.Fatalf("bootstrap = %+v", reg.Bootstrap)
	}
	if got := reg.Received; len(got) != 1 || got[0].Input.Agent != lead.Ref || got[0].Input.Body != "prompt" ||
		got[0].Input.Start != "argv" || got[0].Input.Env != "env" || got[0].Time != at {
		t.Fatalf("receipts = %+v", got)
	}
}

func TestReceiptTurnDestinationsAreDetachedFromTheLaunch(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{"lead": {ID: "first", Pane: "pane"}}})
	lead, _ := launch.Agent("lead")
	edges := []string{"builder", "human"}
	docs := []RuleText{{Path: "role.md", Text: "role"}}
	input := PromptInput{Agent: lead.Ref, Operation: PromptInitial, TurnDestinations: edges, Docs: docs}
	if _, err := launch.RecordPromptResult(input, ReceiptConfirmed, time.Unix(10, 0)); err != nil {
		t.Fatal(err)
	}
	edges[0], docs[0].Text = "unexpected", "updated"
	saved := launch.ReceivedPrompts()
	saved[0].Input.TurnDestinations[1] = "unexpected"
	snapshot := launch.Registration()
	snapshot.Received[0].Input.TurnDestinations[0] = "unexpected"
	snapshot.Received[0].Input.Docs[0].Text = "unexpected"
	got := launch.ReceivedPrompts()[0].Input
	if !slices.Equal(got.TurnDestinations, []string{"builder", "human"}) || got.Docs[0].Text != "role" {
		t.Fatalf("receipt shared mutable input: %+v", got)
	}
}

func TestRecordPromptResultKeepsTheMostRecentConfirmation(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{"lead": {ID: "first", Pane: "pane"}}})
	lead, _ := launch.Agent("lead")
	newest := PromptInput{Agent: lead.Ref, Operation: PromptResend, Body: "new", TurnDestinations: []string{"human"}}
	at := time.Unix(20, 0)
	if changed, err := launch.RecordPromptResult(newest, ReceiptConfirmed, at); err != nil || !changed {
		t.Fatalf("newer confirmation changed = %t, err = %v", changed, err)
	}
	older := newest
	older.Body, older.TurnDestinations = "old", []string{"builder"}
	if changed, err := launch.RecordPromptResult(older, ReceiptConfirmed, at.Add(-time.Second)); err != nil || changed {
		t.Fatalf("late older confirmation changed = %t, err = %v", changed, err)
	}
	got := launch.ReceivedPrompts()[0]
	if got.Time != at || got.Input.Body != newest.Body || !slices.Equal(got.Input.TurnDestinations, newest.TurnDestinations) {
		t.Fatalf("late confirmation replaced receipt: %+v", got)
	}
	if changed, err := launch.RecordPromptResult(older, ReceiptConfirmed, at); err != nil || !changed {
		t.Fatalf("same-time confirmation changed = %t, err = %v", changed, err)
	}
	if got := launch.ReceivedPrompts()[0]; got.Input.Body != older.Body {
		t.Fatalf("last write with tied times did not win: %+v", got)
	}
}

func TestInstalledInstructionsSurviveAnUnconfirmedBootstrap(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{"lead": {ID: "first", Pane: "pane"}}})
	lead, _ := launch.Agent("lead")
	at := time.Unix(10, 0)
	initial := PromptInput{Agent: lead.Ref, Operation: PromptInitial, Body: "original", SystemBody: "resolved original",
		Delivery: instructions.File, Start: "argv", Env: "env", TurnDestinations: []string{"builder"}, Lang: "en"}
	if changed, err := launch.RecordPromptResult(initial, ReceiptUnconfirmed, at); err != nil || !changed {
		t.Fatalf("unconfirmed bootstrap changed=%t, err=%v", changed, err)
	}
	if received := launch.ReceivedPrompts(); len(received) != 0 {
		t.Fatal("unconfirmed bootstrap was exposed as a confirmed receipt")
	}
	if body, lang := launch.RecoveryInstructions("lead"); body != initial.SystemBody || lang != initial.Lang {
		t.Fatalf("recovery instructions = %q, %q", body, lang)
	}
	resend := PromptInput{Agent: lead.Ref, Operation: PromptResend, Body: "edited", Command: "reprompt"}
	if changed, err := launch.RecordPromptResult(resend, ReceiptConfirmed, at.Add(time.Second)); err != nil || !changed {
		t.Fatalf("confirmed reprompt changed=%t, err=%v", changed, err)
	}
	if len(launch.Registration().UnconfirmedSystem) != 0 {
		t.Fatal("the unconfirmed record remained after the resend was confirmed")
	}
	got := launch.ReceivedPrompts()[0].Input
	if got.Agent != lead.Ref || got.Command != "reprompt" || got.Body != initial.Body ||
		got.SystemBody != initial.SystemBody || got.Delivery != initial.Delivery ||
		got.Start != initial.Start || got.Env != initial.Env || !slices.Equal(got.TurnDestinations, initial.TurnDestinations) {
		t.Fatalf("reprompt did not retain the installed instruction baseline: %+v", got)
	}
}

func TestReplacementSettlesUnconfirmedInstructionsByInvocation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		replay bool
	}{
		{"ordinary restart", false},
		{"watcher reinstalls the saved body", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind := agentkind.FromProfile("claude")
			launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{
				"lead": {ID: "old", Pane: "old-pane", Kind: kind},
			}})
			old, _ := launch.Agent("lead")
			input := PromptInput{Agent: old.Ref, Operation: PromptInitial, Body: "original", SystemBody: "saved rules", Delivery: instructions.File}
			if _, err := launch.RecordPromptResult(input, ReceiptUnconfirmed, time.Unix(10, 0)); err != nil {
				t.Fatal(err)
			}
			request, err := launch.RequestReplacement(old.Ref, "")
			if err != nil {
				t.Fatal(err)
			}
			start, err := launch.BeginReplacement(request, "new", kind)
			if err != nil {
				t.Fatal(err)
			}
			if err := launch.Place(start, "window", "new-pane", ""); err != nil {
				t.Fatal(err)
			}
			next, _ := launch.Agent("lead")
			if tc.replay {
				launch.CarryRecoveredInstructions(next.Ref)
			}
			if _, err := launch.ReplacementClosed(next.Ref, Closed); err != nil {
				t.Fatal(err)
			}
			saved, ok := launch.Registration().UnconfirmedSystem["lead"]
			if ok != tc.replay || ok && (saved.Input.Agent != next.Ref || saved.Input.SystemBody != input.SystemBody) {
				t.Fatalf("replacement retained the wrong installation: %+v, exists=%t", saved, ok)
			}
			if len(launch.ReceivedPrompts()) != 0 {
				t.Fatal("replacement fabricated a chat receipt")
			}
		})
	}
}
