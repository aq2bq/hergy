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
	if got := ConversationConflict(current, []ConversationUse{other}, nil, 0); got != "" {
		t.Fatalf("disjoint periods: %s", got)
	}
	if got := ConversationConflict(current, []ConversationUse{other}, nil, time.Second); got != ConversationOverlap {
		t.Fatalf("different owners in the same timestamp: %s", got)
	}
	other.Owner = current.Owner
	if got := ConversationConflict(current, []ConversationUse{other}, nil, time.Second); got != "" {
		t.Fatalf("same owner: %s", got)
	}
	other.Owner.Worker = true
	other.Key.Kind = "alternate"
	if got := ConversationConflict(current, []ConversationUse{other}, nil, time.Second); got != "" {
		t.Fatalf("different native namespaces: %s", got)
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
		t.Fatalf("competing history without boundaries: %s", got)
	}
	other.Start = current.End.Add(time.Second)
	if got := ConversationConflict(current, []ConversationUse{other}, nil, 0); got != "" {
		t.Fatalf("incomplete history starting after the candidate: %s", got)
	}
	damage := ConversationDamage{Start: other.Start, End: other.Start, Bounded: true}
	if got := ConversationConflict(current, nil, []ConversationDamage{damage}, 0); got != "" {
		t.Fatalf("unidentified damage outside the candidate: %s", got)
	}
	damage.Key = current.Key
	if got := ConversationConflict(current, nil, []ConversationDamage{damage}, 0); got != ConversationOverlapUnchecked {
		t.Fatalf("damaged reference to this conversation: %s", got)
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
		t.Fatalf("touching boundary: %s", reason)
	}
	right.Start = right.Start.Add(time.Millisecond)
	if reason := ConversationConflict(left, []ConversationUse{right}, nil, 0); reason != "" {
		t.Fatalf("separate windows: %s", reason)
	}
}
