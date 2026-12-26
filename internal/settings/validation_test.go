package settings

import (
	"reflect"
	"testing"
)

func TestLedgerDistinguishesMembersWorkersAndUnknownNames(t *testing.T) {
	members := []MemberNode{settingMember(t, "lead"), settingMember(t, "peer")}
	workers := []WorkerSlot{settingWorker(t, "lead", "review"), settingWorker(t, "lead", "peer")}
	rule := Ledger{Write: "question add", Members: []string{"lead"}}
	if !rule.Allows("lead") || rule.Allows("peer") || rule.Allows("review") {
		t.Errorf("ledger must allow only lead: %+v", rule)
	}
	for name, want := range map[string]string{
		"lead": "", "peer": "", "review": "error.ledger_worker_name",
		"lead/review": "error.ledger_worker_name", "absent": "error.ledger_no_member",
	} {
		if got := LedgerPartyProblem(members, workers, name); got != want {
			t.Errorf("LedgerPartyProblem(%q) = %q, want %q", name, got, want)
		}
	}
	if !AllowsLedgerWrite("question add") || !AllowsLedgerWrite("question to human") || AllowsLedgerWrite("question to nobody") {
		t.Error("ledger must accept registered writes only")
	}
}

func TestProfileReferencesReportMembersThenWorkerSlots(t *testing.T) {
	lead, peer, extra := settingMember(t, "lead"), settingMember(t, "peer"), settingMember(t, "extra")
	lead.Profile, peer.Profile, extra.Profile = "lead-profile", "available", "extra-profile"
	review, build := settingWorker(t, "lead", "review"), settingWorker(t, "peer", "build")
	build.Profile = "available"
	graph := NewGraph([]MemberNode{lead, peer, extra}, []WorkerSlot{review, build}, nil)
	value := Profile{Kind: "custom-agent_2", Args: []string{"--quiet"}, Env: map[string]string{"TERM": "ansi"}}
	profiles := map[string]Profile{"available": value}
	if got, problem := graph.MemberProfile(1, profiles); !reflect.DeepEqual(got, value) || problem != nil {
		t.Fatalf("MemberProfile(1) = %+v, %+v; want %+v, nil", got, problem, value)
	}
	want := []Problem{
		{Sev: Error, Field: "members[0].profile", Key: "error.no_profile", Args: []any{"members[0]", "lead-profile"}},
		{Sev: Error, Field: "members[2].profile", Key: "error.no_profile", Args: []any{"members[2]", "extra-profile"}},
		{Sev: Error, Field: "workers[0]", Key: "error.workers_no_profile", Args: []any{"workers[0]", "coder"}},
	}
	if got := graph.ProfileProblems(profiles); !reflect.DeepEqual(got, want) {
		t.Fatalf("ProfileProblems() = %+v, want %+v", got, want)
	}
}

func TestProfileDraftCombinesFieldErrorsAndWarnings(t *testing.T) {
	draft := ProfileDraft{
		Name: "coder", Kind: "coder", Args: []string{"--ok", "nul\x00byte"},
		Env: []EnvPair{{Key: "bad key"}, {Key: "MODE"}, {Key: "MODE"}, {Key: "GY_ACTOR"}},
	}
	want := []Problem{
		{Sev: Error, Field: "name", Key: "error.edit_profile_twice", Args: []any{"coder"}},
		{Sev: Warning, Field: "name", Key: "validate.profile_named_after_kind", Args: []any{"coder"}},
		{Sev: Error, Field: "args.1", Key: "error.arg_nul", Args: []any{"profiles.coder.args", 1}},
		{Sev: Error, Field: "env.0.key", Key: "error.not_variable_name", Args: []any{"profiles.coder.env", "bad key"}},
		{Sev: Error, Field: "env.2.key", Key: "error.env_key_twice", Args: []any{"profiles.coder", "MODE"}},
		{Sev: Warning, Field: "env.3.key", Key: "validate.profile_env_actor", Args: []any{"coder"}},
	}
	if got := ProfileDraftProblems(draft, true); !reflect.DeepEqual(got, want) {
		t.Fatalf("ProfileDraftProblems() = %+v, want %+v", got, want)
	}
	invalid := ProfileDraft{Name: "bad name", Kind: "Invalid"}
	want = []Problem{
		{Sev: Error, Field: "name", Key: "error.profile_name_pattern", Args: []any{"profiles.bad name"}},
		{Sev: Error, Field: "kind", Key: "error.not_plain_kind", Args: []any{"profiles.bad name.kind"}},
	}
	if got := ProfileDraftProblems(invalid, true); !reflect.DeepEqual(got, want) {
		t.Fatalf("invalid draft = %+v, want %+v", got, want)
	}
	if got := ProfileDraftProblems(ProfileDraft{Name: "coder", Kind: "custom-agent_2"}, false); len(got) != 0 {
		t.Fatalf("valid draft with a new kind got %+v", got)
	}
}

func TestRoleHeadingAndRuleExclusion(t *testing.T) {
	section := RuleSection{}
	if got := section.SetHeadingLevel(3); got != "error.rules_level_without_heading" || section.Level != 0 {
		t.Fatalf("headingless section: error %q, level %d", got, section.Level)
	}
	section.Heading = "Review"
	if got := section.SetHeadingLevel(4); got != "" || section.Level != 4 {
		t.Fatalf("valid section: error %q, level %d", got, section.Level)
	}
	if got := section.SetHeadingLevel(5); got != "error.rules_level_range" || section.Level != 4 {
		t.Fatalf("invalid level: error %q, level %d", got, section.Level)
	}

	rule := Rule{Text: " \t", OffSince: "2020-02-29"}
	if rule.HasText() || !rule.Included() {
		t.Fatal("whitespace must be empty, and ordinary rules go into the prompt")
	}
	if !rule.SetOffSince("2024-02-29") || rule.OffSince != "" {
		t.Fatalf("included rule kept a date: %q", rule.OffSince)
	}
	excluded := false
	rule.Text, rule.InPrompt = "Review the change.", &excluded
	if !rule.HasText() || rule.Included() {
		t.Fatal("turning off prompt inclusion must keep the rule's text")
	}
	if !rule.SetOffSince("2024-02-29") || rule.OffSince != "2024-02-29" {
		t.Fatalf("excluded rule lost its date: %q", rule.OffSince)
	}
	if rule.SetOffSince("2025-02-29") || rule.OffSince != "2024-02-29" {
		t.Fatalf("invalid date changed the excluded rule: %q", rule.OffSince)
	}
}

func TestTemplateSelectsOverridesAndReportsInvalidSettings(t *testing.T) {
	const valid = "%{role_doc}\n%{docs}"
	for _, tc := range []struct {
		name, teamPrompt, want string
		member                 MemberNode
		source                 PromptTemplateSource
	}{
		{name: "explicit member", teamPrompt: "team", member: MemberNode{Prompt: "member", HasPrompt: true}, want: "member", source: MemberPromptTemplate},
		{name: "explicit empty", teamPrompt: "team", member: MemberNode{HasPrompt: true}, source: MemberPromptTemplate},
		{name: "team template", teamPrompt: "team", want: "team", source: TeamPromptTemplate},
		{name: "default", want: valid, source: DefaultPromptTemplate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, source := tc.member.SelectPromptTemplate(tc.teamPrompt, valid); got != tc.want || source != tc.source {
				t.Errorf("SelectTemplate() = %q, %v; want %q, %v", got, source, tc.want, tc.source)
			}
		})
	}
	for _, tc := range []struct {
		text, member string
		want         *Problem
	}{
		{text: "  ", want: &Problem{Sev: Error, Key: "error.prompt_empty_team"}},
		{text: "", member: "lead", want: &Problem{Sev: Error, Key: "error.prompt_empty_member", Args: []any{"lead"}}},
		{text: valid + "%{spawn}", want: &Problem{Sev: Error, Key: "error.spawn_placeholder_gone"}},
		{text: valid},
	} {
		if got := TemplateProblem(tc.text, tc.member); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("TemplateProblem(%q, %q) = %+v, want %+v", tc.text, tc.member, got, tc.want)
		}
	}
	for text, want := range map[string]string{valid: "", "%{role_doc}": "docs", "": "role_doc"} {
		if got := MissingPromptTemplatePart(text); got != want {
			t.Errorf("MissingPromptTemplatePart(%q) = %q, want %q", text, got, want)
		}
	}
}
