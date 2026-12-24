package display

import (
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

// MemberResume is the launch-plan presentation of a checked conversation.
type MemberResume struct {
	Name         string
	Alternatives []string
	choice       staffing.StartConversation
}

// NewMemberResume renders alternative commands when the choice still needs input.
func NewMemberResume(member, short, command string, choice staffing.StartConversation, alternatives []string) MemberResume {
	result := MemberResume{Name: member, choice: choice}
	if _, selected := choice.Selected(); !selected {
		for _, id := range alternatives {
			result.Alternatives = append(result.Alternatives, resumeAlternative(command, short, id))
		}
	}
	return result
}

// Choice provides the checked Staffing result used by launch assembly.
func (m MemberResume) Choice() staffing.StartConversation { return m.choice }

// Description describes the launch decision, including the checked ID.
func (m MemberResume) Description() string {
	choice := m.choice
	conversation, selected := choice.Selected()
	if selected {
		return resumeWithID(i18n.T("up.resume.resume"), conversation.Value)
	}
	reason := startConversationReasonText(choice.Reason())
	if choice.Blocked() {
		return resumeWithID(reason, conversation.Value)
	}
	return i18n.Tf("up.resume.start_fresh", reason)
}

func startConversationReasonText(reason staffing.StartConversationReason) string {
	switch reason {
	case staffing.FreshRequested:
		return "--fresh"
	case staffing.ResumeUnsupported:
		return i18n.T("up.resume.kind_unsupported")
	case staffing.NoPreviousConversation:
		return i18n.T("up.resume.no_member_record")
	case staffing.NoConversationRef:
		return i18n.T("up.resume.no_session_reference")
	case staffing.ConversationKindChanged:
		return i18n.T("up.resume.kind_changed")
	case staffing.ConversationNotStored:
		return i18n.T("up.resume.not_in_storage")
	case staffing.ConversationReadFailedAtStart:
		return i18n.T("up.resume.storage_unavailable")
	default:
		return "[[up.resume.]]"
	}
}

// ResumeBlockError renders the team-level resume refusal, if one applies.
func ResumeBlockError(reason staffing.StartResumeBlock) error {
	switch reason {
	case staffing.ResumeChoiceBlocked:
		return i18n.Errorf("up.resume.blocked")
	case staffing.ResumeNoStart:
		return i18n.Errorf("up.resume.none")
	default:
		return nil
	}
}

func resumeWithID(reason, id string) string {
	if id == "" {
		return reason
	}
	return reason + " (" + id + ")"
}

func resumeAlternative(command, member, id string) string {
	option := "--resume-from '" + strings.ReplaceAll(member+"="+id, "'", `'\''`) + "'"
	if command == "" {
		return option
	}
	return command + " " + option
}
