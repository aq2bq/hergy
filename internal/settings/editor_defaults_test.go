package settings

import (
	"slices"
	"strings"
	"testing"
)

func TestEditorDefaultsKeepChoiceOrderAndInitialBodies(t *testing.T) {
	choices := EditorChoices{Roles: []string{"lead", "builder"}, Profiles: []string{"fast", "mini-model", "flash-model"}}
	if role, profile := choices.MemberDefaults(); role != "lead" || profile != "fast" {
		t.Fatalf("member defaults = %q, %q", role, profile)
	}
	if choices.WorkerProfile() != "mini-model" || (EditorChoices{Profiles: []string{"fast"}}).WorkerProfile() != "fast" {
		t.Fatal("worker default did not prefer the first economical profile or fall back to the first choice")
	}
	if draft := NewProfileDraft([]string{"first", "second"}); draft.Kind != "first" || !slices.Equal(draft.Args, []string{"--model", ""}) {
		t.Fatalf("new profile draft = %+v", draft)
	}
	if NewRoleBody != "## 責務\n" {
		t.Fatalf("new role body = %q", NewRoleBody)
	}
}

func TestEditorNamesChooseFreeSuffixesAndRespectLimits(t *testing.T) {
	names := EditorNames{"lead-1", "lead-2", "lead-3", "member-1"}
	if names.NewMemberName("lead") != "lead-4" || names.NewMemberName("") != "member-2" {
		t.Fatal("new member ignored the role or an occupied name")
	}
	if names.DuplicateProfileName("lead") != "lead-4" || names.DuplicateDefinitionName("lead") != "lead-4" ||
		names.DuplicateMemberName("demo", "lead") != "lead-4" || DuplicateRoleName("lead") != "lead-2" {
		t.Fatal("copy did not use the editor's expected numbered name")
	}
	taken := EditorNames{"lead-2"}
	if taken.DuplicateProfileName("lead") != "lead-3" || taken.DuplicateDefinitionName("lead") != "lead-3" ||
		taken.DuplicateMemberName("demo", "lead") != "lead-3" {
		t.Fatal("a duplicate reused the suffix for a first creation")
	}
	if original := strings.Repeat("a", 25); names.DuplicateDefinitionName(original) != original {
		t.Fatal("definition duplicate exceeded the length limit")
	}
	if original := strings.Repeat("a", 28); names.DuplicateMemberName("demo", original) != "" {
		t.Fatal("member duplicate exceeded the composed pane name limit")
	}
}

func TestMemberEditorConstraintsMatchTheSettingsIdentifiers(t *testing.T) {
	rule := MemberConstraints()
	if !rule.UniqueWithinTeam || rule.Pattern != "^[a-z][a-z0-9_-]*$" || rule.MemberMax != 32 || rule.AgentMax != 32 {
		t.Fatalf("member editor constraints = %+v", rule)
	}
}
