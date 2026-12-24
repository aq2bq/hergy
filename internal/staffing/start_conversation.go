package staffing

import (
	"slices"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

// StartConversationReason explains why a launch will start fresh or cannot resume.
type StartConversationReason string

// Reasons distinguish an explicit fresh start from an unavailable conversation.
const (
	FreshRequested                StartConversationReason = "fresh"
	ResumeUnsupported             StartConversationReason = "kind_unsupported"
	NoPreviousConversation        StartConversationReason = "no_member_record"
	NoConversationRef             StartConversationReason = "no_session_reference"
	ConversationKindChanged       StartConversationReason = "kind_changed"
	ConversationNotStored         StartConversationReason = "not_in_storage"
	ConversationReadFailedAtStart StartConversationReason = "storage_unavailable"
)

// StartConversation is the selected conversation or the reason it cannot be used.
type StartConversation struct {
	key    ConversationKey
	reason StartConversationReason
}

// ChooseStartConversation chooses from the last saved conversation or the
// human's explicit selection. A supplied empty selection starts fresh.
func ChooseStartConversation(kind agentkind.Kind, canResume bool, previous ConversationKey, recorded bool, override *ConversationSelection) StartConversation {
	if override != nil && override.Ref == "" {
		return StartConversation{reason: FreshRequested}
	}
	if !canResume {
		return StartConversation{reason: ResumeUnsupported}
	}
	if override != nil {
		return StartConversation{key: ConversationKey{Agent: kind.String(), Kind: "id", Value: string(override.Ref)}}
	}
	switch {
	case !recorded:
		return StartConversation{reason: NoPreviousConversation}
	case previous.Value == "":
		return StartConversation{reason: NoConversationRef}
	case agentkind.FromRecord(previous.Agent) != kind:
		return StartConversation{reason: ConversationKindChanged}
	default:
		return StartConversation{key: previous}
	}
}

// Selected returns the native conversation when it can be used to start.
func (c StartConversation) Selected() (ConversationKey, bool) {
	return c.key, c.reason == "" && c.key.Value != ""
}

// Reason reports why the selection did not resolve to a conversation.
func (c StartConversation) Reason() StartConversationReason { return c.reason }

// Blocked reports whether the human must choose another conversation or start fresh.
func (c StartConversation) Blocked() bool {
	switch c.reason {
	case NoPreviousConversation, NoConversationRef, ConversationNotStored, ConversationReadFailedAtStart:
		return true
	case FreshRequested, ResumeUnsupported, ConversationKindChanged:
		return false
	}
	return false
}

// AllowsStart reports whether the launch has an explicit fresh choice or a resume target.
func (c StartConversation) AllowsStart() bool {
	_, selected := c.Selected()
	return selected || c.reason == FreshRequested
}

// WithStorage applies the storage observation to the selected conversation.
func (c StartConversation) WithStorage(check ConversationCheck) StartConversation {
	if _, selected := c.Selected(); !selected {
		return c
	}
	switch {
	case check.Ref() != ConversationRef(c.key.Value) || check.Storage() == ConversationReadFailed:
		c.reason = ConversationReadFailedAtStart
	case !check.Stored():
		c.reason = ConversationNotStored
	}
	return c
}

// ResumeCandidates keeps the first occurrence of each conversation of this
// agent kind. The selected conversation can share the same storage read.
func ResumeCandidates(kind agentkind.Kind, prior []ConversationKey, selected ConversationRef, checkSelected bool) []ConversationRef {
	var candidates []ConversationRef
	if checkSelected {
		candidates = append(candidates, selected)
	}
	for _, key := range prior {
		if id := ConversationRef(key.Value); id != selected && agentkind.FromRecord(key.Agent) == kind && !slices.Contains(candidates, id) {
			candidates = append(candidates, id)
		}
	}
	return candidates
}

// ResumeLookupTarget is the conversation to check and whether there is still
// a choice to resolve using the saved alternatives.
func (c StartConversation) ResumeLookupTarget() (ref ConversationRef, checkSelected, needed bool) {
	key, selected := c.Selected()
	return ConversationRef(key.Value), selected, selected || c.Blocked()
}

// ConflictsWith reports incompatible requests to start fresh and to resume.
func (s ConversationSelection) ConflictsWith(other ConversationSelection) bool {
	return (s.Ref == "") != (other.Ref == "")
}

// ObserveConversationStorage classifies a native lookup. A positive result
// still establishes that conversation's presence when another read failed.
func ObserveConversationStorage(ref ConversationRef, found bool, err error) ConversationCheck {
	switch {
	case found:
		return CheckConversation(ref, ConversationStored)
	case err != nil:
		return CheckConversation(ref, ConversationReadFailed)
	default:
		return CheckConversation(ref, ConversationMissing)
	}
}

// StoredResumeAlternatives keeps the available alternatives in candidate order.
func StoredResumeAlternatives(candidates []ConversationRef, found map[string]bool, selected ConversationRef) []string {
	var alternatives []string
	for _, ref := range candidates {
		if ref != selected && found[string(ref)] {
			alternatives = append(alternatives, string(ref))
		}
	}
	return alternatives
}

// StartResumeBlock is the reason the team's resume plan cannot run.
type StartResumeBlock string

// A member can block the plan, or the plan may contain no usable choice.
const (
	ResumeChoiceBlocked StartResumeBlock = "blocked"
	ResumeNoStart       StartResumeBlock = "none"
)

// StartResumeBlocked requires at least one explicit fresh or selected start,
// and no unresolved choice that needs human input.
func StartResumeBlocked(choices []StartConversation) StartResumeBlock {
	var canStart bool
	for _, choice := range choices {
		if choice.Blocked() {
			return ResumeChoiceBlocked
		}
		canStart = canStart || choice.AllowsStart()
	}
	if !canStart {
		return ResumeNoStart
	}
	return ""
}
