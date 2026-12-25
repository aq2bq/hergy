package turntaking

import (
	"slices"
	"testing"
	"time"
)

func TestActivityCardsKeepBothTheBoardAndListOrder(t *testing.T) {
	cards := ActivityCards{
		{Name: "working", State: TeamWorking},
		{Name: "a-z", State: WaitingAnswer, Elapsed: 8 * time.Minute},
		{Name: "later-stop", State: Stalled, Elapsed: time.Minute},
		{Name: "a_zzz", State: WaitingAnswer, Elapsed: 3 * time.Minute},
		{Name: "handoff", State: WaitingTurn, Elapsed: 9 * time.Minute},
		{Name: "z-permission", State: WaitingAnswer, Elapsed: 9 * time.Minute},
		{Name: "older-stop", State: Stalled, Elapsed: 4 * time.Minute},
		{Name: "aa", State: WaitingAnswer, Elapsed: 10 * time.Minute},
		{Name: "a0", State: WaitingAnswer, Elapsed: 3 * time.Minute},
	}
	original := slices.Clone(cards)
	want := []struct {
		name string
		rank int
	}{
		{"aa", 0}, {"z-permission", 0}, {"handoff", 1}, {"a-z", 0}, {"a0", 0}, {"a_zzz", 0},
		{"older-stop", 2}, {"later-stop", 2}, {"working", 3},
	}
	order := cards.Order()
	if len(order) != len(want) {
		t.Fatalf("order = %+v", order)
	}
	for i, choice := range order {
		if name := cards[choice.Index].Name; name != want[i].name || choice.BoardRank != want[i].rank {
			t.Errorf("position %d = %q with rank %d, want %q with rank %d", i, name, choice.BoardRank, want[i].name, want[i].rank)
		}
	}
	if !slices.Equal(cards, original) {
		t.Fatal("ordering changed the underlying reading")
	}
}
