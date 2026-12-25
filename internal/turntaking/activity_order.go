package turntaking

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// ActivityOrder describes the two existing orders for a team activity reading.
type ActivityOrder uint8

// The Activity list orders by wait duration. The board uses state and name.
const (
	ActivityListOrder ActivityOrder = iota
	ActivityBoardOrder
)

// ActivityCard is one team's ordering information.
type ActivityCard struct {
	Name    string
	State   TeamActivity
	Elapsed time.Duration
}

// ActivityCards contains the complete list of teams to draw.
type ActivityCards []ActivityCard

// Ordered returns the teams in the order chosen for the requesting surface.
func (cards ActivityCards) Ordered(order ActivityOrder) ActivityCards {
	out := slices.Clone(cards)
	if order == ActivityBoardOrder {
		slices.SortStableFunc(out, compareBoardCards)
	} else {
		slices.SortStableFunc(out, compareActivityList)
	}
	return out
}

func compareActivityList(a, b ActivityCard) int {
	if d := cmp.Compare(a.State.activityGroup(), b.State.activityGroup()); d != 0 {
		return d
	}
	if d := cmp.Compare(b.Elapsed, a.Elapsed); d != 0 {
		return d
	}
	if d := cmp.Compare(a.State.boardRank(), b.State.boardRank()); d != 0 {
		return d
	}
	return strings.Compare(a.Name, b.Name)
}

func compareBoardCards(a, b ActivityCard) int {
	if d := cmp.Compare(a.State.boardRank(), b.State.boardRank()); d != 0 {
		return d
	}
	return strings.Compare(boardNameOrder.Replace(a.Name), boardNameOrder.Replace(b.Name))
}

// Valid team names use lower-case letters, digits, underscores and hyphens.
// The former browser collation put underscores before hyphens, both before digits.
var boardNameOrder = strings.NewReplacer("_", "\x01", "-", "\x02")

func (state TeamActivity) activityGroup() int {
	switch state {
	case WaitingAnswer, WaitingTurn:
		return 0
	case Stalled:
		return 1
	case TeamWorking:
		return 2
	}
	return 2
}

func (state TeamActivity) boardRank() int {
	switch state {
	case WaitingAnswer:
		return 0
	case WaitingTurn:
		return 1
	case Stalled:
		return 2
	case TeamWorking:
		return 3
	}
	return 3
}
