package settings

import (
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/aq2bq/hergy/internal/domain/name"
)

// EditorChoices supplies the resolved labels in the order the editor offers them.
type EditorChoices struct {
	Roles, Profiles []string
}

// MemberDefaults answers the initial role and profile for a new member.
func (c EditorChoices) MemberDefaults() (role, profile string) {
	if len(c.Roles) != 0 {
		role = c.Roles[0]
	}
	if len(c.Profiles) != 0 {
		profile = c.Profiles[0]
	}
	return role, profile
}

// WorkerProfile picks the first economical profile by name, or the first choice.
func (c EditorChoices) WorkerProfile() string {
	for _, option := range c.Profiles {
		if strings.Contains(option, "haiku") || strings.Contains(option, "mini") || strings.Contains(option, "flash") {
			return option
		}
	}
	_, profile := c.MemberDefaults()
	return profile
}

// NewProfileDraft is the initial document for the profile editor.
func NewProfileDraft(kinds []string) ProfileDraft {
	draft := ProfileDraft{Args: []string{}}
	if len(kinds) != 0 {
		draft.Kind = kinds[0]
	}
	return draft
}

// NewRoleBody is the body of a new role draft.
const NewRoleBody = "## 責務\n"

// MemberEditorConstraints describes the Settings rules that apply while a
// member name is being typed in an unsaved figure.
type MemberEditorConstraints struct {
	Pattern             string
	MemberMax, AgentMax int
	UniqueWithinTeam    bool
}

// MemberConstraints supplies the identifier and uniqueness rules for the editor.
func MemberConstraints() MemberEditorConstraints {
	return MemberEditorConstraints{
		Pattern: name.IdentifierPattern, MemberMax: name.MaxMemberNameLength,
		AgentMax: name.MaxAgentNameLength, UniqueWithinTeam: true,
	}
}

// EditorNames holds the names the user already sees in a draft or list.
type EditorNames []string

// NewMemberName chooses the initial unused name based on the chosen role.
func (names EditorNames) NewMemberName(role string) string {
	if role == "" {
		role = "member"
	}
	return names.numbered(role, 1, 0, nil)
}

// DuplicateProfileName suggests a free name in the visible profile list.
func (names EditorNames) DuplicateProfileName(original string) string {
	return names.numbered(original, 2, 0, nil)
}

// DuplicateRoleName is the role editor's initial suggestion.
func DuplicateRoleName(original string) string { return original + "-2" }

// DuplicateTemplateName uses the first free name fitting the editor's limit.
// If no name fits, the original stays in the draft for the user to edit.
func (names EditorNames) DuplicateTemplateName(original string) string {
	if suggestion := names.numbered(original, 2, 999, func(candidate string) bool {
		return len(utf16.Encode([]rune(candidate))) <= name.MaxNewTemplateOrInstanceNameLength
	}); suggestion != "" {
		return suggestion
	}
	return original
}

// DuplicateMemberName returns a free member name, or an empty name if the
// composed pane label would exceed its limit.
func (names EditorNames) DuplicateMemberName(teamTemplate, original string) string {
	return names.numbered(original, 2, 0, func(candidate string) bool {
		_, err := name.ParseMemberName(candidate)
		return err == nil && len(utf16.Encode([]rune(teamTemplate+"-"+candidate))) <= name.MaxAgentNameLength
	})
}

func (names EditorNames) numbered(base string, start, limit int, valid func(string) bool) string {
	taken := make(map[string]bool, len(names))
	for _, name := range names {
		taken[name] = true
	}
	for n := start; limit == 0 || n <= limit; n++ {
		candidate := base + "-" + strconv.Itoa(n)
		if valid != nil && !valid(candidate) {
			return ""
		}
		if !taken[candidate] {
			return candidate
		}
	}
	return ""
}
