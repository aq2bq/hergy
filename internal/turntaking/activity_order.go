package turntaking

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// ActivityCard is one team instance's ordering information.
type ActivityCard struct {
	Name    string
	State   InstanceActivity
	Elapsed time.Duration
}

// ActivityCards contains the complete list of team instances to draw.
type ActivityCards []ActivityCard

// ActivityOrder carries a team instance's original position and priority on the board.
type ActivityOrder struct {
	Index     int
	BoardRank int
}

// Order returns the team instances in Activity list order and gives each team instance its board
// priority. Cards with the same priority use the browser's name collation.
func (cards ActivityCards) Order() []ActivityOrder {
	out := make([]ActivityOrder, len(cards))
	for i, card := range cards {
		out[i] = ActivityOrder{Index: i, BoardRank: card.State.boardRank()}
	}
	slices.SortStableFunc(out, func(a, b ActivityOrder) int {
		left, right := cards[a.Index], cards[b.Index]
		if d := cmp.Compare(left.State.activityGroup(), right.State.activityGroup()); d != 0 {
			return d
		}
		if d := cmp.Compare(right.orderingElapsed(), left.orderingElapsed()); d != 0 {
			return d
		}
		if d := cmp.Compare(a.BoardRank, b.BoardRank); d != 0 {
			return d
		}
		return strings.Compare(left.Name, right.Name)
	})
	return out
}

func (card ActivityCard) orderingElapsed() time.Duration {
	if card.State == WaitingForTeam {
		return 0
	}
	return card.Elapsed
}

func (state InstanceActivity) activityGroup() int {
	switch state {
	case WaitingAnswer, WaitingTurn:
		return 0
	case Stalled:
		return 1
	case TeamWorking, WaitingForTeam:
		return 2
	}
	return 2
}

func (state InstanceActivity) boardRank() int {
	switch state {
	case WaitingAnswer:
		return 0
	case WaitingTurn:
		return 1
	case Stalled:
		return 2
	case TeamWorking, WaitingForTeam:
		return 3
	}
	return 3
}
