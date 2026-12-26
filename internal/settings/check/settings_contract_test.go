package check

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/source"
)

func TestTemplateReportsMissingMemberAndWorkerProfilesOnReadableGraph(t *testing.T) {
	f := newFixture(t)
	f.roles()
	f.write(f.teamPath(), teamHead+strings.Replace(leadMember, "profile: claude", "profile: unknown-member", 1)+
		"workers:\n  - from: lead\n    purpose: review\n    profile: unknown-worker\n"+
		"turns:\n  - human -> lead\n  - lead -> human\n")

	got := InspectTemplate(teamInput(f))
	if got.Counts != (TemplateCounts{Members: 1, Workers: 1, Turns: 2}) {
		t.Fatalf("readable graph was lost: %+v", got.Counts)
	}
	var stops []Finding
	for _, finding := range got.Problems {
		if finding.Stops {
			stops = append(stops, finding)
		}
	}
	if len(stops) != 2 {
		t.Fatalf("stopping findings = %+v, want two missing profiles", stops)
	}
	def, err := f.cat.Template("demo", source.LayerLocal)
	if err != nil {
		t.Fatal(err)
	}
	path := def.TeamYAML.String()
	member := i18n.Errorf("error.no_profile", "members[0]", "unknown-member")
	worker := i18n.Errorf("error.workers_no_profile", "workers[0]", "unknown-worker")
	for i, want := range []Finding{
		{Field: "members[0].profile", Kind: KindRead, Stops: true, Text: BreakLine(f.cat.Display, path, member)},
		{Field: "workers[0]", Kind: KindRead, Stops: true, Text: BreakLine(f.cat.Display, path, worker)},
	} {
		if stops[i] != want {
			t.Errorf("finding %d = %+v, want %+v", i, stops[i], want)
		}
	}
}

func TestTemplateDraftKeepsEditsBeforeFirstRefusal(t *testing.T) {
	f := newFixture(t)
	f.template("  - human -> lead\n  - lead -> human\n  - lead -> spec\n  - spec -> human\n")
	f.roles()
	added := [2]string{"spec", "lead"}
	ops := []settings.TemplateEdit{
		settings.AddEdgeEdit{From: memberNode("spec"), To: memberNode("lead")},
		settings.AddEdgeEdit{From: memberNode("spec"), To: memberNode("lead")},
		settings.RemoveEdgeEdit{From: memberNode("lead"), To: memberNode("spec")},
	}
	got := InspectTemplate(teamInput(f, ops...))
	if len(got.Problems) != 1 || !got.Problems[0].Stops {
		t.Fatalf("findings = %+v, want the first refusal", got.Problems)
	}
	if got.Counts.Turns != 5 || got.Graph.Turns[4] != added || len(got.Graph.SavedTurns) != 4 {
		t.Fatalf("draft = %+v, want only the first edit applied", got.Graph)
	}
	def, err := f.cat.Template("demo", source.LayerLocal)
	if err != nil || len(def.Graph.DefinedEdges) != 4 {
		t.Fatalf("saved template = %+v, err = %v", def, err)
	}
}
