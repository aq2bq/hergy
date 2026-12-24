package web

import (
	"fmt"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/ops"
	"github.com/aq2bq/hergy/internal/profile"
	"github.com/aq2bq/hergy/internal/scaffold"
)

func TestKindsIsTheChoiceAScreenOffers(t *testing.T) {
	f := newFixture(t)
	kinds := f.islandOf(t, f.server(t), "/profiles").KindChoices
	if !slices.Equal(kinds, ops.IntegratedAgentKinds()) || len(kinds) == 0 {
		t.Fatalf("profile choices = %q, want the integrated kinds in order", kinds)
	}
	seen := map[string]bool{}
	for _, kind := range kinds {
		if seen[kind] {
			t.Errorf("%q is offered twice", kind)
		}
		seen[kind] = true
		text := fmt.Sprintf("version: 1\nprofiles:\n  sample:\n    kind: %q\n", kind)
		if _, err := profile.ParseProfiles(text, "profiles.yaml"); err != nil {
			t.Errorf("%q is not a name a profile may hold: %v", kind, err)
		}
	}
	if !seen[scaffold.ProfileKind] {
		t.Errorf("the starter profile kind %q is not offered", scaffold.ProfileKind)
	}
	for _, kind := range []string{"gemini", "pi"} {
		if slices.Contains(kinds, kind) || p2KindClass(kind) != "" {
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
