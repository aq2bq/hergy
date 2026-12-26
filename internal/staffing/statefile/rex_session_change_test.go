package statefile

import (
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRexSessionChangeIsReportedOnlyOnce(t *testing.T) {
	store := At(t.TempDir())
	project, err := place.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	teamInstance, _ := name.ParseInstanceName("demo")
	def, _ := name.ParseTemplateName("demo")
	gen, err := store.Reserve(teamInstance, LaunchInputs{Template: def, Project: project, TeamYAML: project,
		Workspace: Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd"}}, "", staffing.LaunchDown{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.NewRexAttempt(teamInstance, gen, "demo-lead", agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	for _, tc := range []struct {
		id      string
		changed bool
	}{{"", false}, {"one", true}, {"one", false}, {"two", true}} {
		got, err := store.ObserveRexTurn(teamInstance, gen.String(), a.Label, a.ID, a.Kind.String(), block, tc.id)
		if err != nil || got != tc.changed {
			t.Fatalf("session %q changed = %t, %v", tc.id, got, err)
		}
	}
}
