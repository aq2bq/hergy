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
