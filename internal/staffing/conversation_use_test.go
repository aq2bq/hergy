package staffing

import (
	"testing"
	"time"
)

func TestConversationConflictUsesOnlyCompetingNativeConversations(t *testing.T) {
	start := time.Unix(10, 100)
	current := ConversationUse{
		Key:   ConversationKey{Agent: "agent", Kind: "native", Value: "first"},
		Owner: ConversationOwnerInference{Team: "team", Generation: "first", Agent: "lead"},
		Start: start, End: start.Add(100), Complete: true,
	}
	other := current
	other.Owner.Generation = "second"
	other.Start = start.Add(200)
	other.End = start.Add(300)
	if got := ConversationConflict(current, []ConversationUse{other}, nil, 0); got != NoConversationConflict {
		t.Fatalf("disjoint periods: %v", got)
	}
	if got := ConversationConflict(current, []ConversationUse{other}, nil, time.Second); got != ConversationOverlap {
		t.Fatalf("different owners in the same timestamp: %v", got)
	}
	other.Owner = current.Owner
	if got := ConversationConflict(current, []ConversationUse{other}, nil, time.Second); got != NoConversationConflict {
		t.Fatalf("same owner: %v", got)
	}
	other.Owner.Worker = true
	other.Key.Kind = "alternate"
	if got := ConversationConflict(current, []ConversationUse{other}, nil, time.Second); got != NoConversationConflict {
		t.Fatalf("different native namespaces: %v", got)
	}
}

func TestConversationConflictDistinguishesUnboundedHistory(t *testing.T) {
	start := time.Unix(10, 0)
	current := ConversationUse{
		Key: ConversationKey{Value: "first"}, Owner: ConversationOwnerInference{Generation: "first"},
		Start: start, End: start.Add(time.Second), Complete: true,
	}
	other := ConversationUse{Key: current.Key, Owner: ConversationOwnerInference{Generation: "second"}}
	if got := ConversationConflict(current, []ConversationUse{other}, nil, 0); got != ConversationOverlapUnchecked {
		t.Fatalf("competing history without boundaries: %v", got)
	}
	other.Start = current.End.Add(time.Second)
	if got := ConversationConflict(current, []ConversationUse{other}, nil, 0); got != NoConversationConflict {
		t.Fatalf("incomplete history starting after the candidate: %v", got)
	}
	damage := ConversationDamage{Start: other.Start, End: other.Start, Bounded: true}
	if got := ConversationConflict(current, nil, []ConversationDamage{damage}, 0); got != NoConversationConflict {
		t.Fatalf("unidentified damage outside the candidate: %v", got)
	}
	damage.Key = current.Key
	if got := ConversationConflict(current, nil, []ConversationDamage{damage}, 0); got != ConversationOverlapUnchecked {
		t.Fatalf("damaged reference to this conversation: %v", got)
	}
}

func TestWindowOverlapIncludesATouchingBoundary(t *testing.T) {
	at := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	left := ConversationUse{
		Key: ConversationKey{Value: "conversation"}, Owner: ConversationOwnerInference{Generation: "first"},
		Start: at, End: at.Add(time.Second), Complete: true,
	}
	right := ConversationUse{
		Key: left.Key, Owner: ConversationOwnerInference{Generation: "second"},
		Start: left.End, End: at.Add(2 * time.Second), Complete: true,
	}
	if reason := ConversationConflict(left, []ConversationUse{right}, nil, 0); reason != ConversationOverlap {
		t.Fatalf("touching boundary: %v", reason)
	}
	right.Start = right.Start.Add(time.Millisecond)
	if reason := ConversationConflict(left, []ConversationUse{right}, nil, 0); reason != NoConversationConflict {
		t.Fatalf("separate windows: %v", reason)
	}
}
