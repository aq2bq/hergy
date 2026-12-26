package web

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/scaffold"
	"github.com/aq2bq/hergy/internal/settings/profilecheck"
	"github.com/aq2bq/hergy/internal/settings/profileyaml"
)

func TestKindsIsTheChoiceAScreenOffers(t *testing.T) {
	f := newFixture(t)
	kinds := f.islandOf(t, f.server(t), "/profiles").KindChoices
	if !slices.Equal(kinds, agentcli.KindChoices()) || len(kinds) == 0 {
		t.Fatalf("profile choices = %+v, want the integrated kinds in order", kinds)
	}
	seen := map[string]bool{}
	for _, choice := range kinds {
		kind := choice.Name
		if seen[kind] {
			t.Errorf("%q is offered twice", kind)
		}
		seen[kind] = true
		text := fmt.Sprintf("version: 1\nprofiles:\n  sample:\n    kind: %q\n", kind)
		if _, err := profileyaml.ParseProfiles(text, "profiles.yaml"); err != nil {
			t.Errorf("%q is not a name a profile may hold: %v", kind, err)
		}
	}
	if !seen[scaffold.ProfileKind] {
		t.Errorf("the starter profile kind %q is not offered", scaffold.ProfileKind)
	}
	for _, kind := range []string{"gemini", "pi"} {
		if seen[kind] || p2KindClass(kind) != "" {
			t.Errorf("custom kind %q appears as a colored editor choice", kind)
		}
	}
}

func TestAssignmentChoicesKeepAProfileWithAnUnreadableKind(t *testing.T) {
	options := p2GroupOptions([]p2Option{{Name: "needs-kind"}})
	if len(options) != 1 || options[0].Kind != "" || !slices.Equal(options[0].Names, []string{"needs-kind"}) {
		t.Fatalf("assignment options = %+v, want the profile under an empty kind", options)
	}
}

// TestDriverRegistrationFeedsProfileChecksChoicesAndPrompt exercises each
// registration through Settings, the editor choices, and a member's start.
func TestDriverRegistrationFeedsProfileChecksChoicesAndPrompt(t *testing.T) {
	f := newFixture(t)
	kinds := f.islandOf(t, f.server(t), "/profiles").KindChoices
	for _, choice := range agentcli.KindChoices() {
		kind := choice.Name
		t.Run(kind, func(t *testing.T) {
			if !slices.Contains(kinds, choice) {
				t.Fatalf("profile editor omitted registered kind %q", kind)
			}
			settings := fmt.Sprintf("version: 1\nprofiles:\n  coder:\n    kind: %q\n    args: [--sample]\n    env: {MODE: sample}\n  planner:\n    kind: %q\n", kind, kind)
			f.write(t, "profiles.yaml", settings)
			if _, problems := profilecheck.ReadAll(settings, "profiles.yaml", agentcli.ProfileRules{}); len(problems) != 0 {
				t.Fatalf("profile check = %+v", problems)
			}
			cat := f.catalog()
			def, err := cat.Template("demo", "")
			if err != nil {
				t.Fatal(err)
			}
			resolved, err := app.BuildResolved(cat, cat.Base(), def, "demo")
			if err != nil {
				t.Fatal(err)
			}
			lead, err := resolved.Member("lead")
			if err != nil {
				t.Fatal(err)
			}
			if lead.Kind.String() != kind || !slices.Equal(lead.Args, []string{"--sample"}) || lead.Env["MODE"] != "sample" {
				t.Errorf("configured values did not reach the member's start: %+v", lead)
			}
			if !strings.Contains(lead.Prompt, "lead は最初に動く。") {
				t.Errorf("the member's role is missing from the assembled prompt")
			}
		})
	}
}
