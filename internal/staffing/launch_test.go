package staffing

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestReplacementCleanupOwnsOldPaneWithoutAcceptingOldHookOrTell(t *testing.T) {
	kind := agentkind.FromProfile("codex")
	l := Restore(Registration{
		Ref: "run", Invocations: map[string]Invocation{
			"demo-lead": {ID: "old", Label: "demo-lead", Kind: kind, Pane: "old-pane", Window: "window"},
		},
	})
	old, _ := l.Agent("demo-lead")
	request, requestErr := l.RequestReplacement(old.Ref, "")
	if requestErr != nil || !request.Valid() {
		t.Fatal("no request for the registered invocation")
	}
	start, err := l.BeginReplacement(request, "new", kind)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.BeginReplacement(request, "second", kind); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("used request accepted: %v", err)
	}
	start.Resume.Ref = "chosen"
	if err := l.Place(start, "window", "new-pane", ""); err != nil {
		t.Fatal(err)
	}
	current, _ := l.Agent("demo-lead")
	if _, err := l.RequestReplacement(current.Ref, ""); !errors.Is(err, ErrRunChanged) {
		t.Fatal("started another exchange while the previous pane was still owned")
	}
	if panes := l.PlanDown().Panes(); len(panes) != 2 || !slices.Contains(panes, "old-pane") || !slices.Contains(panes, "new-pane") {
		t.Fatalf("down during replacement owns %v", panes)
	}
	result, err := l.ReplacementClosed(current.Ref, CloseRefused)
	if err != nil || !result.Valid() || result.Replacement().Stage != CleanupPending {
		t.Fatalf("lost failed cleanup: %+v %v", result, err)
	}
	if out, ok := l.ResolveTellOrigin("old-pane", []PaneObservation{{Label: "demo-lead", Pane: "old-pane"}}); ok || out.Valid() {
		t.Fatal("retained pane became a sender")
	}
	if panes := l.PlanDown().Panes(); len(panes) != 2 || !slices.Contains(panes, "old-pane") || !slices.Contains(panes, "new-pane") {
		t.Fatalf("down with cleanup pending owns %v", panes)
	}
	stale := TurnDoneSignal{Launch: "run", Label: "demo-lead", ID: "old", Pane: "old-pane"}
	if _, disposition := l.AcceptTurnDone(stale); disposition != DiscardSignal {
		t.Fatal("accepted the retired invocation's hook")
	}
	fresh := TurnDoneSignal{Launch: "run", Label: "demo-lead", ID: "new", Pane: "new-pane"}
	if proof, disposition := l.AcceptTurnDone(fresh); disposition != SignalAccepted || proof.Agent() != current.Ref {
		t.Fatal("did not accept the registered invocation's hook")
	}
	if _, err := l.RequestReplacement(current.Ref, ""); !errors.Is(err, ErrRunChanged) {
		t.Fatal("started another exchange before completing cleanup")
	}
}

func TestRollbackCannotRegisterAnotherLabel(t *testing.T) {
	l := Restore(Registration{Ref: "run",
		Invocations:  map[string]Invocation{"a": {ID: "new", Label: "a", Pane: "new-pane"}},
		Replacements: map[string]Replacement{"a": {Previous: Invocation{ID: "old", Label: "a", Pane: "old-pane"}, Request: "new"}},
	})
	current, _ := l.Invocation("a")
	if _, err := l.RollBack(current, Invocation{ID: "old", Label: "b", Pane: "old-pane"}, CloseRefused, Closed); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("cross-member rollback accepted: %v", err)
	}
	if _, err := l.RollBack(current, Invocation{ID: "different", Label: "a", Pane: "old-pane"}, CloseRefused, Closed); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("mismatched previous invocation accepted: %v", err)
	}
}

func TestHireRefSurvivesReadingAndChangesWithHireTime(t *testing.T) {
	old := Hire{Name: "demo-worker", Time: time.Unix(0, 1)}
	next := old
	next.Time = next.Time.Add(time.Nanosecond)
	if old.Ref() == next.Ref() || old.Ref() != (HireRef{Name: old.Name, At: old.Time.UTC()}) {
		t.Fatal("hire identity is not derived from its saved name and time")
	}
	if (Hire{Name: old.Name}).Ref() != (HireRef{}) {
		t.Fatal("missing time treated as a known hire")
	}
}

func TestWorkerDownPlanCannotFollowSameNameAfterRehire(t *testing.T) {
	old := Hire{Name: "demo-help", Time: time.Unix(0, 10)}
	l := Restore(Registration{Ref: "run", Hires: []Hire{old}})
	plan, ok := l.PlanWorkerDown(old.Name)
	if !ok || !l.OwnsWorkerDown(plan) {
		t.Fatal("current hire did not resolve")
	}
	l.RemoveHire(old.Name)
	newHire := old
	newHire.Time = newHire.Time.Add(time.Nanosecond)
	l.Hire(newHire)
	if err := l.FinishWorkerDown(plan); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("old down removed the later hire: %v", err)
	}
	if got := l.Registration().Hires; len(got) != 1 || got[0].Ref() != newHire.Ref() {
		t.Fatal(got)
	}
}

func TestReplacementCancellationRestoresTheOriginalConversationSelection(t *testing.T) {
	kind := agentkind.FromProfile("codex")
	original := Invocation{ID: "old", Label: "demo-lead", Kind: kind, Pane: "old-pane",
		Conversation: Conversation{Selected: ConversationSelection{Ref: "chosen"}}}
	l := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{original.Label: original}})
	old, _ := l.Agent(original.Label)
	request, _ := l.RequestReplacement(old.Ref, "")
	start, err := l.BeginReplacement(request, "next", kind)
	if err != nil {
		t.Fatal(err)
	}
	projected := original
	projected.Conversation = Conversation{}
	if err := l.Cancel(start, projected); err != nil {
		t.Fatal(err)
	}
	restored, ok := l.Agent(original.Label)
	if !ok || restored != old {
		t.Fatalf("restored = %+v, want %+v", restored, old)
	}
}

func TestAcceptTurnDoneUsesConversationStorageEvidence(t *testing.T) {
	l := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{
		"lead": {ID: "invocation", Label: "lead", Kind: agentkind.FromProfile("codex"), Pane: "pane"},
	}})
	signal := TurnDoneSignal{Launch: "run", ID: "invocation", Label: "lead", Pane: "pane", Source: "codex", Text: "reply"}
	signal.Conversation = CheckConversation("internal", ConversationMissing)
	proof, result := l.AcceptTurnDone(signal)
	if result != InternalThreadSignal || proof.Valid() {
		t.Fatalf("missing conversation returned %v, %+v", result, proof)
	}

	signal.Conversation = CheckConversation("unreadable", ConversationReadFailed)
	proof, result = l.AcceptTurnDone(signal)
	if result != SignalAccepted || !proof.Valid() || proof.Signal().Text != "reply" || proof.Signal().ReportedConversation() != "" {
		t.Fatalf("unreadable storage returned %v, %+v", result, proof)
	}

	signal.Conversation = CheckConversation("stored", ConversationStored)
	proof, result = l.AcceptTurnDone(signal)
	if result != SignalAccepted || !proof.Valid() || proof.Signal().ReportedConversation() != "stored" {
		t.Fatalf("stored conversation returned %v, %+v", result, proof)
	}
}

func TestAcceptTurnDoneRejectsOldInvocationInTheSamePane(t *testing.T) {
	const label = "demo-lead"
	current := Invocation{ID: "current", Label: label, Kind: agentkind.FromProfile("codex"), Pane: "same-pane"}
	launch := Restore(Registration{Ref: "run", Invocations: map[string]Invocation{label: current}})
	signal := TurnDoneSignal{Launch: launch.Ref(), Label: label, ID: current.ID, Pane: current.Pane,
		Source: current.Kind.String(), Text: "reply", Conversation: CheckConversation("conversation", ConversationStored)}
	if accepted, disposition := launch.AcceptTurnDone(signal); disposition != SignalAccepted || !accepted.Valid() {
		t.Fatalf("current invocation returned %v, %+v", disposition, accepted)
	}

	signal.ID = "previous"
	if accepted, disposition := launch.AcceptTurnDone(signal); disposition != DiscardSignal || accepted.Valid() {
		t.Fatalf("old invocation in the current pane returned %v, %+v", disposition, accepted)
	}
}

func TestRequestReplacementProtectsOnlyTheCallingPane(t *testing.T) {
	launch := Restore(Registration{
		Ref: "launch",
		Invocations: map[string]Invocation{
			"demo-lead":  {ID: "lead", Label: "demo-lead", Pane: "member-pane"},
			"demo-turns": {ID: "turns", Label: "demo-turns", Pane: "watcher-pane"},
		},
	})
	agent, exists := launch.Agent("demo-lead")
	if !exists {
		t.Fatal("missing registered member")
	}
	for _, tc := range []struct {
		name   string
		caller PaneRef
		want   error
	}{
		{name: "watcher pane", caller: "watcher-pane"},
		{name: "outside Rex"},
		{name: "target pane is the caller", caller: "member-pane", want: ErrReplacementOwnPane},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request, err := launch.RequestReplacement(agent.Ref, tc.caller)
			if !errors.Is(err, tc.want) || request.Valid() != (tc.want == nil) {
				t.Fatalf("caller %q: request valid = %t, error = %v, want error %v", tc.caller, request.Valid(), err, tc.want)
			}
			if tc.want == nil && request.Agent() != agent.Ref {
				t.Fatalf("request was issued for %+v, want %+v", request.Agent(), agent.Ref)
			}
		})
	}
}
