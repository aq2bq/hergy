package turntaking

import (
	"cmp"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// ActivityPane identifies the agent and pane observed for a roster member.
type ActivityPane struct {
	Member string
	Agent  string
	Pane   staffing.PaneRef
}

// HumanQuestion identifies the kind of input requested from the human.
type HumanQuestion uint8

// Question kinds correspond to reading and displaying different input.
const (
	NoHumanQuestion HumanQuestion = iota
	PermissionQuestion
	TurnQuestion
)

// HumanResponse says who is waiting for input, where, and what kind it is.
type HumanResponse struct {
	ActivityPane
	Question HumanQuestion
	sequence int
}

// HumanResponses carries the answer targets and the time used on a stalled tile.
type HumanResponses struct {
	Waiting []HumanResponse
	Primary HumanResponse
	Stall   *ActivityStall
	focus   []ActivityPane
}

// ActivityStall holds the latest observed time among the stalled team instance's crew.
type ActivityStall struct{ Latest time.Time }

// Responses selects the crew members who need answers in roster order. The
// legacy team instance question reads the first pane with the named node, while the
// individual questions use the current pane of each waiting member.
func (j ActivityJudgement) Responses(members []ActivityObservation, panes []ActivityPane, orderedTemplate bool) HumanResponses {
	var responses HumanResponses
	if j.state == Stalled {
		responses.Stall = &ActivityStall{}
	}
	for _, member := range members {
		if !member.Crew {
			continue
		}
		pane := member.Pane
		if pane.Agent != "" && (member.Blocked || member.Stopped || member.Working) {
			responses.focus = append(responses.focus, pane)
		}
		if responses.Stall != nil && (member.Blocked || member.Stopped) && !member.SeenAt.IsZero() && (responses.Stall.Latest.IsZero() || member.SeenAt.After(responses.Stall.Latest)) {
			responses.Stall.Latest = member.SeenAt
		}
		switch {
		case member.Blocked:
			responses.Waiting = append(responses.Waiting, HumanResponse{ActivityPane: pane, Question: PermissionQuestion, sequence: member.Sequence})
		case j.HandedOver(member):
			responses.Waiting = append(responses.Waiting, HumanResponse{ActivityPane: pane, Question: TurnQuestion, sequence: member.Sequence})
		}
	}
	if !orderedTemplate {
		slices.SortStableFunc(responses.Waiting, func(a, b HumanResponse) int {
			if order := cmp.Compare(b.sequence, a.sequence); order != 0 {
				return order
			}
			return cmp.Compare(a.Member, b.Member)
		})
	}
	switch j.state {
	case WaitingAnswer:
		responses.Primary.Question = PermissionQuestion
	case WaitingTurn:
		responses.Primary.Question = TurnQuestion
	default:
		return responses
	}
	if j.hasMember {
		for _, pane := range panes {
			if pane.Member == j.member && pane.Agent != "" {
				responses.Primary.ActivityPane = pane
				break
			}
		}
	}
	return responses
}

// Focus resolves the existing Activity focus command for any live crew member.
func (r HumanResponses) Focus(agent string) (ActivityPane, bool) {
	for _, pane := range r.focus {
		if pane.Agent == agent {
			return pane, true
		}
	}
	return ActivityPane{}, false
}

// WaitingFor returns the response already selected for this roster member.
func (r HumanResponses) WaitingFor(member string) (HumanResponse, bool) {
	for _, waiting := range r.Waiting {
		if waiting.Member == member {
			return waiting, true
		}
	}
	return HumanResponse{}, false
}

// ActivityState is the effect of readiness on activity for a known live agent.
// Unrecognised statuses count as stopped here.
//
//hergy:observation JudgeActivity ActivityJudgement.Responses for choosing and ordering members by activity
type ActivityState uint8

// Live activity groups Working, permission waits, and all other readings.
const (
	ActivityStopped ActivityState = iota
	ActivityWorking
	ActivityBlocked
)

// ActivityState interprets readiness once an agent is known to be live.
func (r Readiness) ActivityState() ActivityState {
	switch r {
	case Working:
		return ActivityWorking
	case WaitingForPermission:
		return ActivityBlocked
	default:
		return ActivityStopped
	}
}
