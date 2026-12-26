package check

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/templateyaml"
	"github.com/aq2bq/hergy/internal/source"
)

// memberNode is a member as a turn's end, for the tests that build ops.
func memberNode(name string) settings.NodeID {
	return settings.NodeID{Kind: settings.KindMember, Name: name}
}

// humanNode is the human as a turn's end.
func humanNode() settings.NodeID {
	return settings.NodeID{Kind: settings.KindHuman, Name: "human"}
}

// teamInput is the fixture's demo template, checked in the project's layer.
func teamInput(f *fixture, ops ...settings.TemplateEdit) TemplateInput {
	return TemplateInput{Catalog: f.cat, Name: "demo", Layer: source.LayerLocal, Ops: ops}
}

// overlayOfFixture applies one op to the fixture's saved team.yaml and lays it
// over the catalog, the way Team template does, so a test can ask check.Template the
// same question hergy validate would.
func overlayOfFixture(t *testing.T, f *fixture, ops ...settings.TemplateEdit) *catalog.Catalog {
	t.Helper()
	text, err := os.ReadFile(f.teamPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		out, err := templateyaml.EditYAML(text, f.cat.Display(f.teamPath()), op)
		if err != nil {
			t.Fatalf("EditYAML: %v", err)
		}
		text = out
	}
	return f.cat.With(f.teamPath(), string(text))
}

// TestTeamMatchesTheTemplatesFindings: with no ops, Team template answers exactly what
// check.Template answers, so a screen shows the sentences hergy validate prints
// (X1, V2), and the figure's numbers are the template's own.
func TestTeamMatchesTheTemplatesFindings(t *testing.T) {
	f := newFixture(t)
	f.write(f.teamPath(), "version: 1\ndescription: a team for the test\nmembers:\n"+
		leadMember+specMember+
		"workers:\n  - from: lead\n    purpose: 実装\n    profile: claude\n"+
		"turns:\n  - human -> lead\n  - lead -> human\n  - lead -> spec\n  - spec -> human\n")
	f.roles()

	got := InspectTemplate(teamInput(f))
	want := Template(Input{Catalog: f.cat, Name: "demo", Layer: source.LayerLocal})
	if !slices.Equal(got.Problems, want) {
		t.Errorf("problems = %+v, want check.Template's %+v", got.Problems, want)
	}
	if got.Counts != (TemplateCounts{Members: 2, Workers: 1, Turns: 4}) {
		t.Errorf("counts = %+v, want 2 members, 1 worker, 4 turns", got.Counts)
	}
	wantNodes := []TemplateNode{
		{ID: "human", Kind: "human"},
		{ID: "lead", Kind: "member", Role: "lead"},
		{ID: "spec", Kind: "member", Role: "spec"},
	}
	if !slices.Equal(got.Graph.Nodes, wantNodes) {
		t.Errorf("nodes = %+v, want %+v", got.Graph.Nodes, wantNodes)
	}
	if len(got.Graph.Workers) != 1 || got.Graph.Workers[0].Purpose != "実装" {
		t.Errorf("workers = %+v, want the one worker of lead", got.Graph.Workers)
	}
}

// TestTeamLosesATurnAnOpTookAway: an op that takes a turn away moves the draft's
// turns and leaves the saved turns whole, and the findings are the ones hergy
// validate prints for the draft — the rule that still writes the turn warns
// (1.4.1, 1.6, spec 1.4.4 M2).
func TestTeamLosesATurnAnOpTookAway(t *testing.T) {
	f := newFixture(t)
	// human -> spec keeps spec reached once lead -> spec is taken away (I13a).
	f.template("  - human -> lead\n  - lead -> human\n  - lead -> spec\n  - spec -> human\n  - human -> spec\n")
	f.role("lead", "      - id: PAAF\n        text: 実装は spec に渡す（lead → spec）。\n")
	f.role("spec", "      - id: SPEC-1\n        text: 何かをする。\n")

	op := settings.RemoveEdgeEdit{From: memberNode("lead"), To: memberNode("spec")}
	got := InspectTemplate(teamInput(f, op))

	want := Template(Input{Catalog: overlayOfFixture(t, f, op), Name: "demo", Layer: source.LayerLocal})
	if !slices.Equal(got.Problems, want) {
		t.Errorf("problems = %+v, want check.Template's %+v", got.Problems, want)
	}
	if len(got.Problems) != 0 {
		t.Fatalf("prose created a topology warning: %+v", got.Problems)
	}

	if slices.Contains(got.Graph.Turns, [2]string{"lead", "spec"}) {
		t.Errorf("the draft still holds lead -> spec: %v", got.Graph.Turns)
	}
	if !slices.Contains(got.Graph.SavedTurns, [2]string{"lead", "spec"}) {
		t.Errorf("the saved turns lost lead -> spec: %v", got.Graph.SavedTurns)
	}
	if len(got.Graph.Turns) != 4 || len(got.Graph.SavedTurns) != 5 {
		t.Errorf("turns = %v, savedTurns = %v, want 4 and 5", got.Graph.Turns, got.Graph.SavedTurns)
	}
}

// TestTeamStopsOnATurnTheDraftCannotHold: an op that leaves a member with no
// outgoing turn makes the draft a graph hergy cannot hold, and the findings are
// validate's own error.graph_* sentences, each one stopping the template.
func TestTeamStopsOnATurnTheDraftCannotHold(t *testing.T) {
	f := newFixture(t)
	f.template("  - human -> lead\n  - lead -> human\n  - lead -> spec\n  - spec -> lead\n")
	f.roles()

	op := settings.RemoveEdgeEdit{From: memberNode("lead"), To: humanNode()}
	got := InspectTemplate(teamInput(f, op))

	want := Template(Input{Catalog: overlayOfFixture(t, f, op), Name: "demo", Layer: source.LayerLocal})
	if !slices.Equal(got.Problems, want) {
		t.Fatalf("problems = %+v, want check.Template's %+v", got.Problems, want)
	}
	if len(got.Problems) == 0 {
		t.Fatal("problems = none, want the graph problem the draft made")
	}
	for _, p := range got.Problems {
		if !p.Stops || p.Kind != KindGraph {
			t.Errorf("problem = %+v, want a stopping graph problem", p)
		}
	}
}

// TestTeamStopsOnAnOpTheFileCannotHold: an op that names something the file does
// not hold is one finding that stops, with the op's own sentence, and the figure
// is still the one the saved file holds (the ops did not change it).
func TestTeamStopsOnAnOpTheFileCannotHold(t *testing.T) {
	f := newFixture(t)
	f.template("  - human -> lead\n  - lead -> human\n  - human -> spec\n  - spec -> human\n")
	f.roles()

	got := InspectTemplate(teamInput(f, settings.RemoveEdgeEdit{From: memberNode("lead"), To: memberNode("spec")}))
	want := Finding{Stops: true, Text: i18n.Tf("error.edit_no_turn", "lead -> spec")}
	if len(got.Problems) != 1 || got.Problems[0] != want {
		t.Fatalf("problems = %+v, want the one refusal %+v", got.Problems, want)
	}
	if len(got.Graph.Nodes) != 3 || len(got.Graph.Turns) != 4 {
		t.Errorf("graph = %+v, want the saved figure still drawn", got.Graph)
	}
}

// TestALeftoverSharedAgreementIsOneBreakOnEveryTemplate: while a layer still
// holds the agreement every team template used to share, every template's check carries
// one break with the same sentence the commands stop with; removing the file
// takes the break away (d-31ad, T13 R1).
func TestALeftoverSharedAgreementIsOneBreakOnEveryTemplate(t *testing.T) {
	cat := teamsV2Catalog(t)
	path := filepath.Join(cat.Base().String(), ".hergy", "agreement.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("- 全員が読む。\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	docs := cat.SharedAgreements()
	if len(docs) != 1 {
		t.Fatalf("SharedAgreements() = %v, want the leftover one", docs)
	}
	want := SharedAgreementText(cat, docs)
	for _, name := range []string{"core", "docs", "migrate", "research"} {
		teamTemplate := InspectTemplate(TemplateInput{Catalog: cat, Name: name, Layer: source.LayerLocal})
		found := 0
		for _, finding := range teamTemplate.Problems {
			if finding.Stops && finding.Text == want {
				found++
			}
		}
		if found != 1 {
			t.Errorf("%s carries %d leftover breaks, want one", name, found)
		}
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	teamTemplate := InspectTemplate(TemplateInput{Catalog: cat, Name: "core", Layer: source.LayerLocal})
	for _, finding := range teamTemplate.Problems {
		if finding.Text == want {
			t.Error("the break stands after the file was removed")
		}
	}
}

// TestTeamSaysARoleNameThatIsNotOne: a member whose role is not a role name is
// the template's own break (r-fc16). The document for that role is there, so
// nothing else about the template stops: only the name does, and hergy cannot
// build the template from it (catalog.RoleNameProblem). The sentence is the one
// the team template's save and the roles screen use, and it says how to fix the name.
func TestTeamSaysARoleNameThatIsNotOne(t *testing.T) {
	f := newFixture(t)
	f.write(f.teamPath(), "version: 1\ndescription: a team for the test\nmembers:\n"+
		leadMember+
		"  - name: spec-2\n    role: 進行管理\n    profile: claude\n"+
		"turns:\n  - human -> lead\n  - lead -> human\n  - lead -> spec-2\n  - spec-2 -> human\n")
	f.roles()
	f.role("進行管理", "      - id: SPEC-1\n        text: 何かをする。\n")

	report := InspectTemplate(teamInput(f))
	var found *Finding
	for i := range report.Problems {
		if report.Problems[i].Field == "members[1].role" {
			found = &report.Problems[i]
		}
	}
	if found == nil {
		t.Fatalf("problems = %+v, want the member's role named", report.Problems)
	}
	if !found.Stops {
		t.Errorf("the finding about the role name does not stop: %+v", found)
	}
	if want := i18n.Tf("error.role_name_pattern", "進行管理"); !strings.Contains(found.Text, want) {
		t.Errorf("the finding is %q, want the sentence %q", found.Text, want)
	}
}
