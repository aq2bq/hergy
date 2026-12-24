package rexadapter

import (
	"path/filepath"
	"reflect"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRunningTeamsRequiresStateAndExactTab(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	project := t.TempDir()
	const session = "session:01a27827-3a32-7de2-8311-7bab3356b0b3"
	for _, name := range []string{"fresh", "stopped"} {
		if err := beginObservedRun(name, project, session, "recorded label"); err != nil {
			t.Fatal(err)
		}
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	states, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := domainplace.NewProject(filepath.Join(project, "elsewhere"))
	if err != nil {
		t.Fatal(err)
	}
	tabs := []TeamTab{
		{ID: "new", WorkspaceID: session, Label: fixtureSeen("fresh"), PaneDirs: []domainplace.Seen{elsewhere.Seen()}}, // no pane names or agents
		{ID: "legacy", Label: fixtureSeen("team:fresh@wrong")},
		{ID: "unregistered", Label: fixtureSeen("old"), Agents: fixtureSeenList([]string{"old-lead"}), Panes: fixtureSeenList([]string{"old-lead"})},
		{ID: "duplicate", Label: fixtureSeen("fresh")},
	}
	projectRoot, err := domainplace.NewProject(project)
	if err != nil {
		t.Fatal(err)
	}
	got := RunningTeams(tabs, states)
	if len(got) != 1 || got[0].Team.String() != "fresh" || got[0].Definition != "definition" || got[0].Project.String() != projectRoot.String() || got[0].State.Launch().Workspace.ID != session {
		t.Fatalf("running=%+v", got)
	}
	if got := RunningTeams(tabs, nil); len(got) != 0 {
		t.Fatalf("inferred teams without state: %+v", got)
	}
}

func TestFindRunningAndNames(t *testing.T) {
	running := []Running{{Team: fixtureRunningTeam("a"), Definition: "x"}, {Team: fixtureRunningTeam("b"), Definition: "y"}}
	if got, ok := FindRunning(running, "b"); !ok || got.Definition != "y" {
		t.Fatal(got, ok)
	}
	if _, ok := FindRunning(running, "missing"); ok {
		t.Fatal("found missing team")
	}
	if !reflect.DeepEqual(RunningNames(running), []string{"a", "b"}) {
		t.Fatal(RunningNames(running))
	}
}

func TestMemberAgentsAndPanesRemainAvailableForCleanup(t *testing.T) {
	tabs := []TeamTab{{ID: "team", Label: fixtureSeen("demo"), Agents: fixtureSeenList([]string{"demo-lead"}), Panes: fixtureSeenList([]string{"demo-lead", "mine"})},
		{ID: "other", Label: fixtureSeen("demo-x"), Agents: fixtureSeenList([]string{"demo-x-lead"})}}
	if got := MemberAgents(tabs, fixtureSeen("demo")); !reflect.DeepEqual(fixtureSpellings(got), []string{"demo-lead"}) {
		t.Fatal(got)
	}
	if got := MemberPanes(tabs, fixtureSeen("demo")); !reflect.DeepEqual(fixtureSpellings(got), []string{"demo-lead"}) {
		t.Fatal(got)
	}
}

func TestRunningTeamsRejectsSameLabelFromAnotherRexSession(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	const session = "session:01a27827-3a32-7de2-8311-7bab3356b0b3"
	if err := beginObservedRun("demo", t.TempDir(), session, ""); err != nil {
		t.Fatal(err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	states, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	tab := TeamTab{ID: "one", Label: fixtureSeen("demo"), WorkspaceID: "session:01a27827-3a32-7de2-8311-7bab3356b0b4"}
	if got := RunningTeams([]TeamTab{tab}, states); len(got) != 0 {
		t.Fatalf("found registered run in another session: %+v", got)
	}
	tab.WorkspaceID = session
	if got := RunningTeams([]TeamTab{tab}, states); len(got) != 1 || got[0].Team.String() != "demo" {
		t.Fatalf("did not match registration in its own session: %+v", got)
	}
}

func beginObservedRun(rawName, project, workspace, label string) error {
	team, err := domainname.ParseTeamName(rawName)
	if err != nil {
		return err
	}
	root, err := domainplace.NewProject(project)
	if err != nil {
		return err
	}
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	definition, _ := domainname.ParseDefinitionName("definition")
	teamYAML, err := domainplace.NewProject(filepath.Join(project, "team.yaml"))
	if err != nil {
		return err
	}
	_, err = store.Begin(team, staffingfile.LaunchInputs{Definition: definition, Project: root, TeamYAML: teamYAML,
		Workspace: staffingfile.Workspace{ID: workspace, Label: label}})
	return err
}
