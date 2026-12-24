package staffing

import "testing"

func TestRecordPromptResultChangesRegistrationOnlyForBootstrap(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{"lead": {ID: "first", Pane: "pane"}}})
	if changed, err := launch.RecordPromptResult("lead", "first", "pane", PromptBootstrap, ReceiptUnconfirmed); err != nil || !changed {
		t.Fatalf("unconfirmed bootstrap changed registration = %t, err = %v", changed, err)
	}
	for _, result := range []ReceiptResult{ReceiptConfirmed, ReceiptRefused, ReceiptUnconfirmed} {
		if changed, err := launch.RecordPromptResult("lead", "first", "pane", PromptResend, result); err != nil || changed {
			t.Errorf("resend %s changed registration = %t, err = %v", result, changed, err)
		}
	}
	agent, _ := launch.Agent("lead")
	got := launch.Registration().Bootstrap
	want := PromptOutcome{Agent: agent.Ref, Result: ReceiptUnconfirmed}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("bootstrap history = %+v, want [%+v]", got, want)
	}
}

func TestRecordPromptResultRejectsPendingAndUnknownKind(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{"lead": {ID: "first", Pane: "pane"}}})
	if changed, err := launch.RecordPromptResult("lead", "first", "pane", PromptBootstrap, ReceiptPending); err == nil || changed {
		t.Errorf("pending result = %t, %v", changed, err)
	}
	if changed, err := launch.RecordPromptResult("lead", "first", "pane", 0, ReceiptConfirmed); err == nil || changed {
		t.Errorf("unknown prompt kind = %t, %v", changed, err)
	}
	if got := launch.Registration().Bootstrap; len(got) != 0 {
		t.Fatalf("invalid reports changed bootstrap history: %+v", got)
	}
}
