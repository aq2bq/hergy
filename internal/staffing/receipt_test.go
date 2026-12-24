package staffing

import (
	"testing"
)

func TestPreviousDocumentsBelongToTheirReader(t *testing.T) {
	receipt := Receipt{Input: PromptInput{Docs: []RuleText{{Path: "/roles/old.md", Text: "same text"}, {Path: "/agreement.md", Text: ""}}}}
	got := receipt.DocumentTexts()
	if len(got) != 2 || got["/roles/old.md"] != "same text" {
		t.Fatalf("member documents: %+v", got)
	}
	receipt.Input.Docs = nil
	if got := receipt.DocumentTexts(); len(got) != 0 {
		t.Fatalf("empty reading: %+v", got)
	}
}

func TestReceivedPromptKeepsOnlyFingerprintsItActuallyObserved(t *testing.T) {
	old := Receipt{Input: PromptInput{Agent: AgentRef{Member: MemberRef{Name: "lead"}}, Start: "old-argv", Env: "old-env"}}
	fresh := Receipt{Input: PromptInput{Agent: old.Input.Agent, Start: "new-argv", Env: "new-env", Docs: []RuleText{{Path: "rules", Text: "new"}}}}
	for _, tc := range []struct {
		operation          PromptOperation
		wantStart, wantEnv string
	}{
		{PromptInitial, "new-argv", "new-env"},
		{PromptResend, "old-argv", "old-env"},
	} {
		launch := Restore(Registration{Received: []Receipt{old}})
		launch.Receive([]Receipt{fresh}, tc.operation)
		got := launch.ReceivedPrompts()
		if len(got) != 1 || !got[0].KnowsStart() || got[0].Input.Start != tc.wantStart || got[0].Input.Env != tc.wantEnv || got[0].Input.Docs[0].Text != "new" {
			t.Fatalf("receipt for %v = %+v", tc.operation, got)
		}
	}
	legacy := Receipt{Input: PromptInput{Start: "old-argv"}}
	if argv, env := legacy.ChangedStart("new-argv", "new-env"); !argv || env || legacy.KnowsStart() {
		t.Fatalf("legacy receipt classified argv=%t env=%t", argv, env)
	}
}
