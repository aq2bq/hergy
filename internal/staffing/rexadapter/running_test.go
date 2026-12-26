package rexadapter

import (
	"path/filepath"
	"reflect"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRunningLaunchRequiresAnOwnedPane(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	project := t.TempDir()
	const session = "session:01a27827-3a32-7de2-8311-7bab3356b0b3"
	if err := beginObservedRun("fresh", project, session, "recorded label"); err != nil {
		t.Fatal(err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	name, _ := domainname.ParseInstanceName("fresh")
	state, found, err := store.Read(name)
	if err != nil || !found {
		t.Fatalf("registration = %t, %v", found, err)
	}
	attempt, err := store.NewRexAttempt(name, state.Generation(), "fresh-lead", agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	window, _ := rexid.ParseWindow("window:01a27827-3a5c-74e5-a45d-90b85942a5e0")
	if err := store.PlaceRexAttempt(name, state.Generation(), attempt, window, block); err != nil {
		t.Fatal(err)
	}
	state, _, err = store.Read(name)
	if err != nil {
		t.Fatal(err)
	}
	foreign := Pane{ID: "foreign", Label: fixtureSeen("fresh-lead"), TabID: window.String()}
	if _, ok := RunningLaunch(state, []Pane{foreign}); ok {
		t.Fatal("same label supplied launch identity")
	}
	moved := Pane{ID: domainname.PaneID(block.String()), Label: fixtureSeen("renamed"), TabID: "different"}
	if got, ok := RunningLaunch(state, []Pane{moved}); !ok || got.Instance.String() != "fresh" ||
		got.Template != "template" || got.TabID != moved.TabID || got.State.Launch().Workspace.ID != session {
		t.Fatalf("running = %+v, %t", got, ok)
	}
	if _, ok := RunningLaunch(staffingfile.Reading{}, []Pane{moved}); ok {
		t.Fatal("inferred team without state")
	}
}

func TestFindRunning(t *testing.T) {
	running := []Running{{Instance: fixtureRunningTeam("a"), Template: "x"}, {Instance: fixtureRunningTeam("b"), Template: "y"}}
	if got, ok := FindRunning(running, "b"); !ok || got.Template != "y" {
		t.Fatal(got, ok)
	}
	if _, ok := FindRunning(running, "missing"); ok {
		t.Fatal("found missing team")
	}
}

func TestMemberAgentsAndPanesRemainAvailableForCleanup(t *testing.T) {
	tabs := []InstanceTab{{ID: "team", Label: fixtureSeen("demo"), Agents: fixtureSeenList([]string{"demo-lead"}), Panes: fixtureSeenList([]string{"demo-lead", "mine"})},
		{ID: "other", Label: fixtureSeen("demo-x"), Agents: fixtureSeenList([]string{"demo-x-lead"})}}
	if got := MemberAgents(tabs, fixtureSeen("demo")); !reflect.DeepEqual(fixtureSpellings(got), []string{"demo-lead"}) {
		t.Fatal(got)
	}
	if got := MemberPanes(tabs, fixtureSeen("demo")); !reflect.DeepEqual(fixtureSpellings(got), []string{"demo-lead"}) {
		t.Fatal(got)
	}
}

func beginObservedRun(rawName, project, workspace, label string) error {
	teamInstance, err := domainname.ParseInstanceName(rawName)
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
	template, _ := domainname.ParseTemplateName("template")
	teamYAML, err := domainplace.NewProject(filepath.Join(project, "team.yaml"))
	if err != nil {
		return err
	}
	_, err = store.Begin(teamInstance, staffingfile.LaunchInputs{Template: template, Project: root, TeamYAML: teamYAML,
		Workspace: staffingfile.Workspace{ID: workspace, Label: label}})
	return err
}
