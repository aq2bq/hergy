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
		{Name: "a_zzz", State: WaitingAnswer, Elapsed: 2 * time.Minute},
		{Name: "handoff", State: WaitingTurn, Elapsed: 9 * time.Minute},
		{Name: "older-stop", State: Stalled, Elapsed: 4 * time.Minute},
		{Name: "aa", State: WaitingAnswer, Elapsed: 10 * time.Minute},
		{Name: "a0", State: WaitingAnswer, Elapsed: 3 * time.Minute},
	}
	original := slices.Clone(cards)
	for _, test := range []struct {
		order ActivityOrder
		names []string
	}{
		{ActivityListOrder, []string{"aa", "handoff", "a-z", "a0", "a_zzz", "older-stop", "later-stop", "working"}},
		{ActivityBoardOrder, []string{"a_zzz", "a-z", "a0", "aa", "handoff", "later-stop", "older-stop", "working"}},
	} {
		var got []string
		for _, team := range cards.Ordered(test.order) {
			got = append(got, team.Name)
		}
		if !slices.Equal(got, test.names) {
			t.Errorf("order %v = %v, want %v", test.order, got, test.names)
		}
		if !slices.Equal(cards, original) {
			t.Fatal("ordering changed the underlying reading")
		}
	}
}
