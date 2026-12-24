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
	reason := choice.Reason()
	if choice.Blocked() {
		return resumeWithID(i18n.T("up.resume."+string(reason)), conversation.Value)
	}
	if reason == staffing.FreshRequested {
		return i18n.Tf("up.resume.start_fresh", "--fresh")
	}
	return i18n.Tf("up.resume.start_fresh", i18n.T("up.resume."+string(reason)))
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
