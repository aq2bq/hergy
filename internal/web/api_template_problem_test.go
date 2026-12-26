package web

import (
	"encoding/json"
	"testing"

	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/check"
)

// TestFigureProblemsNameThePlaceAndTheField: a figure finding says where it
// stands (at, the place in team.yaml) and which field it belongs beside (field),
// the way a role document's problems do: the same value is not written twice
// (n-3f6c).
func TestFigureProblemsNameThePlaceAndTheField(t *testing.T) {
	problems := t2FigureProblems([]check.Finding{
		{Field: "members[2].role", Text: "role?", Stops: true},
		{Field: "members[2]", Text: "member?"},
		{Field: "description", Text: "description?"},
		{Field: "workers[0]", Text: "worker?"},
		{Field: "node:lead", Text: "node?"},
		{Field: "rule:demo/agreement.md#C1", Text: "rule?"},
	}, "demo")
	want := []struct{ at, field string }{
		{"members[2].role", "role"},
		{"members[2]", "members"},
		{"description", "description"},
		{"workers[0]", "workers"},
		{"node:lead", "node:lead"},
		{"rule:demo/agreement.md#C1", "rule:demo/agreement.md#C1"},
	}
	if len(problems) != len(want) {
		t.Fatalf("problems = %+v, want %d", problems, len(want))
	}
	for i := range want {
		if problems[i].At != want[i].at || problems[i].Field != want[i].field {
			t.Errorf("problem %d = at %q field %q, want at %q field %q",
				i, problems[i].At, problems[i].Field, want[i].at, want[i].field)
		}
	}
}

func TestSettingsProblemSeverityInWebJSON(t *testing.T) {
	problems := []settings.Problem{
		{Sev: settings.Error, Field: "name", Text: "invalid name"},
		{Sev: settings.Warning, Line: 2, Text: "review this"},
		{Text: "uncategorized problem"},
	}
	want := `[{"sev":"err","at":"name","field":"name","text":"invalid name"},{"sev":"warn","at":"line","text":"review this","line":2},{"sev":"err","at":"line","text":"uncategorized problem"}]`
	for name, projected := range map[string][]apiProblem{
		"profile": p2DraftProblems(problems),
		"role":    r2Problems(problems, false),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := json.Marshal(projected)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != want {
				t.Errorf("problem JSON = %s, want %s", got, want)
			}
		})
	}
}
