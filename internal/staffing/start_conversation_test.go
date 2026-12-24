package staffing

import (
	"errors"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestStartConversationSeparatesSelectionStorageAndPermissionToStart(t *testing.T) {
	kind := agentkind.FromProfile("codex")
	saved := ConversationKey{Agent: "codex", Kind: "id", Value: "last"}
	fresh := ConversationSelection{}
	override := ConversationSelection{Ref: "chosen"}
	for _, tc := range []struct {
		name                string
		previous            ConversationKey
		recorded, supported bool
		selection           *ConversationSelection
		want                StartConversationReason
		allowed, blocked    bool
	}{
		{"fresh is explicit", saved, true, true, &fresh, FreshRequested, true, false},
		{"unsupported", saved, true, false, nil, ResumeUnsupported, false, false},
		{"no record", saved, false, true, nil, NoPreviousConversation, false, true},
		{"empty old reference", ConversationKey{}, true, true, nil, NoConversationRef, false, true},
		{"different agent", ConversationKey{Agent: "custom", Value: "last"}, true, true, nil, ConversationKindChanged, false, false},
		{"selected saved", saved, true, true, nil, NoStartConversationReason, true, false},
		{"selected override", ConversationKey{}, false, true, &override, NoStartConversationReason, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ChooseStartConversation(kind, tc.supported, tc.previous, tc.recorded, tc.selection)
			if got.Reason() != tc.want || got.AllowsStart() != tc.allowed || got.Blocked() != tc.blocked {
				t.Fatalf("choice = %+v", got)
			}
			ref, selected, needed := got.ResumeLookupTarget()
			if selected != (tc.want == NoStartConversationReason) || needed != (selected || tc.blocked) {
				t.Fatalf("lookup = %q, %t, %t", ref, selected, needed)
			}
		})
	}
	choice := ChooseStartConversation(kind, true, saved, true, nil)
	if key, ok := choice.Selected(); key != saved || !ok {
		t.Fatalf("selected native conversation = %+v, %t", key, ok)
	}
	missing := choice.WithStorage(ObserveConversationStorage("last", false, nil))
	failed := choice.WithStorage(ObserveConversationStorage("last", false, errors.New("read failed")))
	stored := choice.WithStorage(ObserveConversationStorage("last", true, nil))
	if missing.Reason() != ConversationNotStored || failed.Reason() != ConversationReadFailedAtStart || !stored.AllowsStart() {
		t.Fatalf("storage decisions = %+v / %+v / %+v", missing, failed, stored)
	}
	if got := StartResumeBlocked([]StartConversation{stored, missing}); got != ResumeChoiceBlocked {
		t.Errorf("one unresolved member should block resume, got %v", got)
	}
	if got := StartResumeBlocked(nil); got != ResumeNoStart {
		t.Errorf("no member has a usable decision, got %v", got)
	}
	if got := StartResumeBlocked([]StartConversation{stored}); got != ResumeNotBlocked {
		t.Errorf("usable recorded conversation blocks resume: %v", got)
	}
	if !fresh.ConflictsWith(override) || fresh.ConflictsWith(ConversationSelection{}) {
		t.Fatal("explicit fresh and resume selection were not distinguished")
	}
}

func TestResumeAlternativesKeepTheSameKindAndCandidateOrder(t *testing.T) {
	kind := agentkind.FromProfile("codex")
	previous := []ConversationKey{
		{Agent: "other", Value: "foreign"}, {Agent: "codex", Value: "last"},
		{Agent: "codex", Value: "missing"}, {Agent: "codex", Value: "last"},
	}
	refs := ResumeCandidates(kind, previous, "chosen", true)
	if !slices.Equal(refs, []ConversationRef{"chosen", "last", "missing"}) {
		t.Fatalf("candidates = %q", refs)
	}
	if got := StoredResumeAlternatives(refs, map[string]bool{"chosen": true, "last": true}, "chosen"); !slices.Equal(got, []string{"last"}) {
		t.Fatalf("alternatives = %q, want last", got)
	}
}
