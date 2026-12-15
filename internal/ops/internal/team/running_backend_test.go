package team

import (
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
)

func TestHerdrInventoryCannotDiscoverRexRegistration(t *testing.T) {
	store := runningstate.At(t.TempDir())
	project, err := place.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	team, _ := name.ParseTeamName("demo")
	definition, _ := name.ParseDefinitionName("demo")
	launch := runningstate.Launch{Backend: runningstate.Rex(), Definition: definition, Project: project, TeamYAML: project,
		Workspace: runningstate.Workspace{ID: "session:01a27827-3a32-7de2-8311-7bab3356b0bd"}}
	if _, err := store.Begin(team, launch); err != nil {
		t.Fatal(err)
	}
	record, ok, err := store.Read(team)
	if !ok || err != nil {
		t.Fatalf("read run: %t, %v", ok, err)
	}
	tabs := []Tab{{ID: "one", Label: team.Observation(), WorkspaceID: "session:01a27827-3a32-7de2-8311-7bab3356b0be"}}
	if got := RunningTeams(tabs, []runningstate.State{record}); len(got) != 0 {
		t.Fatalf("a herdr tab matched a Rex registration: %+v", got)
	}
	if got := RunningOn(tabs, []runningstate.State{record}, runningstate.Rex()); len(got) != 0 {
		t.Fatalf("Rex tab from another session matched: %+v", got)
	}
	tabs[0].WorkspaceID = launch.Workspace.ID
	if got := RunningOn(tabs, []runningstate.State{record}, runningstate.Rex()); len(got) != 1 {
		t.Fatalf("Rex tab from the recorded session did not match: %+v", got)
	}
}
