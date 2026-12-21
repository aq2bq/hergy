package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

const (
	testRexSession = "session:01a27827-3a32-7de2-8311-7bab3356b0bd"
	testRexBlock   = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"
)

func TestActivityShowsRegisteredRexTeam(t *testing.T) {
	f := newActivityFixture(t)
	log := activityRex(t, f)
	r := f.reader(t)
	list := r.List()
	find := func(team string) int {
		return slices.IndexFunc(list.Items, func(item ActivityItem) bool { return item.Name == team })
	}
	index := find("rex-core")
	if index < 0 {
		t.Fatalf("missing run in %+v", list.Items)
	}
	item := list.Items[index]
	if item.Workspace.ID != testRexSession || item.Summary.State != activity.WaitingTurn.Term() ||
		item.Summary.Turn == nil || item.Summary.Turn.Holder != turns.Human {
		t.Fatalf("wrong Rex activity: %+v", item)
	}
	doc, ok := r.One("rex-core")
	if !ok || !slices.ContainsFunc(doc.Nodes, func(node ActivityNode) bool { return node.Agent.String() == "rex-core-lead" }) {
		t.Fatalf("Rex members: %+v, %t", doc, ok)
	}
	members, workers, ok := r.StopTargets("rex-core")
	if !ok || !slices.Equal(members, []string{"lead"}) || workers != 0 {
		t.Fatalf("stop preview = %q, %d, %t", members, workers, ok)
	}
	if err := r.FocusMember("rex-core", "rex-core-lead"); err != nil {
		t.Fatal(err)
	}
	if got := calls(t, log); !strings.Contains(got, fmt.Sprintf(`"block_id":"%s"`, testRexBlock)) {
		t.Fatalf("focus targeted the wrong block: %q", got)
	}
	if err := r.FocusMember("rex-core", "core-lead"); err == nil {
		t.Fatal("Rex accepted a member of another team")
	}
}

func activityRex(t *testing.T, f *activityFixture) string {
	t.Helper()
	store, err := runningstate.Open()
	if err != nil {
		t.Fatal(err)
	}
	team, _ := name.ParseTeamName("rex-core")
	definition, _ := name.ParseDefinitionName("core")
	const (
		windowID = "window:01a27827-3a32-7de2-8311-7bab3356b0bd"
		watchID  = "block:01a27827-3a33-7c5c-b1d2-efc82d98023d"
	)
	window, _ := rexid.ParseWindow(windowID)
	gen, err := store.Reserve(team, runningstate.Launch{
		Definition: definition, Project: projectPath(f.proj),
		TeamYAML:  projectPath(filepath.Join(f.proj, ".hergy", "teams", "core", "team.yaml")),
		Workspace: runningstate.Workspace{ID: testRexSession, Label: "Rex"},
	}, runningstate.Generation{})
	if err != nil {
		t.Fatal(err)
	}
	for _, pane := range []struct{ label, kind, id string }{
		{"rex-core-lead", "claude", testRexBlock}, {"rex-core-turns", "", watchID},
	} {
		attempt, err := store.NewRexAttempt(team, gen, pane.label, pane.kind)
		if err != nil {
			t.Fatal(err)
		}
		block, _ := rexid.ParseBlock(pane.id)
		if err := store.PlaceRexAttempt(team, gen, attempt, window, block); err != nil {
			t.Fatal(err)
		}
	}
	if err := turns.Save(turns.Path(filepath.Join(f.state, "hergy"), team.String()), &turns.State{
		Team: team.Observation(), Holder: turns.Human, From: "lead", Since: activityNow.Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "focus.json")
	t.Setenv("REX_BIN_DIR", bin)
	t.Setenv("REX_TEST_FOCUS_LOG", log)
	script := fmt.Sprintf(`#!/bin/sh
shift 2
case "$*" in
  "ls --json") echo '{"sessions":[{"session_id":"%[1]s","label":"Rex"}]}' ;;
  "api call -s %[1]s session.view")
    echo '{"session_id":"%[1]s","windows":[{"window_id":"%[2]s","label":"rex-core","layers":[{"blocks":[{"block_id":"%[3]s","label":"rex-core-lead"},{"block_id":"%[4]s","label":"rex-core-turns"}]}]}]}'
    ;;
  "block call -s %[1]s -b %[3]s process")
    echo '{"foreground":{"pid":31,"name":"claude"},"last_exit":null}'
    ;;
  "block call -s %[1]s -b %[3]s program_status")
    echo '{"records":[{"app":"claude-code","state":"idle","owner":{"pid":31,"name":"claude"}}]}'
    ;;
  "capture -s %[1]s -b %[3]s --trim --unwrap") echo 'OK' ;;
  "api call -s %[1]s session.focus_block -") cat > "$REX_TEST_FOCUS_LOG"; echo '{}' ;;
  *) exit 1 ;;
esac
`, testRexSession, windowID, testRexBlock, watchID)
	if err := os.WriteFile(filepath.Join(bin, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return log
}
