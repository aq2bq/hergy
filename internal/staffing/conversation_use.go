package staffing

import (
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

// ConversationKey scopes a saved conversation to its native agent and kind.
type ConversationKey struct{ Agent, Kind, Value string }

// ChooseReplyConversation prefers the current native ID to the selection
// recorded for this pane. A mismatched kind or a non-ID reference is unusable.
func ChooseReplyConversation(kind agentkind.Kind, reported, selected ConversationKey) ConversationRef {
	for _, ref := range [...]ConversationKey{reported, selected} {
		if ref.Agent == kind.String() && ref.Kind == "id" && ref.Value != "" {
			return ConversationRef(ref.Value)
		}
	}
	return ""
}

// ConversationOwnerInference identifies the attribution a legacy history
// suggests. Old history has no invocation ID proving that attribution.
type ConversationOwnerInference struct {
	Instance, Generation, Agent string
	Worker                      bool
}

// ConversationUse is the saved or observed period attributed to one owner.
type ConversationUse struct {
	Key        ConversationKey
	Owner      ConversationOwnerInference
	Start, End time.Time
	Complete   bool
}

// ConversationDamage records damaged history that may conceal a competing
// use. A zero Key means that the damaged record lost its conversation ID.
type ConversationDamage struct {
	Key        ConversationKey
	Start, End time.Time
	Bounded    bool
}

// ConversationConflictReason explains an unsafe conversation attribution.
type ConversationConflictReason uint8

// A candidate may overlap another owner, or lack enough history to rule it out.
const (
	NoConversationConflict ConversationConflictReason = iota
	ConversationOverlap
	ConversationOverlapUnchecked
	ConversationConflictReasonCount
)

// ConversationConflict checks whether the complete candidate shares a native
// conversation with another owner in a period the transcript could report.
func ConversationConflict(candidate ConversationUse, others []ConversationUse, damage []ConversationDamage, precision time.Duration) ConversationConflictReason {
	uncertain := false
	for _, other := range others {
		if candidate.Key != other.Key || candidate.Owner == other.Owner {
			continue
		}
		if other.Complete {
			if periodsOverlap(candidate.Start, candidate.End, other.Start, other.End, precision) {
				return ConversationOverlap
			}
			continue
		}
		// An incomplete range only rules out reuse if a known endpoint does.
		if (other.Start.IsZero() || !other.Start.Truncate(precision).After(candidate.End.Truncate(precision))) &&
			(other.End.IsZero() || other.End.Before(other.Start) || !other.End.Truncate(precision).Before(candidate.Start.Truncate(precision))) {
			uncertain = true
		}
	}
	for _, broken := range damage {
		if broken.Key == candidate.Key || (broken.Key == (ConversationKey{}) &&
			(!broken.Bounded || periodsOverlap(candidate.Start, candidate.End, broken.Start, broken.End, precision))) {
			uncertain = true
		}
	}
	if uncertain {
		return ConversationOverlapUnchecked
	}
	return NoConversationConflict
}

func periodsOverlap(aStart, aEnd, bStart, bEnd time.Time, precision time.Duration) bool {
	return !aEnd.Truncate(precision).Before(bStart.Truncate(precision)) &&
		!bEnd.Truncate(precision).Before(aStart.Truncate(precision))
}
