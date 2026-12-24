package staffing

import (
	"testing"
)

func TestPreviousDocumentsBelongToTheirReader(t *testing.T) {
	receipt := Receipt{Docs: []RuleText{{Path: "/roles/old.md", Text: "same text"}, {Path: "/agreement.md", Text: ""}}}
	got := receipt.DocumentTexts()
	if len(got) != 2 || got["/roles/old.md"] != "same text" {
		t.Fatalf("member documents: %+v", got)
	}
	receipt.Docs = nil
	if got := receipt.DocumentTexts(); len(got) != 0 {
		t.Fatalf("empty reading: %+v", got)
	}
}

func TestReceivedPromptKeepsOnlyFingerprintsItActuallyObserved(t *testing.T) {
	old := Receipt{Name: "lead", Start: "old-argv", Env: "old-env"}
	fresh := Receipt{Name: "lead", Start: "new-argv", Env: "new-env", Docs: []RuleText{{Path: "rules", Text: "new"}}}
	for _, tc := range []struct {
		operation          PromptOperation
		wantStart, wantEnv string
	}{
		{ReceivedInNewPane, "new-argv", "new-env"},
		{ReceivedAfterRestart, "new-argv", "old-env"},
		{ReceivedAgain, "old-argv", "old-env"},
	} {
		launch := Restore(Registration{Received: []Receipt{old}})
		launch.Receive([]Receipt{fresh}, tc.operation)
		got := launch.ReceivedPrompts()
		if len(got) != 1 || !got[0].KnowsStart() || got[0].Start != tc.wantStart || got[0].Env != tc.wantEnv || got[0].Docs[0].Text != "new" {
			t.Fatalf("receipt for %v = %+v", tc.operation, got)
		}
	}
	legacy := Receipt{Start: "old-argv"}
	if argv, env := legacy.ChangedStart("new-argv", "new-env"); !argv || env || legacy.KnowsStart() {
		t.Fatalf("legacy receipt classified argv=%t env=%t", argv, env)
	}
}
