package staffing

import "testing"

func TestMemberPromptStaysConfirmedAfterUnsuccessfulResends(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{"lead": {ID: "first", Pane: "pane"}}})
	if confirmed, err := launch.RecordPromptResult("lead", "first", "pane", PromptBootstrap, ReceiptConfirmed); err != nil || !confirmed {
		t.Fatalf("bootstrap = %t, %v", confirmed, err)
	}
	launch = Restore(launch.Registration())
	for _, result := range []ReceiptResult{ReceiptRefused, ReceiptUnconfirmed} {
		if confirmed, err := launch.RecordPromptResult("lead", "first", "pane", PromptResend, result); err != nil || !confirmed {
			t.Errorf("resend %s after confirmed bootstrap = %t, %v", result, confirmed, err)
		}
	}
	if got := launch.Registration().Bootstrap; len(got) != 1 || got[0].Result != ReceiptConfirmed {
		t.Fatalf("resends changed bootstrap history: %+v", got)
	}
}

func TestMemberPromptConfirmationFromSavedResendSurvivesRestoreAndReplacement(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{"lead": {ID: "first", Pane: "pane"}}})
	if confirmed, err := launch.RecordPromptResult("lead", "first", "pane", PromptBootstrap, ReceiptUnconfirmed); err != nil || confirmed {
		t.Fatalf("unconfirmed bootstrap = %t, %v", confirmed, err)
	}
	if confirmed, err := launch.RecordPromptResult("lead", "first", "pane", PromptResend, ReceiptRefused); err != nil || confirmed {
		t.Fatalf("refused resend = %t, %v", confirmed, err)
	}
	if confirmed, err := launch.RecordPromptResult("lead", "first", "pane", PromptResend, ReceiptConfirmed); err != nil || !confirmed {
		t.Fatalf("confirmed resend = %t, %v", confirmed, err)
	}
	if confirmed, err := launch.RecordPromptResult("lead", "first", "pane", PromptResend, ReceiptRefused); err != nil || !confirmed {
		t.Fatalf("refused resend after confirmed resend = %t, %v", confirmed, err)
	}
	launch.Receive([]Receipt{{Name: "lead", Prompt: "confirmed body"}}, ReceivedAgain)

	reg := launch.Registration()
	if len(reg.Bootstrap) != 1 || reg.Bootstrap[0].Result != ReceiptUnconfirmed {
		t.Fatalf("resend changed bootstrap history: %+v", reg.Bootstrap)
	}
	launch = Restore(reg)
	if confirmed, err := launch.RecordPromptResult("lead", "first", "pane", PromptResend, ReceiptUnconfirmed); err != nil || !confirmed {
		t.Fatalf("member's confirmation after restore = %t, %v", confirmed, err)
	}

	reg.Invocations["lead"] = Invocation{ID: "replacement", Pane: "new-pane"}
	launch = Restore(reg)
	if confirmed, err := launch.RecordPromptResult("lead", "replacement", "new-pane", PromptBootstrap, ReceiptUnconfirmed); err != nil || !confirmed {
		t.Fatalf("member's confirmation after an unconfirmed replacement prompt = %t, %v", confirmed, err)
	}
}

func TestRecordPromptResultRejectsPendingAndUnknownKind(t *testing.T) {
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{"lead": {ID: "first", Pane: "pane"}}})
	if confirmed, err := launch.RecordPromptResult("lead", "first", "pane", PromptBootstrap, ReceiptPending); err == nil || confirmed {
		t.Errorf("pending result = %t, %v", confirmed, err)
	}
	if confirmed, err := launch.RecordPromptResult("lead", "first", "pane", 0, ReceiptConfirmed); err == nil || confirmed {
		t.Errorf("unknown prompt kind = %t, %v", confirmed, err)
	}
	if got := launch.Registration().Bootstrap; len(got) != 0 {
		t.Fatalf("invalid reports changed bootstrap history: %+v", got)
	}
}
